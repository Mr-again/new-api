package openai

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/require"
)

func TestKiroToolSearch(t *testing.T) {
	const lookup = `{"type":"tool_search","execution":"client"}`
	const call = `{"type":"tool_search_call","execution":"client","call_id":"c1","arguments":{"query":"calendar"}}`
	const result = `{"type":"tool_search_output","execution":"client","call_id":"c1","tools":[{"type":"namespace","name":"cal","tools":[{"type":"function","name":"events","defer_loading":true,"parameters":{"type":"object"}}]}]}`
	req := dto.OpenAIResponsesRequest{Tools: common.RawMessage(`[{"type":"web_search"}]`), Input: common.RawMessage(`[{"type":"additional_tools","tools":[` + lookup + `]},` + call + "," + result + "," + strings.ReplaceAll(call+","+result, "c1", "c2") + `]`)}
	s, err := PrepareKiroToolSearch(&req)
	require.NoError(t, err)
	require.NotNil(t, s)
	require.Contains(t, string(req.Tools), "web_search")
	require.Contains(t, string(req.Tools), lookupName)
	require.NotContains(t, string(req.Tools), "defer_loading")
	require.Equal(t, 1, strings.Count(string(req.Tools), `"events"`))
	require.Contains(t, string(req.Input), "cal__events")
	require.NotContains(t, string(req.Input), "tool_search_call")
	require.Contains(t, string(req.Input), `"function_call_output"`)
	const item = `{"type":"function_call","id":"fc1","call_id":"c1","name":"codex_lookup_tools","arguments":"{\"query\":\"calendar\"}","status":"completed"}`
	event := func(data string) string {
		var ev dto.ResponsesStreamResponse
		require.NoError(t, common.UnmarshalJsonStr(data, &ev))
		out, err := s.event(ev, data)
		require.NoError(t, err)
		return out
	}
	require.Contains(t, event(`{"type":"response.output_item.added","item":`+item+`}`), "tool_search_call")
	require.Empty(t, event(`{"type":"response.function_call_arguments.delta","item_id":"fc1","delta":"x"}`))
	require.NotEmpty(t, event(`{"type":"response.function_call_arguments.delta","item_id":"other","delta":"x"}`))
	require.Contains(t, event(`{"type":"response.output_item.done","item":`+item+`}`), `"query":"calendar"`)
	body := `{"output":[` + item + `,{"type":"function_call","name":"read"}],"usage":{"input_tokens":10}}`
	var resp dto.OpenAIResponsesResponse
	require.NoError(t, common.UnmarshalJsonStr(body, &resp))
	raw, err := s.rewriteOutput([]byte(body), resp.Output, "output")
	require.NoError(t, err)
	require.JSONEq(t, `{"output":[{"type":"tool_search_call","id":"fc1","call_id":"c1","execution":"client","arguments":{"query":"calendar"},"status":"completed"},{"type":"function_call","name":"read"}],"usage":{"input_tokens":10}}`, string(raw))
	require.JSONEq(t, `{"type":"response.completed","response":`+string(raw)+`}`, event(`{"type":"response.completed","response":`+body+`}`))
	for _, bad := range []string{call, result, call + "," + call, call + "," + result + "," + result} {
		_, err := PrepareKiroToolSearch(&dto.OpenAIResponsesRequest{Input: common.RawMessage("[" + bad + "]")})
		require.Error(t, err)
	}
	for _, tools := range []string{`[{"type":"tool_search","execution":"server"}]`, `[` + lookup + `,{"type":"function","name":"codex_lookup_tools"}]`} {
		_, err := PrepareKiroToolSearch(&dto.OpenAIResponsesRequest{Tools: common.RawMessage(tools)})
		require.Error(t, err)
	}
	plain := dto.OpenAIResponsesRequest{Input: common.RawMessage(`"tool_search"`), Tools: common.RawMessage(`[{"type":"function","name":"tool_search"}]`)}
	state, err := PrepareKiroToolSearch(&plain)
	require.NoError(t, err)
	require.Nil(t, state)
}
