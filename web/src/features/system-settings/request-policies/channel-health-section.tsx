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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMemo, useRef, useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'
import { parseHttpStatusCodeRules } from '@/lib/http-status-code-rules'

import {
  SettingsControlChildren,
  SettingsControlGroup,
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { safeNumberFieldProps } from '../utils/numeric-field'
import { ChannelAlertNotificationSettings } from './channel-alert-notification-settings'
import type { HealthSettings } from './defaults'
import { useSavePolicy } from './use-save-policy'

const parseExcludedStatusCodes = (value: string) => {
  const tokens = value
    .split(/[\s,]+/)
    .map((token) => token.trim())
    .filter(Boolean)
  const codes: number[] = []
  for (const token of tokens) {
    const code = Number(token)
    if (!Number.isInteger(code) || code < 100 || code > 599) {
      return { ok: false, codes }
    }
    codes.push(code)
  }
  return { ok: true, codes }
}

const numericString = z.string().refine((value) => {
  const trimmed = value.trim()
  if (!trimmed) return true
  return !Number.isNaN(Number(trimmed)) && Number(trimmed) >= 0
}, 'Enter a non-negative number or leave empty')

const channelTestModes = [
  'scheduled_all',
  'auto_ban_only',
  'passive_recovery',
] as const
type ChannelTestMode = (typeof channelTestModes)[number]
const MAX_CHANNEL_TEST_CONCURRENCY = 32

const createChannelHealthSchema = (
  t: (key: string, options?: Record<string, unknown>) => string
) =>
  z
    .object({
      ChannelDisableThreshold: numericString,
      AutomaticDisableChannelEnabled: z.boolean(),
      AutomaticEnableChannelEnabled: z.boolean(),
      AutomaticDisableKeywords: z.string(),
      AutomaticDisableStatusCodes: z.string(),
      perf_metrics_setting: z.object({
        exclude_errors_enabled: z.boolean(),
        excluded_status_codes: z
          .string()
          .refine(
            (value) => parseExcludedStatusCodes(value).ok,
            t('Use comma-separated HTTP status codes from 100 to 599.')
          ),
      }),
      monitor_setting: z.object({
        channel_test_prompt: z
          .string()
          .max(20000, t('Test prompt must not exceed 20,000 characters')),
        channel_test_max_tokens: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Test output limit must be between 1 and 32,768 tokens'))
          .max(
            32768,
            t('Test output limit must be between 1 and 32,768 tokens')
          ),
        auto_test_channel_enabled: z.boolean(),
        auto_test_channel_minutes: z.coerce
          .number()
          .int()
          .min(1, t('Interval must be at least 1 minute')),
        channel_test_concurrency: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Channel test concurrency must be between 1 and 32'))
          .max(
            MAX_CHANNEL_TEST_CONCURRENCY,
            t('Channel test concurrency must be between 1 and 32')
          ),
        channel_test_mode: z.enum(channelTestModes),
        channel_latency_alert_enabled: z.boolean(),
        channel_latency_threshold_seconds: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('First-byte threshold must be between 1 and 600 seconds'))
          .max(
            600,
            t('First-byte threshold must be between 1 and 600 seconds')
          ),
        channel_latency_alert_consecutive: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Consecutive alerts must be between 1 and 100 requests'))
          .max(100, t('Consecutive alerts must be between 1 and 100 requests')),
        channel_latency_alert_cooldown_minutes: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Alert cooldown must be between 1 and 1,440 minutes'))
          .max(1_440, t('Alert cooldown must be between 1 and 1,440 minutes')),
        channel_error_auto_disable_enabled: z.boolean(),
        channel_error_auto_disable_consecutive: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Consecutive errors must be between 1 and 100'))
          .max(100, t('Consecutive errors must be between 1 and 100')),
        user_spend_alert_enabled: z.boolean(),
        user_spend_alert_window_minutes: z.coerce
          .number()
          .int(t('Enter a positive integer'))
          .min(1, t('Spend alert window must be between 1 and 1,440 minutes'))
          .max(
            1440,
            t('Spend alert window must be between 1 and 1,440 minutes')
          ),
        user_spend_alert_threshold: z.coerce
          .number()
          .positive(t('Spend alert threshold must be greater than 0'))
          .max(1000000, t('Spend alert threshold must not exceed 1,000,000')),
      }),
    })
    .superRefine((values, ctx) => {
      const disableParsed = parseHttpStatusCodeRules(
        values.AutomaticDisableStatusCodes
      )
      if (!disableParsed.ok) {
        ctx.addIssue({
          code: 'custom',
          path: ['AutomaticDisableStatusCodes'],
          message: t('Invalid status code rules: {{tokens}}', {
            tokens: disableParsed.invalidTokens.join(', '),
          }),
        })
      }
    })

type ChannelHealthSchema = ReturnType<typeof createChannelHealthSchema>
type ChannelHealthFormValues = z.output<ChannelHealthSchema>
type ChannelHealthFormInput = z.input<ChannelHealthSchema>

type ChannelHealthSectionProps = {
  defaultValues: HealthSettings
}

function normalizeLineEndings(value: string) {
  return value.replaceAll('\r\n', '\n')
}

type NormalizedChannelHealthValues = {
  ChannelDisableThreshold: string
  AutomaticDisableChannelEnabled: boolean
  AutomaticEnableChannelEnabled: boolean
  AutomaticDisableKeywords: string
  AutomaticDisableStatusCodes: string
  'perf_metrics_setting.exclude_errors_enabled': boolean
  'perf_metrics_setting.excluded_status_codes': string
  'monitor_setting.channel_test_prompt': string
  'monitor_setting.channel_test_max_tokens': number
  'monitor_setting.auto_test_channel_enabled': boolean
  'monitor_setting.auto_test_channel_minutes': number
  'monitor_setting.channel_test_concurrency': number
  'monitor_setting.channel_test_mode': ChannelTestMode
  'monitor_setting.channel_latency_alert_enabled': boolean
  'monitor_setting.channel_latency_threshold_seconds': number
  'monitor_setting.channel_latency_alert_consecutive': number
  'monitor_setting.channel_latency_alert_cooldown_minutes': number
  'monitor_setting.channel_error_auto_disable_enabled': boolean
  'monitor_setting.channel_error_auto_disable_consecutive': number
  'monitor_setting.user_spend_alert_enabled': boolean
  'monitor_setting.user_spend_alert_window_minutes': number
  'monitor_setting.user_spend_alert_threshold': number
}

function normalizeChannelTestMode(value?: string): ChannelTestMode {
  if (value === 'auto_ban_only' || value === 'passive_recovery') {
    return value
  }
  return 'scheduled_all'
}

const buildFormDefaults = (
  defaults: ChannelHealthSectionProps['defaultValues']
): ChannelHealthFormInput => ({
  ChannelDisableThreshold: defaults.ChannelDisableThreshold ?? '',
  AutomaticDisableChannelEnabled: defaults.AutomaticDisableChannelEnabled,
  AutomaticEnableChannelEnabled: defaults.AutomaticEnableChannelEnabled,
  AutomaticDisableKeywords: normalizeLineEndings(
    defaults.AutomaticDisableKeywords ?? ''
  ),
  AutomaticDisableStatusCodes: defaults.AutomaticDisableStatusCodes ?? '',
  perf_metrics_setting: {
    exclude_errors_enabled:
      defaults['perf_metrics_setting.exclude_errors_enabled'],
    excluded_status_codes:
      defaults['perf_metrics_setting.excluded_status_codes'] ?? '',
  },
  monitor_setting: {
    channel_test_prompt: normalizeLineEndings(
      defaults['monitor_setting.channel_test_prompt'] ?? ''
    ),
    channel_test_max_tokens:
      defaults['monitor_setting.channel_test_max_tokens'],
    auto_test_channel_enabled:
      defaults['monitor_setting.auto_test_channel_enabled'],
    auto_test_channel_minutes:
      defaults['monitor_setting.auto_test_channel_minutes'],
    channel_test_concurrency:
      defaults['monitor_setting.channel_test_concurrency'],
    channel_test_mode: normalizeChannelTestMode(
      defaults['monitor_setting.channel_test_mode']
    ),
    channel_latency_alert_enabled:
      defaults['monitor_setting.channel_latency_alert_enabled'],
    channel_latency_threshold_seconds:
      defaults['monitor_setting.channel_latency_threshold_seconds'],
    channel_latency_alert_consecutive:
      defaults['monitor_setting.channel_latency_alert_consecutive'],
    channel_latency_alert_cooldown_minutes:
      defaults['monitor_setting.channel_latency_alert_cooldown_minutes'],
    channel_error_auto_disable_enabled:
      defaults['monitor_setting.channel_error_auto_disable_enabled'],
    channel_error_auto_disable_consecutive:
      defaults['monitor_setting.channel_error_auto_disable_consecutive'],
    user_spend_alert_enabled:
      defaults['monitor_setting.user_spend_alert_enabled'],
    user_spend_alert_window_minutes:
      defaults['monitor_setting.user_spend_alert_window_minutes'],
    user_spend_alert_threshold:
      defaults['monitor_setting.user_spend_alert_threshold'],
  },
})

const normalizeDefaults = (
  defaults: ChannelHealthSectionProps['defaultValues']
): NormalizedChannelHealthValues => ({
  ChannelDisableThreshold: (defaults.ChannelDisableThreshold ?? '').trim(),
  AutomaticDisableChannelEnabled: defaults.AutomaticDisableChannelEnabled,
  AutomaticEnableChannelEnabled: defaults.AutomaticEnableChannelEnabled,
  AutomaticDisableKeywords: normalizeLineEndings(
    defaults.AutomaticDisableKeywords ?? ''
  ),
  AutomaticDisableStatusCodes: parseHttpStatusCodeRules(
    defaults.AutomaticDisableStatusCodes ?? ''
  ).normalized,
  'perf_metrics_setting.exclude_errors_enabled':
    defaults['perf_metrics_setting.exclude_errors_enabled'],
  'perf_metrics_setting.excluded_status_codes':
    defaults['perf_metrics_setting.excluded_status_codes'] ?? '',
  'monitor_setting.channel_test_prompt': normalizeLineEndings(
    defaults['monitor_setting.channel_test_prompt'] ?? ''
  ).trim(),
  'monitor_setting.channel_test_max_tokens':
    defaults['monitor_setting.channel_test_max_tokens'],
  'monitor_setting.auto_test_channel_enabled':
    defaults['monitor_setting.auto_test_channel_enabled'],
  'monitor_setting.auto_test_channel_minutes':
    defaults['monitor_setting.auto_test_channel_minutes'],
  'monitor_setting.channel_test_concurrency':
    defaults['monitor_setting.channel_test_concurrency'],
  'monitor_setting.channel_test_mode': normalizeChannelTestMode(
    defaults['monitor_setting.channel_test_mode']
  ),
  'monitor_setting.channel_latency_alert_enabled':
    defaults['monitor_setting.channel_latency_alert_enabled'],
  'monitor_setting.channel_latency_threshold_seconds':
    defaults['monitor_setting.channel_latency_threshold_seconds'],
  'monitor_setting.channel_latency_alert_consecutive':
    defaults['monitor_setting.channel_latency_alert_consecutive'],
  'monitor_setting.channel_latency_alert_cooldown_minutes':
    defaults['monitor_setting.channel_latency_alert_cooldown_minutes'],
  'monitor_setting.channel_error_auto_disable_enabled':
    defaults['monitor_setting.channel_error_auto_disable_enabled'],
  'monitor_setting.channel_error_auto_disable_consecutive':
    defaults['monitor_setting.channel_error_auto_disable_consecutive'],
  'monitor_setting.user_spend_alert_enabled':
    defaults['monitor_setting.user_spend_alert_enabled'],
  'monitor_setting.user_spend_alert_window_minutes':
    defaults['monitor_setting.user_spend_alert_window_minutes'],
  'monitor_setting.user_spend_alert_threshold':
    defaults['monitor_setting.user_spend_alert_threshold'],
})

const normalizeFormValues = (
  values: ChannelHealthFormValues
): NormalizedChannelHealthValues => ({
  ChannelDisableThreshold: values.ChannelDisableThreshold.trim(),
  AutomaticDisableChannelEnabled: values.AutomaticDisableChannelEnabled,
  AutomaticEnableChannelEnabled: values.AutomaticEnableChannelEnabled,
  AutomaticDisableKeywords: normalizeLineEndings(
    values.AutomaticDisableKeywords
  ),
  AutomaticDisableStatusCodes: parseHttpStatusCodeRules(
    values.AutomaticDisableStatusCodes
  ).normalized,
  'perf_metrics_setting.exclude_errors_enabled':
    values.perf_metrics_setting.exclude_errors_enabled,
  'perf_metrics_setting.excluded_status_codes':
    values.perf_metrics_setting.excluded_status_codes.trim(),
  'monitor_setting.channel_test_prompt': normalizeLineEndings(
    values.monitor_setting.channel_test_prompt
  ).trim(),
  'monitor_setting.channel_test_max_tokens':
    values.monitor_setting.channel_test_max_tokens,
  'monitor_setting.auto_test_channel_enabled':
    values.monitor_setting.auto_test_channel_enabled,
  'monitor_setting.auto_test_channel_minutes':
    values.monitor_setting.auto_test_channel_minutes,
  'monitor_setting.channel_test_concurrency':
    values.monitor_setting.channel_test_concurrency,
  'monitor_setting.channel_test_mode': values.monitor_setting.channel_test_mode,
  'monitor_setting.channel_latency_alert_enabled':
    values.monitor_setting.channel_latency_alert_enabled,
  'monitor_setting.channel_latency_threshold_seconds':
    values.monitor_setting.channel_latency_threshold_seconds,
  'monitor_setting.channel_latency_alert_consecutive':
    values.monitor_setting.channel_latency_alert_consecutive,
  'monitor_setting.channel_latency_alert_cooldown_minutes':
    values.monitor_setting.channel_latency_alert_cooldown_minutes,
  'monitor_setting.channel_error_auto_disable_enabled':
    values.monitor_setting.channel_error_auto_disable_enabled,
  'monitor_setting.channel_error_auto_disable_consecutive':
    values.monitor_setting.channel_error_auto_disable_consecutive,
  'monitor_setting.user_spend_alert_enabled':
    values.monitor_setting.user_spend_alert_enabled,
  'monitor_setting.user_spend_alert_window_minutes':
    values.monitor_setting.user_spend_alert_window_minutes,
  'monitor_setting.user_spend_alert_threshold':
    values.monitor_setting.user_spend_alert_threshold,
})

export function ChannelHealthSection({
  defaultValues,
}: ChannelHealthSectionProps) {
  const { t } = useTranslation()
  const updateOption = useSavePolicy()
  const channelHealthSchema = createChannelHealthSchema(t)
  const baselineRef = useRef<NormalizedChannelHealthValues>(
    normalizeDefaults(defaultValues)
  )

  const formDefaults = useMemo(
    () => buildFormDefaults(defaultValues),
    [defaultValues]
  )

  const form = useForm<
    ChannelHealthFormInput,
    unknown,
    ChannelHealthFormValues
  >({
    resolver: zodResolver(channelHealthSchema),
    defaultValues: formDefaults,
  })

  useResetForm(form, formDefaults)
  useEffect(() => {
    baselineRef.current = normalizeDefaults(defaultValues)
  }, [defaultValues])

  const autoDisableStatusCodes = form.watch('AutomaticDisableStatusCodes')
  const channelTestMode = form.watch('monitor_setting.channel_test_mode')
  let channelTestModeDescription: string
  switch (channelTestMode) {
    case 'auto_ban_only':
      channelTestModeDescription = t(
        'Periodically checks only channels with auto-disable enabled, excluding manually disabled channels.'
      )
      break
    case 'passive_recovery':
      channelTestModeDescription = t(
        'Does not check healthy channels. It only rechecks auto-disabled channels and restores them after they recover.'
      )
      break
    default:
      channelTestModeDescription = t(
        'Periodically checks all channels except manually disabled ones to detect failures and recover channels automatically.'
      )
  }
  const autoDisableParsed = useMemo(
    () => parseHttpStatusCodeRules(autoDisableStatusCodes),
    [autoDisableStatusCodes]
  )

  const onSubmit = async (values: ChannelHealthFormValues) => {
    const normalized = normalizeFormValues(values)
    const updates = (
      Object.keys(normalized) as Array<keyof NormalizedChannelHealthValues>
    ).filter((key) => normalized[key] !== baselineRef.current[key])

    if (updates.length === 0) {
      toast.info(t('No changes to save'))
      return
    }

    try {
      await updateOption.mutateAsync(
        Object.fromEntries(updates.map((key) => [key, String(normalized[key])]))
      )
      baselineRef.current = normalized
    } catch (error) {
      handleServerError(error)
    }
  }

  return (
    <SettingsSection title={t('Channel health')}>
      <div className='text-muted-foreground space-y-1 text-sm'>
        <p>{t('Source: global settings. Changes take effect after saving.')}</p>
        <p>
          {form.watch('AutomaticDisableChannelEnabled')
            ? t(
                'Channels must also enable Auto Ban before automatic disabling can take effect.'
              )
            : t(
                'With these settings, automatic disabling is off for all channels.'
              )}
        </p>
        {form.watch('AutomaticEnableChannelEnabled') &&
          !form.watch('monitor_setting.auto_test_channel_enabled') && (
            <p>
              {t(
                'Scheduled recovery is off. Bulk channel tests can still re-enable automatically disabled channels.'
              )}
            </p>
          )}
      </div>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={form.formState.isSubmitting}
          />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>
              {t('Channel health checks')}
            </h4>
            <SettingsFormGrid>
              <SettingsControlGroup>
                <FormField
                  control={form.control}
                  name='monitor_setting.auto_test_channel_enabled'
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{t('Scheduled channel tests')}</FormLabel>
                        <FormDescription>
                          {t(
                            'Run background checks using the selected test mode'
                          )}
                        </FormDescription>
                      </SettingsSwitchContent>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </SettingsSwitchItem>
                  )}
                />

                <SettingsControlChildren
                  role='group'
                  aria-label={t('Scheduled test options')}
                  className='grid gap-x-5 gap-y-4 lg:grid-cols-2'
                >
                  <FormField
                    control={form.control}
                    name='monitor_setting.channel_test_prompt'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Channel test prompt')}</FormLabel>
                        <FormControl>
                          <Textarea
                            {...field}
                            className='min-h-28'
                            placeholder={t(
                              'Enter a question to evaluate model responses'
                            )}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Used for manual and scheduled text-model tests. Leave blank to compare 9.11 and 9.9.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                  <FormField
                    control={form.control}
                    name='monitor_setting.channel_test_max_tokens'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Test maximum output tokens')}</FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            min={1}
                            max={32768}
                            step={1}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Allow enough tokens for the answer and any model reasoning. Default: 4,096.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                  <FormField
                    control={form.control}
                    name='monitor_setting.channel_test_mode'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Channel test mode')}</FormLabel>
                        <Select
                          items={[
                            {
                              value: 'scheduled_all',
                              label: t('Actively check all channels'),
                            },
                            {
                              value: 'auto_ban_only',
                              label: t(
                                'Actively check auto-disable-enabled channels'
                              ),
                            },
                            {
                              value: 'passive_recovery',
                              label: t('Check channels awaiting recovery only'),
                            },
                          ]}
                          value={field.value}
                          onValueChange={field.onChange}
                        >
                          <FormControl>
                            <SelectTrigger className='w-full'>
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent alignItemWithTrigger={false}>
                            <SelectGroup>
                              <SelectItem value='scheduled_all'>
                                {t('Actively check all channels')}
                              </SelectItem>
                              <SelectItem value='auto_ban_only'>
                                {t(
                                  'Actively check auto-disable-enabled channels'
                                )}
                              </SelectItem>
                              <SelectItem value='passive_recovery'>
                                {t('Check channels awaiting recovery only')}
                              </SelectItem>
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                        <FormDescription>
                          {channelTestModeDescription}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='monitor_setting.auto_test_channel_minutes'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Test interval (minutes)')}</FormLabel>
                        <FormControl>
                          <Input
                            type='number'
                            min={1}
                            step={1}
                            {...safeNumberFieldProps(field)}
                          />
                        </FormControl>
                        <FormDescription>
                          {channelTestMode === 'passive_recovery'
                            ? t(
                                'How frequently the system checks auto-disabled channels for recovery'
                              )
                            : t('Time between scheduled channel checks')}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </SettingsControlChildren>
              </SettingsControlGroup>

              <FormField
                control={form.control}
                name='monitor_setting.channel_test_concurrency'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Channel test concurrency')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={MAX_CHANNEL_TEST_CONCURRENCY}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Maximum number of channels tested at the same time (1-32)'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticEnableChannelEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Re-enable on success')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Successful scheduled or bulk checks can restore automatically disabled channels. Manually disabled channels stay disabled.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>{t('First-byte alerts')}</h4>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Checks streamed requests every 10 minutes and sends alerts through the separately configured WeCom robot when a channel keeps missing its first-byte target. Channels without requests are ignored.'
              )}
            </p>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='monitor_setting.channel_latency_alert_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Channel first-byte alerts')}</FormLabel>
                      <FormDescription>
                        {t(
                          'The master node runs this check every 10 minutes in the background; client requests are never blocked.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
              <FormField
                control={form.control}
                name='monitor_setting.channel_latency_threshold_seconds'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('First-byte threshold (seconds)')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={600}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'A streamed request is slow when its first byte takes longer than this value. Slow first-byte requests only trigger alerts, not automatic disabling.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='monitor_setting.channel_latency_alert_consecutive'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Consecutive slow requests')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={100}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Number of consecutive slow requests that triggers an alert. A normal request resets the count.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='monitor_setting.channel_latency_alert_cooldown_minutes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Alert cooldown (minutes)')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={1440}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Minimum time before the same channel can trigger another alert.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>
              {t('Consecutive channel errors')}
            </h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='monitor_setting.channel_error_auto_disable_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>
                        {t('Auto-disable after consecutive errors')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'Only consecutive upstream failures count; success resets the count. Disabling also requires global auto-disable and channel AutoBan. Monitoring anomalies only alert and never disable channels.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
              <FormField
                control={form.control}
                name='monitor_setting.channel_error_auto_disable_consecutive'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {t('Consecutive errors before disabling')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={100}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Runs every 10 minutes on the master node. Only channels with requests are checked; monitoring anomalies only alert and never disable channels.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>{t('User spend alerts')}</h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='monitor_setting.user_spend_alert_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Alert on high user spend')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Alerts with the top 3 users whose settled net spend exceeds the threshold. Windows shorter than 10 minutes may be missed between checks.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
              <FormField
                control={form.control}
                name='monitor_setting.user_spend_alert_window_minutes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Spend alert window (minutes)')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={1440}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Window for calculating settled net spend (1-1,440 minutes).'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='monitor_setting.user_spend_alert_threshold'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Spend alert threshold')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={0.000001}
                        max={1000000}
                        step='any'
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Uses the site’s current quota display unit.')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>
              {t('Model square statistics')}
            </h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='perf_metrics_setting.exclude_errors_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Exclude selected failures')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Do not count selected failed response status codes in model square success-rate metrics.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
              <FormField
                control={form.control}
                name='perf_metrics_setting.excluded_status_codes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Excluded status codes')}</FormLabel>
                    <FormControl>
                      <Input {...field} placeholder={t('e.g. 429, 500, 503')} />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Use comma-separated HTTP status codes from 100 to 599.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div className='flex min-w-0 flex-col gap-4'>
            <h4 className='text-sm font-medium'>{t('Auto-disable rules')}</h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='AutomaticDisableChannelEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Disable on failure')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Apply disable rules to upstream request errors and scheduled or bulk health checks'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />

              <FormField
                control={form.control}
                name='ChannelDisableThreshold'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {t('Health check timeout threshold (seconds)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={0}
                        step={1}
                        value={field.value}
                        onChange={(event) => field.onChange(event.target.value)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Scheduled or bulk health checks can disable a channel when this duration is exceeded, if both global and channel auto-disable are enabled.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticDisableStatusCodes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Auto-disable status codes')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t('e.g. 401, 403, 429, 500-599')}
                        value={field.value}
                        onChange={(event) => field.onChange(event.target.value)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Accepts comma-separated status codes and inclusive ranges.'
                      )}{' '}
                      {autoDisableParsed.ok &&
                        autoDisableParsed.normalized &&
                        autoDisableParsed.normalized !== field.value.trim() && (
                          <span className='text-muted-foreground'>
                            {t('Normalized:')} {autoDisableParsed.normalized}
                          </span>
                        )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='AutomaticDisableKeywords'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Failure keywords')}</FormLabel>
                    <FormControl>
                      <Textarea
                        rows={6}
                        placeholder={t('one keyword per line')}
                        {...field}
                        onChange={(event) => field.onChange(event.target.value)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'If an upstream error contains any of these keywords (case insensitive), the channel will be disabled automatically.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>
        </SettingsForm>
      </Form>
      <Separator />
      <div className='flex min-w-0 flex-col gap-4'>
        <h4 className='text-sm font-medium'>
          {t('Channel alert notifications')}
        </h4>
        <ChannelAlertNotificationSettings />
      </div>
    </SettingsSection>
  )
}
