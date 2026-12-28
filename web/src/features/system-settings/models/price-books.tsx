/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  sideDrawerFormClassName,
  sideDrawerFooterClassName,
} from '@/components/drawer-layout'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { SheetFooter } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { invalidateModelPricing } from '@/features/model-pricing/api'
import {
  getSitePricingCurrency,
  isValidPricingCurrency,
  USD_PRICING_CURRENCY,
} from '@/features/model-pricing/currency'
import {
  combineBillingExpr,
  splitBillingExprAndRequestRules,
} from '@/features/pricing/lib/billing-expr'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { TieredPricingEditor } from './tiered-pricing-editor'

type Entries = Record<string, string>
type Books = {
  enabled: boolean
  books: Record<string, Entries>
  bindings: Entries
  aliases: Entries
}
type Snapshot = {
  version: string
  config: Books
  expressions: Entries
  groups: Record<string, number>
}
const path = '/api/option/model_pricing?books=true'

type Focus = { modelName?: string; onDirtyChange?: (dirty: boolean) => void }
export function PriceBooks(props: Focus) {
  const query = useQuery({
    queryKey: ['model-pricing-config', { books: true }],
    queryFn: async (): Promise<Snapshot> =>
      requireServerSuccess((await api.get(path)).data).data,
    refetchOnWindowFocus: false,
  })
  if (query.isError) {
    return (
      <ErrorState
        description={query.error.message}
        onRetry={() => void query.refetch()}
      />
    )
  }
  if (!query.data) return <LoadingState />
  return <BookEditor initial={query.data} {...props} />
}

function BookEditor({
  initial,
  modelName,
  onDirtyChange,
}: { initial: Snapshot } & Focus) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [saved, setSaved] = useState(initial)
  const [draft, setDraft] = useState(saved.config)
  const focus = modelName && (initial.config.aliases[modelName] ?? modelName)
  const [book, setBook] = useState('Standard')
  const [newName, setName] = useState('')
  const [confirm, setConfirm] = useState(false)
  const [model, setModel] = useState(
    Object.keys(saved.config.books.Standard)[0] ?? ''
  )
  const [revision, refresh] = useState(0)
  const prices = draft.books[book]
  const allModels = [
    ...new Set([
      ...Object.keys(draft.books.Standard),
      ...Object.keys(prices),
      ...Object.keys(saved.expressions),
    ]),
  ].sort()
  const names = allModels.filter((n) => !Object.hasOwn(draft.aliases, n))
  const current = focus || (names.includes(model) ? model : (names[0] ?? ''))
  const overridden = Object.hasOwn(prices, current)
  const inherited =
    draft.books.Standard[current] ?? saved.expressions[current] ?? ''
  const aliases = Object.keys(draft.aliases).filter(
    (k) => draft.aliases[k] === current
  )
  const selectedGroups = Object.keys(draft.bindings).filter(
    (k) => draft.bindings[k] === book
  )
  const cleanName = newName.trim()
  const validName =
    cleanName.length > 0 &&
    !Object.hasOwn(draft.books, cleanName) &&
    !Object.hasOwn(Object.prototype, cleanName)
  const dirty = JSON.stringify(saved.config) !== JSON.stringify(draft)
  useEffect(() => {
    onDirtyChange?.(dirty)
  }, [dirty, onDirtyChange])
  const save = useMutation({
    mutationFn: async (): Promise<Snapshot> =>
      requireServerSuccess(
        (await api.patch(path, { version: saved.version, config: draft })).data
      ).data,
    onSuccess: (next) => {
      client.setQueryData(['model-pricing-config', { books: true }], next)
      setSaved(next)
      setDraft(next.config)
      setConfirm(false)
      refresh((n) => n + 1)
      toast.success(t('Model pricing saved'))
      void invalidateModelPricing(client)
    },
    onError: (err) => {
      setConfirm(false)
      handleServerError(err, t('Failed to save model pricing'))
    },
  })
  function create(copy: boolean) {
    if (!validName) return
    setDraft({
      ...draft,
      books: { ...draft.books, [cleanName]: copy ? { ...prices } : {} },
    })
    setBook(cleanName)
    setName('')
  }
  function setPrice(expr: string | undefined) {
    setDraft((d) => {
      const next = { ...d.books[book] }
      if (expr === undefined) delete next[current]
      else next[current] = expr
      return { ...d, books: { ...d.books, [book]: next } }
    })
  }
  function bind(
    field: 'aliases' | 'bindings',
    values: string[],
    target: string
  ) {
    const next = Object.fromEntries(
      Object.entries(draft[field]).filter(([, v]) => v !== target)
    )
    for (const key of values) next[key] = target
    setDraft({ ...draft, [field]: next })
  }
  const saveButton = (
    <Button
      type='button'
      disabled={!dirty || save.isPending}
      onClick={() => setConfirm(true)}
    >
      {t('Save changes')}
    </Button>
  )
  const bookSelect = (
    <NativeSelect
      aria-label={t('Price books')}
      value={book}
      onChange={(e) => setBook(e.target.value)}
    >
      {Object.keys(draft.books).map((n) => (
        <NativeSelectOption key={n} value={n}>
          {n}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  )
  const priceSwitch = current && (
    <label className='flex items-center gap-2'>
      <Switch
        checked={overridden}
        disabled={book === 'Standard' && aliases.length > 0}
        onCheckedChange={(on) => setPrice(on ? inherited : undefined)}
      />
      {t('Custom price')}
    </label>
  )
  return (
    <>
      <div
        role={focus ? 'region' : undefined}
        aria-label={focus ? t('Edit model pricing') : undefined}
        tabIndex={focus ? 0 : undefined}
        className={
          focus
            ? sideDrawerFormClassName(
                '@container/pricing-editor min-w-0 gap-4 focus-visible:outline-offset-[-2px]'
              )
            : 'space-y-4 pb-8'
        }
      >
        {focus ? (
          <div className='flex flex-wrap items-center justify-between gap-3 border-b pb-4'>
            <span className='min-w-0 font-mono text-sm font-medium break-all'>
              {focus !== modelName && (
                <span className='text-muted-foreground'>{modelName} → </span>
              )}
              {focus}
            </span>
            <div className='flex flex-wrap items-center gap-4'>
              {bookSelect}
              {priceSwitch}
            </div>
          </div>
        ) : (
          <>
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <label className='flex items-center gap-2 font-medium'>
                <Switch
                  checked={draft.enabled}
                  onCheckedChange={(enabled) => setDraft({ ...draft, enabled })}
                />
                {t('Enable price books')}
              </label>
              {saveButton}
            </div>

            <p className='text-muted-foreground text-sm'>
              {t(
                'Final USD prices replace group multipliers. Missing entries use Standard, then regular model pricing.'
              )}
            </p>

            <div className='flex flex-wrap items-center gap-2'>
              {bookSelect}
              <Input
                className='max-w-52'
                placeholder={t('New price book')}
                value={newName}
                onChange={(e) => setName(e.target.value)}
                maxLength={64}
              />
              <Button
                type='button'
                variant='outline'
                disabled={!validName}
                onClick={() => create(false)}
              >
                {t('Create')}
              </Button>
              <Button
                type='button'
                variant='outline'
                disabled={!validName}
                onClick={() => create(true)}
              >
                {t('Copy current book')}
              </Button>
            </div>

            <div className='space-y-2'>
              <label htmlFor='book-groups'>{t('User groups')}</label>
              <MultiSelect
                id='book-groups'
                selected={selectedGroups}
                options={[
                  ...new Set([
                    'default',
                    ...Object.keys(saved.groups),
                    ...Object.keys(draft.bindings),
                  ]),
                ].map((value) => ({
                  value,
                  label: value,
                  hint: draft.bindings[value] ?? 'Standard',
                }))}
                allowCreate
                onChange={(v) => bind('bindings', v, book)}
                placeholder={t('User groups')}
              />
            </div>

            <div className='flex flex-wrap items-center gap-3'>
              <NativeSelect
                aria-label={t('Model')}
                value={current}
                onChange={(e) => setModel(e.target.value)}
              >
                {names.map((n) => (
                  <NativeSelectOption key={n} value={n}>
                    {n}
                    {Object.hasOwn(prices, n) ? ' ✓' : ''}
                  </NativeSelectOption>
                ))}
              </NativeSelect>

              {priceSwitch}
            </div>
          </>
        )}
        {!focus && book === 'Standard' && overridden && (
          <div className='space-y-2'>
            <label htmlFor='book-aliases'>
              {t('Bill these aliases at the selected model price')}
            </label>
            <MultiSelect
              id='book-aliases'
              allowCreate
              options={allModels
                .filter(
                  (n) =>
                    n !== current &&
                    !Object.values(draft.books).some((b) => Object.hasOwn(b, n))
                )
                .map((value) => ({ value, label: value }))}
              selected={aliases}
              onChange={(v) => bind('aliases', v, current)}
              placeholder={t('Model redirects')}
            />
            <p className='text-muted-foreground text-sm'>
              {t(
                'Channel mappings must match these aliases. A mismatch stops the request before billing.'
              )}
            </p>
          </div>
        )}
        {current && overridden ? (
          <BookExpression
            key={JSON.stringify([revision, book, current])}
            model={current}
            expr={prices[current]}
            onChange={setPrice}
          />
        ) : (
          <div className='rounded-lg border p-4 text-sm'>
            {t('Inherited price')} ·{' '}
            {draft.books.Standard[current] ? 'Standard' : t('Model Pricing')}
            <pre className='mt-2 break-all whitespace-pre-wrap'>
              {inherited}
            </pre>
          </div>
        )}
      </div>
      {focus && (
        <SheetFooter
          className={sideDrawerFooterClassName('shrink-0 grid-cols-1')}
        >
          {saveButton}
        </SheetFooter>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        isLoading={save.isPending}
        title={t('Save changes')}
        desc={t('Save all price books and group assignments for new requests?')}
        handleConfirm={() => save.mutate()}
      />
    </>
  )
}

function BookExpression({
  model,
  expr,
  onChange,
}: {
  model: string
  expr: string
  onChange: (expr: string) => void
}) {
  const currency = getSitePricingCurrency(
    useSystemConfigStore((s) => s.config.currency)
  )
  const [parts, setParts] = useState(() =>
    splitBillingExprAndRequestRules(expr)
  )
  const latest = useRef(parts)
  function change(next: Partial<typeof parts>) {
    const result = { ...latest.current, ...next }
    latest.current = result
    setParts(result)
    onChange(combineBillingExpr(result.billingExpr, result.requestRuleExpr))
  }
  return (
    <TieredPricingEditor
      currency={
        isValidPricingCurrency(currency) ? currency : USD_PRICING_CURRENCY
      }
      modelName={model}
      {...parts}
      onBillingExprChange={(billingExpr) => change({ billingExpr })}
      onRequestRuleExprChange={(requestRuleExpr) => change({ requestRuleExpr })}
    />
  )
}
