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
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { PasswordInput } from '@/components/password-input'
import { Button } from '@/components/ui/button'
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
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

import {
  SettingsFormGrid,
  SettingsSwitchItem,
  SettingsSwitchContent,
} from '../components/settings-form-layout'
import type {
  OfficialPaymentConfig,
  useOfficialPaymentSettings,
} from './use-official-payment-settings'

type TextField = {
  [K in keyof OfficialPaymentConfig]: OfficialPaymentConfig[K] extends string
    ? K
    : never
}[keyof OfficialPaymentConfig]

export function OfficialPaymentSettings(props: {
  settings: ReturnType<typeof useOfficialPaymentSettings>
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const { form, saved, save, isError } = props.settings
  const mode = form.watch('verification_mode')
  const isWechat = saved?.provider === 'wechat_official'
  const isAlipayAIWeb = saved?.provider === 'alipay_ai_web'
  const fields: {
    name: TextField
    label: string
    multiline?: boolean
    secret?: boolean
  }[] = [
    { name: 'app_id', label: t('App ID') },
    {
      name: 'merchant_id',
      label: isWechat ? t('Merchant ID') : t('Alipay seller ID'),
    },
    {
      name: 'private_key',
      label: t('Application private key'),
      multiline: true,
      secret: true,
    },
  ]
  if (isWechat) {
    fields.push(
      {
        name: 'certificate_serial',
        label: t('Merchant certificate serial number'),
      },
      { name: 'api_v3_key', label: t('API v3 key'), secret: true },
      { name: 'website_url', label: t('H5 website URL') },
      { name: 'website_name', label: t('H5 website name') }
    )
  }
  if (mode === 'certificate') {
    fields.push({
      name: 'platform_certificate',
      label: t('Payment platform certificate'),
      multiline: true,
    })
    if (!isWechat) {
      fields.push(
        {
          name: 'app_certificate',
          label: t('Application certificate'),
          multiline: true,
        },
        {
          name: 'root_certificate',
          label: t('Alipay root certificate'),
          multiline: true,
        }
      )
    }
  } else {
    fields.push({
      name: 'public_key',
      label: isWechat
        ? t('Payment platform public key')
        : t('Alipay public key'),
      multiline: true,
    })
    if (isWechat) {
      fields.push({
        name: 'public_key_id',
        label: t('WeChat Pay public key ID'),
      })
    }
  }
  if (!saved) {
    if (isError) {
      return (
        <ErrorState
          title={t('Failed to load settings')}
          onRetry={() => void props.settings.refetch()}
        />
      )
    }
    return <LoadingState />
  }
  return (
    <Form {...form}>
      <fieldset
        disabled={props.disabled || save.isPending}
        className='min-w-0 space-y-6'
      >
        <p className='text-muted-foreground text-sm'>
          {t(
            'Use Save all settings or save this channel below. Existing orders keep their original merchant configuration.'
          )}
        </p>
        {isAlipayAIWeb && (
          <div className='text-muted-foreground space-y-1 text-sm'>
            <p>
              {t(
                'Uses Alipay page payment for desktop and mobile web browsers.'
              )}
            </p>
            <ul className='list-disc space-y-1 pl-5'>
              <li>
                {t(
                  'Open and sign the Alipay AI web payment product in Alipay Open Platform before using this channel.'
                )}
              </li>
              <li>
                {t(
                  'Use the App ID, application private key, and Alipay public key or certificates from the same production application.'
                )}
              </li>
              <li>{t('Turn off Sandbox mode for production payments.')}</li>
              <li>
                {t(
                  'Configure a shared HTTPS public callback address to receive asynchronous payment notifications.'
                )}
              </li>
              <li>
                {t(
                  'If no callback address is configured, the browser return is followed by an active Alipay order query; production deployments should still configure and verify a public callback.'
                )}
              </li>
              <li>
                {t(
                  'An empty Alipay seller ID uses the Alipay account associated with the App ID.'
                )}
              </li>
            </ul>
          </div>
        )}
        <SettingsFormGrid>
          {(
            [
              ['enabled', t('Enable official payment')],
              ['desktop', t('Desktop payment')],
              ['mobile', t('Mobile browser payment')],
              ...(!isWechat ? [['sandbox', t('Sandbox mode')]] : []),
            ] as [
              keyof Pick<
                OfficialPaymentConfig,
                'enabled' | 'desktop' | 'mobile' | 'sandbox'
              >,
              string,
            ][]
          ).map(([name, label]) => (
            <FormField
              key={name}
              control={form.control}
              name={name}
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{label}</FormLabel>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value ?? false}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />
          ))}
          <FormField
            control={form.control}
            name='verification_mode'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Signature verification mode')}</FormLabel>
                <Select
                  value={field.value ?? 'public_key'}
                  onValueChange={field.onChange}
                >
                  <FormControl>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value='public_key'>
                      {t('Public key')}
                    </SelectItem>
                    <SelectItem value='certificate'>
                      {t('Certificate')}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <FormMessage />
              </FormItem>
            )}
          />
          {fields.map((item) => (
            <FormField
              key={item.name}
              control={form.control}
              name={item.name}
              render={({ field }) => {
                let input = <Input {...field} value={field.value ?? ''} />
                if (item.multiline) {
                  input = (
                    <Textarea
                      {...field}
                      value={field.value ?? ''}
                      rows={5}
                      autoComplete='off'
                      spellCheck={false}
                    />
                  )
                } else if (item.secret) {
                  input = (
                    <PasswordInput
                      {...field}
                      value={field.value ?? ''}
                      autoComplete='new-password'
                    />
                  )
                }
                return (
                  <FormItem>
                    <FormLabel>{item.label}</FormLabel>
                    <FormControl>{input}</FormControl>
                    {item.name === 'merchant_id' && !isWechat && (
                      <FormDescription>
                        {t(
                          'Optional. Leave blank to use the Alipay account linked to your merchant agreement.'
                        )}
                      </FormDescription>
                    )}
                    {item.secret && (
                      <FormDescription>
                        {t('Leave blank to keep the saved secret')}
                        {(item.name === 'private_key'
                          ? saved.private_key_configured
                          : saved.api_v3_key_configured) &&
                          ` · ${t('Configured')}`}
                      </FormDescription>
                    )}
                    <FormMessage />
                  </FormItem>
                )
              }}
            />
          ))}
        </SettingsFormGrid>
        <Button
          type='button'
          disabled={save.isPending}
          onClick={form.handleSubmit((values) => save.mutate(values))}
        >
          {t('Save this payment channel')}
        </Button>
      </fieldset>
    </Form>
  )
}
