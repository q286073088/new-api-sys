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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RotateCcw, Trash2 } from 'lucide-react'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { PasswordInput } from '@/components/password-input'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import {
  SettingsForm,
  SettingsSwitchField,
} from '@/features/system-settings/components/settings-form-layout'
import { api } from '@/lib/api'
import {
  createServerError,
  getServerErrorMessage,
} from '@/lib/server-error-message'

const SETTINGS_URL = '/api/option/channel-alert-notification'
const QUERY_KEY = ['channel-alert-notification-settings']

type NotificationSettings = {
  wecom_enabled: boolean
  wecom_webhook_configured: boolean
}

type SettingsResponse = {
  success: boolean
  message?: string
  data?: NotificationSettings
}

type UpdatePayload = {
  wecom_enabled?: boolean
  wecom_webhook?: string
}

const officialWebhookPrefix =
  'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?'

function isOfficialWeComWebhook(value: string): boolean {
  if (!value.startsWith(officialWebhookPrefix)) return false

  try {
    const url = new URL(value)
    const keys = url.searchParams.getAll('key')
    return (
      url.origin === 'https://qyapi.weixin.qq.com' &&
      url.pathname === '/cgi-bin/webhook/send' &&
      !url.username &&
      !url.password &&
      !url.hash &&
      url.searchParams.size === 1 &&
      keys.length === 1 &&
      /^[A-Za-z0-9_-]{1,256}$/.test(keys[0])
    )
  } catch {
    return false
  }
}

const createNotificationSchema = (t: (key: string) => string) =>
  z.object({
    wecom_enabled: z.boolean(),
    wecom_webhook: z
      .string()
      .refine(
        (value) => !value.trim() || isOfficialWeComWebhook(value.trim()),
        t('Must be a valid URL')
      ),
    clear_saved_webhook: z.boolean(),
  })

type NotificationFormValues = z.infer<
  ReturnType<typeof createNotificationSchema>
>

async function readSettings(fallback: string): Promise<NotificationSettings> {
  const response = await api.get<SettingsResponse>(SETTINGS_URL)
  if (!response.data.success || !response.data.data) {
    throw createServerError(response.data, fallback)
  }
  return response.data.data
}

async function saveSettings(
  payload: UpdatePayload,
  fallback: string
): Promise<NotificationSettings> {
  const response = await api.put<SettingsResponse>(SETTINGS_URL, payload)
  if (!response.data.success || !response.data.data) {
    throw createServerError(response.data, fallback)
  }
  return response.data.data
}

export function ChannelAlertNotificationSettings() {
  const { t } = useTranslation()
  const settingsQuery = useQuery({
    queryKey: QUERY_KEY,
    queryFn: () => readSettings(t('Could not load notification settings.')),
    retry: false,
    meta: { errorToast: false },
  })

  if (settingsQuery.isLoading) {
    return (
      <LoadingState inline message={t('Loading notification settings...')} />
    )
  }

  if (!settingsQuery.data) {
    return (
      <ErrorState
        className='min-h-40'
        title={t('Could not load notification settings.')}
        description={getServerErrorMessage(
          settingsQuery.error,
          t('Could not load notification settings.')
        )}
        onRetry={() => void settingsQuery.refetch()}
      />
    )
  }

  return <NotificationForm settings={settingsQuery.data} />
}

function NotificationForm(props: { settings: NotificationSettings }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const form = useForm<NotificationFormValues>({
    resolver: zodResolver(createNotificationSchema(t)),
    defaultValues: {
      wecom_enabled: props.settings.wecom_enabled,
      wecom_webhook: '',
      clear_saved_webhook: false,
    },
  })
  const { dirtyFields } = form.formState

  useEffect(() => {
    form.reset(
      {
        wecom_enabled: props.settings.wecom_enabled,
        wecom_webhook: '',
        clear_saved_webhook: false,
      },
      { keepDirtyValues: true }
    )
  }, [form, props.settings])
  const saveMutation = useMutation({
    mutationFn: (payload: UpdatePayload) =>
      saveSettings(payload, t('Could not save notification settings.')),
    meta: { errorToast: false },
    onSuccess: (savedSettings) => {
      form.reset({
        wecom_enabled: savedSettings.wecom_enabled,
        wecom_webhook: '',
        clear_saved_webhook: false,
      })
      queryClient.setQueryData(QUERY_KEY, savedSettings)
      toast.success(t('Settings saved.'))
    },
  })

  function handleSubmit(values: NotificationFormValues): void {
    if (saveMutation.isPending) return
    const payload: UpdatePayload = {}
    if (
      dirtyFields.wecom_enabled &&
      values.wecom_enabled !== props.settings.wecom_enabled
    ) {
      payload.wecom_enabled = values.wecom_enabled
    }
    if (values.clear_saved_webhook && props.settings.wecom_webhook_configured) {
      payload.wecom_webhook = ''
    } else if (values.wecom_webhook.trim()) {
      payload.wecom_webhook = values.wecom_webhook.trim()
    }

    if (Object.keys(payload).length === 0) {
      toast.info(t('No changes to save'))
      return
    }
    saveMutation.mutate(payload)
  }

  const clearOnSave = form.watch('clear_saved_webhook')
  const enabled = form.watch('wecom_enabled')
  const webhookValue = form.watch('wecom_webhook')
  const hasChanges =
    (dirtyFields.wecom_enabled && enabled !== props.settings.wecom_enabled) ||
    !!webhookValue.trim() ||
    (clearOnSave && props.settings.wecom_webhook_configured)
  let credentialLabel = t('Not configured')
  let credentialVariant: 'outline' | 'secondary' = 'outline'
  if (clearOnSave) {
    credentialLabel = t('Will clear on save')
  } else if (props.settings.wecom_webhook_configured) {
    credentialLabel = t('Configured')
    credentialVariant = 'secondary'
  }

  return (
    <Form {...form}>
      <SettingsForm
        onSubmit={form.handleSubmit(handleSubmit)}
        className='grid-cols-1 gap-y-4'
      >
        <FormField
          control={form.control}
          name='wecom_enabled'
          render={({ field }) => (
            <SettingsSwitchField
              controlId='channel-alert-wecom-enabled'
              checked={field.value}
              disabled={saveMutation.isPending}
              onCheckedChange={field.onChange}
              label={t('Enable WeCom channel alerts')}
              description={t(
                'Channel and user spend alerts share this robot. It is independent of weekly business reports.'
              )}
            />
          )}
        />
        <div data-settings-form-span='full' className='space-y-2'>
          <FormField
            control={form.control}
            name='wecom_webhook'
            render={({ field }) => (
              <FormItem>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <FormLabel>{t('WeCom webhook URL')}</FormLabel>
                  <Badge variant={credentialVariant}>{credentialLabel}</Badge>
                </div>
                <div className='flex flex-col gap-2 sm:flex-row sm:items-start'>
                  <div className='min-w-0 flex-1'>
                    <FormControl>
                      <PasswordInput
                        {...field}
                        autoComplete='new-password'
                        className='min-w-0'
                        value={field.value}
                        disabled={saveMutation.isPending}
                        onChange={(event) => {
                          field.onChange(event)
                          form.setValue('clear_saved_webhook', false, {
                            shouldDirty: true,
                          })
                        }}
                        placeholder={t('Enter a new WeCom webhook URL')}
                      />
                    </FormControl>
                    <FormMessage />
                  </div>
                  {props.settings.wecom_webhook_configured && (
                    <Button
                      type='button'
                      variant='outline'
                      disabled={saveMutation.isPending}
                      onClick={() => {
                        const next = !clearOnSave
                        form.setValue('wecom_webhook', '', {
                          shouldDirty: true,
                          shouldValidate: true,
                        })
                        form.setValue('clear_saved_webhook', next, {
                          shouldDirty: true,
                        })
                      }}
                    >
                      {clearOnSave ? (
                        <RotateCcw data-icon='inline-start' />
                      ) : (
                        <Trash2 data-icon='inline-start' />
                      )}
                      {clearOnSave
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
                {(!props.settings.wecom_webhook_configured || clearOnSave) &&
                  enabled &&
                  !webhookValue.trim() && (
                    <p className='text-muted-foreground text-xs'>
                      {t('Alerts are skipped until a webhook is configured.')}
                    </p>
                  )}
                {saveMutation.isError && (
                  <Alert variant='destructive'>
                    <AlertDescription>
                      {getServerErrorMessage(
                        saveMutation.error,
                        t('Could not save notification settings.')
                      )}
                    </AlertDescription>
                  </Alert>
                )}
                <div className='flex justify-end'>
                  <Button
                    type='submit'
                    disabled={saveMutation.isPending || !hasChanges}
                  >
                    {saveMutation.isPending
                      ? t('Saving...')
                      : t('Save notification settings')}
                  </Button>
                </div>
              </FormItem>
            )}
          />
        </div>
      </SettingsForm>
    </Form>
  )
}
