package openai

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
)

// Codex executes the search locally. Kiro sees a normal function and, on
// the next request, only the definitions returned by the client.
const lookupName = "codex_lookup_tools"

type KiroToolSearch struct {
	searches map[string]bool
}

type searchTool = map[string]any

// PrepareKiroToolSearch adapts a single Responses request. All discovery state
// comes from this request, never from other users or conversations.
func PrepareKiroToolSearch(req *dto.OpenAIResponsesRequest) (*KiroToolSearch, error) {
	if !bytes.Contains(req.Tools, []byte("tool_search")) && !bytes.Contains(req.Input, []byte("tool_search")) {
		return nil, nil
	}
	var tools []searchTool
	if len(req.Tools) > 0 {
		if err := common.Unmarshal(req.Tools, &tools); err != nil {
			return nil, reasoning.AsClientError(err)
		}
	}
	var input []common.RawMessage
	if bytes.HasPrefix(bytes.TrimSpace(req.Input), []byte("[")) {
		if err := common.Unmarshal(req.Input, &input); err != nil {
			return nil, reasoning.AsClientError(err)
		}
	}
	found, changed, err := replaySearchHistory(input, &tools)
	if err != nil {
		return nil, reasoning.AsClientError(err)
	}
	var search *KiroToolSearch
	for i, t := range tools {
		if t["type"] != "tool_search" {
			continue
		}
		if t["execution"] != "client" || search != nil {
			return nil, reasoning.AsClientError(errors.New("expected one client tool search declaration"))
		}
		search = &KiroToolSearch{searches: map[string]bool{}}
		desc, _ := t["description"].(string)
		params := t["parameters"]
		if params == nil {
			params = searchTool{"type": "object", "properties": searchTool{"query": searchTool{"type": "string"}, "limit": searchTool{"type": "integer"}}, "required": []string{"query"}}
		}
		tools[i] = searchTool{
			"name": lookupName, "type": "function", "parameters": params,
			"description": "Search the client's deferred tools before using them. " + strings.ReplaceAll(desc, "tool_search", lookupName),
		}
	}
	if search == nil && !changed {
		return nil, nil
	}
	tools, err = mergeSearchTools(tools, found)
	if err != nil {
		return nil, reasoning.AsClientError(err)
	}
	req.Tools, err = common.Marshal(tools)
	if err != nil {
		return nil, err
	}
	if input != nil {
		kept := input[:0]
		for _, item := range input {
			if item != nil {
				kept = append(kept, item)
			}
		}
		req.Input, err = common.Marshal(kept)
	}
	return search, err
}

func replaySearchHistory(input []common.RawMessage, tools *[]searchTool) ([]searchTool, bool, error) {
	var found []searchTool
	pending := map[string]bool{}
	changed := false
	for idx, item := range input {
		kind := ojson.GetBytes(item, "type").String()
		switch kind {
		case "additional_tools":
			var group struct{ Tools []searchTool }
			if err := common.Unmarshal(item, &group); err != nil {
				return nil, false, err
			}
			*tools = append(*tools, group.Tools...)
			input[idx] = nil
		case "tool_search_call", "tool_search_output":
			id := ojson.GetBytes(item, "call_id").String()
			if id == "" || ojson.GetBytes(item, "execution").String() != "client" {
				return nil, false, errors.New("expected client tool search with call_id")
			}
			var replay searchTool
			if kind == "tool_search_call" {
				args := ojson.GetBytes(item, "arguments")
				if pending[id] || !args.IsObject() {
					return nil, false, errors.New("invalid tool search call")
				}
				pending[id] = true
				replay = searchTool{"type": "function_call", "name": lookupName, "call_id": id, "arguments": args.Raw}
			} else {
				if !pending[id] {
					return nil, false, errors.New("unmatched tool search output")
				}
				delete(pending, id)
				var result struct{ Tools []searchTool }
				if err := common.Unmarshal(item, &result); err != nil {
					return nil, false, err
				}
				found = append(found, result.Tools...)
				names := []string{}
				for _, t := range result.Tools {
					if err := visitSearchTool(t, "", func(name string, _ searchTool) { names = append(names, name) }); err != nil {
						return nil, false, err
					}
				}
				list, err := common.Marshal(names)
				if err != nil {
					return nil, false, err
				}
				replay = searchTool{"type": "function_call_output", "call_id": id, "output": "Matching tools available now: " + string(list)}
			}
			raw, err := common.Marshal(replay)
			if err != nil {
				return nil, false, err
			}
			input[idx] = raw
			changed = true
		}
	}
	if len(pending) > 0 {
		return nil, false, errors.New("missing tool search output")
	}
	return found, changed, nil
}

func mergeSearchTools(tools, found []searchTool) ([]searchTool, error) {
	// Preserve the client's original namespace for the reverse mapping.
	seen := map[string]bool{}
	for _, t := range tools {
		if t["type"] != "namespace" && t["type"] != "function" && t["type"] != "custom" {
			continue
		}
		duplicate := false
		err := visitSearchTool(t, "", func(name string, _ searchTool) {
			key := strings.ToLower(name)
			if key == lookupName && seen[key] {
				duplicate = true
			}
			seen[key] = true
		})
		if err != nil {
			return nil, err
		}
		if duplicate {
			return nil, errors.New("reserved tool search name collision")
		}
	}
	for _, t := range found {
		collision := false
		err := visitSearchTool(t, "", func(name string, fn searchTool) {
			key := strings.ToLower(name)
			if key == lookupName {
				collision = true
				return
			}
			if seen[key] {
				return
			}
			seen[key] = true
			delete(fn, "defer_loading")
			if t["type"] == "namespace" {
				tools = append(tools, searchTool{"type": "namespace", "name": t["name"], "tools": []any{fn}})
			} else {
				tools = append(tools, fn)
			}
		})
		if err != nil {
			return nil, err
		}
		if collision {
			return nil, errors.New("reserved tool search result name")
		}
	}
	return tools, nil
}

func visitSearchTool(t searchTool, prefix string, visit func(string, searchTool)) error {
	name, _ := t["name"].(string)
	if name == "" {
		return errors.New("missing tool name")
	}
	switch t["type"] {
	case "namespace":
		members, ok := t["tools"].([]any)
		if prefix != "" || !ok {
			return errors.New("invalid tool namespace")
		}
		for _, member := range members {
			fn, _ := member.(searchTool)
			if err := visitSearchTool(fn, name+"__", visit); err != nil {
				return err
			}
		}
	case "function", "custom":
		visit(prefix+name, t)
	default:
		return errors.New("unsupported search result type")
	}
	return nil
}

func (s *KiroToolSearch) patch(data []byte, path string, item dto.ResponsesOutput, added bool) ([]byte, error) {
	if item.Type != "function_call" || item.Name != lookupName || item.Namespace != "" {
		return data, nil
	}
	var args searchTool
	if !added {
		if err := common.UnmarshalJsonStr(item.ArgumentsString(), &args); err != nil {
			return nil, err
		}
		if query, _ := args["query"].(string); strings.TrimSpace(query) == "" {
			return nil, errors.New("missing tool search query")
		}
	}
	return ojson.SetBytes(data, path, searchTool{"type": "tool_search_call", "execution": "client", "id": item.ID, "call_id": item.CallId, "status": item.Status, "arguments": args})
}

func (s *KiroToolSearch) rewriteOutput(data []byte, items []dto.ResponsesOutput, path string) ([]byte, error) {
	for i, item := range items {
		if item.Name != lookupName {
			continue
		}
		var err error
		data, err = s.patch(data, fmt.Sprintf("%s.%d", path, i), item, false)
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

func (s *KiroToolSearch) event(ev dto.ResponsesStreamResponse, data string) (string, error) {
	switch ev.Type {
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		if s.searches[ev.ItemID] {
			return "", nil
		}
	case "response.output_item.added", "response.output_item.done":
		if ev.Item != nil && ev.Item.Type == "function_call" && ev.Item.Name == lookupName && ev.Item.Namespace == "" {
			s.searches[ev.Item.ID] = true
			out, err := s.patch([]byte(data), "item", *ev.Item, ev.Type == "response.output_item.added")
			return string(out), err
		}
	}
	if ev.Response != nil {
		out, err := s.rewriteOutput([]byte(data), ev.Response.Output, "response.output")
		return string(out), err
	}
	return data, nil
}
