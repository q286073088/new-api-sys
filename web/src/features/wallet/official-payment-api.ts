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
import { api } from '@/lib/api'
import {
  createServerError,
  requireServerSuccess,
} from '@/lib/server-error-message'

export type OfficialProvider =
  | 'alipay_official'
  | 'alipay_ai_web'
  | 'wechat_official'
export interface OfficialMethod {
  type: OfficialProvider
  desktop: boolean
  mobile: boolean
}
export interface OfficialPaymentRequest {
  provider: OfficialProvider
  kind: 'topup' | 'subscription'
  scene: 'desktop' | 'mobile'
  amount?: number
  plan_id?: number
}
export interface OfficialQuote {
  quote_id: string
  total_cents: number
  currency: 'CNY'
}
export interface OfficialOrder {
  trade_no: string
  provider: OfficialProvider
  kind: 'topup' | 'subscription'
  total_cents: number
  currency: 'CNY'
  status: 'pending' | 'success' | 'expired'
  expires_at: number
  action: 'redirect' | 'qrcode' | ''
  payment_url: string
}

export class OfficialPaymentCheckoutError extends Error {
  readonly order: OfficialOrder

  constructor(order: OfficialOrder, cause: Error) {
    super(cause.message, { cause })
    this.name = 'OfficialPaymentCheckoutError'
    this.order = order
  }
}
export function isOfficialProvider(value: string): value is OfficialProvider {
  return (
    value === 'alipay_official' ||
    value === 'alipay_ai_web' ||
    value === 'wechat_official'
  )
}
export function getOfficialPaymentName(
  provider: OfficialProvider,
  t: (key: string) => string
): string {
  if (provider === 'alipay_ai_web') return t('Alipay AI Web Payment')
  return provider === 'alipay_official'
    ? t('Official Alipay')
    : t('Official WeChat Pay')
}
export function officialPaymentScene(): 'desktop' | 'mobile' {
  return /Android|iPhone|iPad|iPod/i.test(navigator.userAgent)
    ? 'mobile'
    : 'desktop'
}
export function availableOfficialMethods(
  methods?: OfficialMethod[]
): OfficialMethod[] {
  const scene = officialPaymentScene()
  return (methods ?? []).filter((method) => method[scene])
}
export async function quoteOfficialPayment(
  request: OfficialPaymentRequest
): Promise<OfficialQuote> {
  const response = await api.post('/api/user/official-payments/quote', request)
  return requireServerSuccess(response.data).data
}
export async function checkoutOfficialPayment(
  request: OfficialPaymentRequest,
  quote: OfficialQuote,
  requestID: string
): Promise<OfficialOrder> {
  const response = await api.post('/api/user/official-payments/checkout', {
    ...request,
    quote_id: quote.quote_id,
    request_id: requestID,
  })
  if (response.data.success === false && response.data.data?.trade_no) {
    throw new OfficialPaymentCheckoutError(
      response.data.data,
      createServerError(response.data)
    )
  }
  return requireServerSuccess(response.data).data
}
export async function getOfficialOrder(
  tradeNo: string,
  sync = false
): Promise<OfficialOrder> {
  const path = `/api/user/official-payments/${encodeURIComponent(tradeNo)}`
  const response = sync ? await api.post(`${path}/sync`) : await api.get(path)
  return requireServerSuccess(response.data).data
}
