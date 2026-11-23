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
import { useEffect, useRef } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import type { OfficialProvider } from '@/features/wallet/official-payment-api'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

const schema = z.object({
  version: z.number(),
  provider: z.enum(['alipay_official', 'alipay_ai_web', 'wechat_official']),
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
export type OfficialPaymentConfig = z.infer<typeof schema>
export function useOfficialPaymentSettings(provider: OfficialProvider) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const configs = useQuery({
    queryKey: ['official-payment-settings'],
    queryFn: async (): Promise<OfficialPaymentConfig[]> => {
      const response = await api.get('/api/option/official-payments')
      return requireServerSuccess(response.data).data
    },
  })
  const form = useForm<OfficialPaymentConfig>({ resolver: zodResolver(schema) })
  const { isDirty } = form.formState
  const initialized = useRef(false)
  const saved = configs.data?.find((item) => item.provider === provider)
  useEffect(() => {
    // A refetch or saving the other channel must not discard unsaved edits.
    if (saved && (!initialized.current || !isDirty)) {
      form.reset(saved)
      initialized.current = true
    }
  }, [saved, form, isDirty])
  const save = useMutation({
    mutationFn: async (
      values: OfficialPaymentConfig
    ): Promise<OfficialPaymentConfig[]> => {
      const response = await api.put('/api/option/official-payments', values)
      return requireServerSuccess(response.data).data
    },
    onSuccess: (data) => {
      const updated = data.find((item) => item.provider === provider)
      if (updated) form.reset(updated)
      queryClient.setQueryData(['official-payment-settings'], data)
      toast.success(t('Settings saved successfully'))
    },
    onError: (error) => handleServerError(error),
  })
  return {
    form,
    saved,
    save,
    isDirty,
    isError: configs.isError,
    refetch: configs.refetch,
  }
}
