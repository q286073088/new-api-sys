/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useMutation, useQuery } from '@tanstack/react-query'
import { LoaderCircle, RotateCcw, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { PasswordInput } from '@/components/password-input'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { SettingsCard } from '@/features/system-settings/components/settings-card'
import {
  SettingsForm,
  SettingsSwitchField,
} from '@/features/system-settings/components/settings-form-layout'
import { api } from '@/lib/api'

const SETTINGS_URL = '/api/option/business-report-notification'
const QUERY_KEY = ['business-report-notification-settings']

type NotificationSettings = {
  wecom_enabled: boolean
  wecom_webhook_configured: boolean
  dingtalk_enabled: boolean
  dingtalk_webhook_configured: boolean
  dingtalk_secret_configured: boolean
}

type SettingsResponse = {
  success: boolean
  data?: NotificationSettings
}

type CredentialName = 'wecom_webhook' | 'dingtalk_webhook' | 'dingtalk_secret'

type UpdatePayload = Pick<
  NotificationSettings,
  'wecom_enabled' | 'dingtalk_enabled'
> & {
  wecom_webhook?: string
  dingtalk_webhook?: string
  dingtalk_secret?: string
}

const EMPTY_CREDENTIALS: Record<CredentialName, string> = {
  wecom_webhook: '',
  dingtalk_webhook: '',
  dingtalk_secret: '',
}

const EMPTY_CLEAR_FLAGS: Record<CredentialName, boolean> = {
  wecom_webhook: false,
  dingtalk_webhook: false,
  dingtalk_secret: false,
}

async function readSettings() {
  const response = await api.get<SettingsResponse>(SETTINGS_URL)
  if (!response.data.success || !response.data.data) {
    throw new Error('Unable to load business report notification settings')
  }
  return response.data.data
}

async function saveSettings(payload: UpdatePayload) {
  const response = await api.put<SettingsResponse>(SETTINGS_URL, payload)
  if (!response.data.success || !response.data.data) {
    throw new Error('Unable to save business report notification settings')
  }
  return response.data.data
}

export function BusinessReportNotificationSettings() {
  const { t } = useTranslation()
  const settingsQuery = useQuery({
    queryKey: QUERY_KEY,
    queryFn: readSettings,
    retry: false,
  })

  if (settingsQuery.isLoading) {
    return (
      <SettingsCard
        title={t('Weekly business report notifications')}
        description={t('Send the report automatically to WeCom and DingTalk.')}
      >
        <p className='text-muted-foreground text-sm'>
          {t('Loading notification settings...')}
        </p>
      </SettingsCard>
    )
  }

  if (!settingsQuery.data) {
    return (
      <SettingsCard
        title={t('Weekly business report notifications')}
        description={t('Send the report automatically to WeCom and DingTalk.')}
      >
        <div className='space-y-3'>
          <Alert variant='destructive'>
            <AlertDescription>
              {t('Could not load notification settings.')}
            </AlertDescription>
          </Alert>
          <Button
            type='button'
            variant='outline'
            onClick={() => void settingsQuery.refetch()}
          >
            <RotateCcw data-icon='inline-start' />
            {t('Retry')}
          </Button>
        </div>
      </SettingsCard>
    )
  }

  return (
    <BusinessReportNotificationSettingsForm
      initialSettings={settingsQuery.data}
    />
  )
}

function BusinessReportNotificationSettingsForm(props: {
  initialSettings: NotificationSettings
}) {
  const { t } = useTranslation()
  const [settings, setSettings] = useState(props.initialSettings)
  const [credentials, setCredentials] =
    useState<Record<CredentialName, string>>(EMPTY_CREDENTIALS)
  const [clearOnSave, setClearOnSave] =
    useState<Record<CredentialName, boolean>>(EMPTY_CLEAR_FLAGS)
  const [saveFailed, setSaveFailed] = useState(false)
  const saveMutation = useMutation({
    mutationFn: saveSettings,
    onError: () => setSaveFailed(true),
    onSuccess: (savedSettings) => {
      setSettings(savedSettings)
      setCredentials(EMPTY_CREDENTIALS)
      setClearOnSave(EMPTY_CLEAR_FLAGS)
      setSaveFailed(false)
      toast.success(t('Settings saved.'))
    },
  })

  function updateCredential(name: CredentialName, value: string) {
    setCredentials((current) => ({ ...current, [name]: value }))
    setClearOnSave((current) => ({ ...current, [name]: false }))
  }

  function toggleClearCredential(name: CredentialName) {
    setCredentials((current) => ({ ...current, [name]: '' }))
    setClearOnSave((current) => ({
      ...current,
      [name]: !current[name],
    }))
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const payload: UpdatePayload = {
      wecom_enabled: settings.wecom_enabled,
      dingtalk_enabled: settings.dingtalk_enabled,
    }

    for (const name of Object.keys(credentials) as CredentialName[]) {
      if (clearOnSave[name]) {
        payload[name] = ''
      } else if (credentials[name].trim()) {
        payload[name] = credentials[name].trim()
      }
    }

    saveMutation.mutate(payload)
  }

  function renderCredentialStatus(name: CredentialName, configured: boolean) {
    if (clearOnSave[name]) {
      return <Badge variant='outline'>{t('Will clear on save')}</Badge>
    }
    return (
      <Badge variant={configured ? 'secondary' : 'outline'}>
        {configured ? t('Configured') : t('Not configured')}
      </Badge>
    )
  }

  return (
    <SettingsCard
      title={t('Weekly business report notifications')}
      description={t('Send the report automatically to WeCom and DingTalk.')}
    >
      <SettingsForm onSubmit={handleSubmit} className='grid-cols-1 gap-y-5'>
        <section data-settings-form-span='full' className='space-y-3'>
          <SettingsSwitchField
            controlId='business-report-wecom-enabled'
            checked={settings.wecom_enabled}
            onCheckedChange={(checked) =>
              setSettings((current) => ({ ...current, wecom_enabled: checked }))
            }
            label={t('Enable WeCom delivery')}
          />
          <div className='space-y-2'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <Label htmlFor='business-report-wecom-webhook'>
                {t('WeCom webhook URL')}
              </Label>
              {renderCredentialStatus(
                'wecom_webhook',
                settings.wecom_webhook_configured
              )}
            </div>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
              <PasswordInput
                id='business-report-wecom-webhook'
                autoComplete='new-password'
                className='min-w-0 flex-1'
                value={credentials.wecom_webhook}
                onChange={(event) =>
                  updateCredential('wecom_webhook', event.target.value)
                }
                placeholder={t('Enter a new WeCom webhook URL')}
              />
              {settings.wecom_webhook_configured && (
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => toggleClearCredential('wecom_webhook')}
                >
                  {clearOnSave.wecom_webhook ? (
                    <RotateCcw data-icon='inline-start' />
                  ) : (
                    <Trash2 data-icon='inline-start' />
                  )}
                  {clearOnSave.wecom_webhook
                    ? t('Cancel clearing')
                    : t('Clear saved value')}
                </Button>
              )}
            </div>
            <p className='text-muted-foreground text-xs'>
              {t('Leave blank to keep the existing credential')}
            </p>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Official endpoint: https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...'
              )}
            </p>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Add the keyword “经营周报” to the WeCom robot’s security keywords.'
              )}
            </p>
          </div>
        </section>

        <section data-settings-form-span='full' className='space-y-3'>
          <SettingsSwitchField
            controlId='business-report-dingtalk-enabled'
            checked={settings.dingtalk_enabled}
            onCheckedChange={(checked) =>
              setSettings((current) => ({
                ...current,
                dingtalk_enabled: checked,
              }))
            }
            label={t('Enable DingTalk delivery')}
          />
          <div className='space-y-2'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <Label htmlFor='business-report-dingtalk-webhook'>
                {t('DingTalk webhook URL')}
              </Label>
              {renderCredentialStatus(
                'dingtalk_webhook',
                settings.dingtalk_webhook_configured
              )}
            </div>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
              <PasswordInput
                id='business-report-dingtalk-webhook'
                autoComplete='new-password'
                className='min-w-0 flex-1'
                value={credentials.dingtalk_webhook}
                onChange={(event) =>
                  updateCredential('dingtalk_webhook', event.target.value)
                }
                placeholder={t('Enter a new DingTalk webhook URL')}
              />
              {settings.dingtalk_webhook_configured && (
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => toggleClearCredential('dingtalk_webhook')}
                >
                  {clearOnSave.dingtalk_webhook ? (
                    <RotateCcw data-icon='inline-start' />
                  ) : (
                    <Trash2 data-icon='inline-start' />
                  )}
                  {clearOnSave.dingtalk_webhook
                    ? t('Cancel clearing')
                    : t('Clear saved value')}
                </Button>
              )}
            </div>
            <p className='text-muted-foreground text-xs'>
              {t('Leave blank to keep the existing credential')}
            </p>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Official endpoint: https://oapi.dingtalk.com/robot/send?access_token=...'
              )}
            </p>
          </div>

          <div className='space-y-2'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <Label htmlFor='business-report-dingtalk-secret'>
                {t('DingTalk signature secret (optional)')}
              </Label>
              {renderCredentialStatus(
                'dingtalk_secret',
                settings.dingtalk_secret_configured
              )}
            </div>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
              <PasswordInput
                id='business-report-dingtalk-secret'
                autoComplete='new-password'
                className='min-w-0 flex-1'
                value={credentials.dingtalk_secret}
                onChange={(event) =>
                  updateCredential('dingtalk_secret', event.target.value)
                }
                placeholder={t('Enter a new signature secret')}
              />
              {settings.dingtalk_secret_configured && (
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => toggleClearCredential('dingtalk_secret')}
                >
                  {clearOnSave.dingtalk_secret ? (
                    <RotateCcw data-icon='inline-start' />
                  ) : (
                    <Trash2 data-icon='inline-start' />
                  )}
                  {clearOnSave.dingtalk_secret
                    ? t('Cancel clearing')
                    : t('Clear saved value')}
                </Button>
              )}
            </div>
            <p className='text-muted-foreground text-xs'>
              {t('Leave blank to keep the saved secret')}
            </p>
            <p className='text-muted-foreground text-xs'>
              {t('The optional signature secret must start with SEC.')}
            </p>
          </div>
        </section>

        <Alert data-settings-form-span='full'>
          <AlertDescription className='space-y-1'>
            <p>
              {t(
                'Schedule: every Monday at 09:00 Asia/Shanghai, covering the previous Monday 00:00 through this Monday 00:00.'
              )}
            </p>
            <p>
              {t(
                'Revenue includes successful, non-gift top-ups, including historical top-ups from deleted accounts.'
              )}
            </p>
            <p>
              {t(
                'Registration and paid-user counts exclude soft-deleted accounts; paid users are counted once per report period.'
              )}
            </p>
            <p>
              {t(
                'Growth is “New” when the baseline is zero and the current value is positive; it is 0% when both are zero.'
              )}
            </p>
          </AlertDescription>
        </Alert>

        {saveFailed && (
          <Alert variant='destructive' data-settings-form-span='full'>
            <AlertDescription>
              {t(
                'Could not save settings. Your entries are kept so you can retry.'
              )}
            </AlertDescription>
          </Alert>
        )}

        <div data-settings-form-span='full' className='flex justify-end'>
          <Button type='submit' disabled={saveMutation.isPending}>
            {saveMutation.isPending && (
              <LoaderCircle data-icon='inline-start' className='animate-spin' />
            )}
            {saveMutation.isPending ? t('Saving...') : t('Save settings')}
          </Button>
        </div>
      </SettingsForm>
    </SettingsCard>
  )
}
