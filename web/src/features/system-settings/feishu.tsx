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
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { api } from '@/lib/api'

import { SettingsPageFrame } from './components/settings-page'

type Config = {
  enabled: boolean
  configured: boolean
  signed: boolean
  version: string
  baseline: string
  state: { checked: string; latest: string; status: string }
}
type Result = { success: boolean; data: Config; message: string }
const path = '/api/option/feishu'
const queryKey = ['feishu-settings']

export function FeishuSettings() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [enabled, setEnabled] = useState<boolean>()
  const [webhook, setWebhook] = useState('')
  const [secret, setSecret] = useState('')
  const [clear, setClear] = useState(false)
  const query = useQuery({
    queryKey,
    queryFn: async () => {
      const { data } = await api.get<Result>(path)
      if (!data.success) throw new Error(data.message)
      return data.data
    },
  })
  const config = query.data
  const action = useMutation({
    mutationFn: async (test: boolean) => {
      const { data } = test
        ? await api.post<Result>(`${path}/test`)
        : await api.put<Result>(path, {
            enabled: enabled ?? config?.enabled,
            webhook,
            secret,
            clear_secret: clear,
          })
      if (!data.success) throw new Error(data.message)
      return data.data
    },
    onSuccess: (data, test) => {
      if (test) {
        toast.success(t('Test notification sent'))
        return
      }
      client.setQueryData(queryKey, data)
      setWebhook('')
      setSecret('')
      setEnabled(undefined)
      setClear(false)
      toast.success(t('Settings saved'))
    },
    onError: (_, test) =>
      toast.error(
        test
          ? t('Feishu delivery failed')
          : t('Check the Webhook URL and try again')
      ),
  })
  const dirty = !!(
    webhook ||
    secret ||
    clear ||
    (enabled !== undefined && enabled !== config?.enabled)
  )
  const statuses: Record<string, string> = {
    current: t('Up to date'),
    sent: t('Update notification sent'),
    failed: t('Failed to check for updates'),
    unknown: t('Unknown version'),
    rejected: t('Feishu delivery failed'),
  }
  return (
    <SettingsPageFrame title={t('Feishu notifications')}>
      {query.isError && (
        <Button onClick={() => void query.refetch()}>{t('Retry')}</Button>
      )}
      {!query.isError && !config && <p>{t('Loading...')}</p>}
      {config && (
        <fieldset disabled={action.isPending} className='max-w-2xl space-y-6'>
          <div className='flex items-center justify-between gap-6'>
            <div className='space-y-2'>
              <Label htmlFor='feishu-enabled'>
                {t('Daily release notifications')}
              </Label>
              <p className='text-muted-foreground text-sm'>
                {t(
                  'Check GitHub Releases daily at 09:00 (UTC+8). Notify only for newer releases. Custom commit suffixes are ignored.'
                )}
              </p>
            </div>
            <Switch
              id='feishu-enabled'
              checked={enabled ?? config.enabled}
              onCheckedChange={setEnabled}
            />
          </div>
          <dl className='bg-muted/40 grid gap-3 rounded-lg border p-4 text-sm'>
            {[
              [t('Current version'), config.version],
              [t('Upstream baseline'), config.baseline || t('Unknown version')],
              [t('Latest version'), config.state.latest || '—'],
              [
                t('Last checked'),
                config.state.checked
                  ? `${new Date(config.state.checked).toLocaleString()} · ${
                      statuses[config.state.status]
                    }`
                  : '—',
              ],
            ].map(([label, value]) => (
              <div key={label} className='flex flex-wrap justify-between gap-2'>
                <dt className='text-muted-foreground'>{label}</dt>
                <dd className='break-all'>{value}</dd>
              </div>
            ))}
          </dl>
          <div className='space-y-2'>
            <Label htmlFor='feishu-hook'>{t('Webhook URL')}</Label>
            <Input
              id='feishu-hook'
              type='password'
              autoComplete='new-password'
              value={webhook}
              onChange={(e) => setWebhook(e.target.value)}
              placeholder={
                config.configured
                  ? t('Configured · Leave blank to keep')
                  : 'https://open.feishu.cn/open-apis/bot/v2/hook/…'
              }
            />
          </div>
          <div className='space-y-2'>
            <Label htmlFor='feishu-sign'>
              {t('Signing secret (optional)')}
            </Label>
            <Input
              id='feishu-sign'
              type='password'
              autoComplete='new-password'
              disabled={clear}
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              placeholder={
                config.signed && !clear
                  ? t('Configured · Leave blank to keep')
                  : ''
              }
            />
            {config.signed && (
              <Label>
                <input
                  type='checkbox'
                  checked={clear}
                  onChange={(e) => {
                    setClear(e.target.checked)
                    setSecret('')
                  }}
                />
                {t('Remove signing secret')}
              </Label>
            )}
          </div>
          <div className='flex flex-wrap gap-3'>
            <Button
              disabled={!dirty || (!config.configured && !webhook.trim())}
              onClick={() => action.mutate(false)}
            >
              {t('Save changes')}
            </Button>
            <Button
              variant='outline'
              disabled={!config.configured || dirty}
              onClick={() => action.mutate(true)}
            >
              {t('Send test notification')}
            </Button>
          </div>
        </fieldset>
      )}
    </SettingsPageFrame>
  )
}
