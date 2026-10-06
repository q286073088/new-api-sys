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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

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
import type { OfficialProvider } from '@/features/wallet/official-payment-api'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  SettingsFormGrid,
  SettingsSwitchItem,
  SettingsSwitchContent,
} from '../components/settings-form-layout'

const schema = z.object({
  version: z.number(),
  provider: z.enum(['alipay_official', 'wechat_official']),
  enabled: z.boolean(),
  desktop: z.boolean(),
  mobile: z.boolean(),
  sandbox: z.boolean(),
  app_id: z.string().max(64),
  merchant_id: z.string().max(64),
  private_key: z.string().max(16384),
  verification_mode: z.enum(['public_key', 'certificate']),
  public_key: z.string().max(16384),
  public_key_id: z.string().max(128),
  app_certificate: z.string().max(16384),
  root_certificate: z.string().max(16384),
  platform_certificate: z.string().max(16384),
  certificate_serial: z.string().max(128),
  api_v3_key: z.string().max(32),
  website_url: z.string().max(2048),
  website_name: z.string().max(128),
  private_key_configured: z.boolean(),
  api_v3_key_configured: z.boolean(),
})
type Config = z.infer<typeof schema>
type TextField = {
  [K in keyof Config]: Config[K] extends string ? K : never
}[keyof Config]

export function OfficialPaymentSettings(props: { provider: OfficialProvider }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const configs = useQuery({
    queryKey: ['official-payment-settings'],
    queryFn: async (): Promise<Config[]> => {
      const response = await api.get('/api/option/official-payments')
      return requireServerSuccess(response.data).data
    },
  })
  const form = useForm<Config>({ resolver: zodResolver(schema) })
  const saved = configs.data?.find((item) => item.provider === props.provider)
  useEffect(() => {
    if (saved) form.reset(saved)
  }, [saved, form])
  const save = useMutation({
    mutationFn: async (values: Config): Promise<Config[]> => {
      const response = await api.put('/api/option/official-payments', values)
      return requireServerSuccess(response.data).data
    },
    onSuccess: (data) => {
      queryClient.setQueryData(['official-payment-settings'], data)
      toast.success(t('Settings saved successfully'))
    },
  })
  const mode = form.watch('verification_mode')
  const isWechat = props.provider === 'wechat_official'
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
      label: t('Payment platform public key'),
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
    return (
      <p>{configs.isError ? t('Failed to load settings') : t('Loading...')}</p>
    )
  }
  return (
    <Form {...form}>
      <div className='space-y-6'>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Save this channel separately. Existing orders keep their original merchant configuration.'
          )}
        </p>
        <SettingsFormGrid>
          {(
            [
              ['enabled', t('Enable official payment')],
              ['desktop', t('Desktop payment')],
              ['mobile', t('Mobile browser payment')],
              ...(!isWechat ? [['sandbox', t('Sandbox mode')]] : []),
            ] as [
              keyof Pick<Config, 'enabled' | 'desktop' | 'mobile' | 'sandbox'>,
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
                      checked={field.value}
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
                <Select value={field.value} onValueChange={field.onChange}>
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
      </div>
    </Form>
  )
}
