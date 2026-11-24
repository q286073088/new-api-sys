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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react'
import i18next from 'i18next'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { requestPaymentAmount } from '../../hooks/use-payment'
import { useTopupInfo } from '../../hooks/use-topup-info'
import { getDefaultPaymentType, getMinTopupAmount } from '../../lib/payment'
import type {
  OfficialOrder,
  OfficialPaymentRequest,
} from '../../official-payment-api'
import { useOfficialPaymentStore } from '../../official-payment-store'
import { OfficialPaymentDialog } from '../dialogs/official-payment-dialog'

const request: OfficialPaymentRequest = {
  provider: 'wechat_official',
  kind: 'topup',
  scene: 'desktop',
  amount: 10,
}
const order: OfficialOrder = {
  trade_no: 'OP012345678901234567890123456789',
  provider: 'wechat_official',
  kind: 'topup',
  total_cents: 1234,
  currency: 'CNY',
  status: 'pending',
  expires_at: 2000000000,
  action: 'qrcode',
  payment_url: 'weixin://wxpay/test',
}
const clients: QueryClient[] = []

function paymentDialog(
  props: Partial<Parameters<typeof OfficialPaymentDialog>[0]> = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  return render(
    <QueryClientProvider client={client}>
      <OfficialPaymentDialog
        request={request}
        onClose={() => {}}
        onSuccess={() => {}}
        {...props}
      />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  sessionStorage.clear()
  useOfficialPaymentStore.getState().save(null)
  useAuthStore.getState().auth.setUser({ id: 3, username: 'buyer', role: 1 })
})
afterEach(() => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  useAuthStore.getState().auth.reset()
})

it('shows a CNY quote without the configured USD symbol and keeps cancellation available', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
    },
  })
  const onClose = vi.fn()
  paymentDialog({ onClose })
  expect(await screen.findByText('CNY 12.34')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(onClose).toHaveBeenCalledOnce()
})

it('allows cancellation and retry when quoting fails', async () => {
  const post = vi.spyOn(api, 'post').mockRejectedValue(new Error('offline'))
  const onClose = vi.fn()
  paymentDialog({ onClose })
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Unable to calculate payment amount'
  )
  post.mockResolvedValue({
    data: {
      success: true,
      data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
    },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  await screen.findByRole('alertdialog')
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(onClose).toHaveBeenCalledOnce()
})

it('retains a timed-out order and retries checkout with the same request ID', async () => {
  const errorToast = vi.spyOn(toast, 'error')
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
      },
    })
    .mockResolvedValueOnce({
      data: {
        success: false,
        message: 'Payment gateway is temporarily unavailable',
        data: { ...order, payment_url: '', action: '' },
      },
    })
    .mockResolvedValue({ data: { success: true, data: order } })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { ...order, payment_url: '', action: '' } },
  })
  paymentDialog()
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Confirm Payment' })
    ).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
  const retry = await screen.findByRole('button', { name: 'Retry payment' })
  expect(errorToast).toHaveBeenCalledWith(
    'Payment gateway is temporarily unavailable'
  )
  expect(useOfficialPaymentStore.getState().attempt?.tradeNo).toBe(
    order.trade_no
  )
  fireEvent.click(retry)
  await waitFor(() => expect(post).toHaveBeenCalledTimes(3))
  expect(post.mock.calls[1][1]).toEqual(post.mock.calls[2][1])
})

it('preserves a failed redirect order without navigating to its payment URL', async () => {
  const previousURL = window.location.href
  const redirectOrder: OfficialOrder = {
    ...order,
    action: 'redirect',
    payment_url: new URL('#failed-payment', previousURL).href,
  }
  const errorToast = vi.spyOn(toast, 'error')
  vi.spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
      },
    })
    .mockResolvedValue({
      data: {
        success: false,
        message: 'Payment status is still being confirmed',
        data: redirectOrder,
      },
    })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: redirectOrder },
  })
  try {
    paymentDialog({ request: { ...request, scene: 'mobile' } })
    await screen.findByText('CNY 12.34')
    fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
    await screen.findByText(order.trade_no)
    expect(window.location.href).toBe(previousURL)
    expect(errorToast).toHaveBeenCalledWith(
      'Payment status is still being confirmed'
    )
    expect(screen.getByRole('button', { name: 'Retry payment' })).toBeEnabled()
    expect(useOfficialPaymentStore.getState().attempt?.tradeNo).toBe(
      order.trade_no
    )
  } finally {
    window.history.replaceState(null, '', previousURL)
  }
})

it('resumes a pending mobile redirect by retrying the original checkout before navigating', async () => {
  const previousURL = window.location.href
  const originalRequest: OfficialPaymentRequest = {
    ...request,
    scene: 'mobile',
  }
  const quote = {
    quote_id: 'original-quote',
    total_cents: 1234,
    currency: 'CNY' as const,
  }
  const requestID = 'original-mobile-request'
  useOfficialPaymentStore.getState().save({
    userID: 3,
    request: originalRequest,
    quote,
    requestID,
    tradeNo: order.trade_no,
  })
  const pendingOrder: OfficialOrder = {
    ...order,
    action: 'redirect',
    payment_url: new URL('#old-payment', previousURL).href,
  }
  const refreshedURL = new URL('#resumed-payment', previousURL).href
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: pendingOrder },
  })
  const post = vi.spyOn(api, 'post').mockImplementation(async (path) => ({
    data: {
      success: true,
      data: path.endsWith('/sync')
        ? pendingOrder
        : { ...pendingOrder, payment_url: refreshedURL },
    },
  }))
  try {
    paymentDialog({ request: null, resume: true, returnOrder: order.trade_no })
    fireEvent.click(
      await screen.findByRole('button', { name: 'Retry payment' })
    )
    await waitFor(() => expect(window.location.href).toBe(refreshedURL))
    expect(post).toHaveBeenCalledWith('/api/user/official-payments/checkout', {
      ...originalRequest,
      quote_id: quote.quote_id,
      request_id: requestID,
    })
    expect(useOfficialPaymentStore.getState().attempt?.tradeNo).toBe(
      order.trade_no
    )
  } finally {
    window.history.replaceState(null, '', previousURL)
  }
})

it('refreshes a returned mobile order and reports success once', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: order },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { ...order, status: 'success' } },
  })
  const onSuccess = vi.fn()
  paymentDialog({ request: null, returnOrder: order.trade_no, onSuccess })
  await screen.findByText('Payment successful')
  expect(post).toHaveBeenCalledWith(
    `/api/user/official-payments/${order.trade_no}/sync`
  )
  expect(onSuccess).toHaveBeenCalledOnce()
})

it('refreshes a returned Alipay AI web order and reports success once', async () => {
  const aiWebOrder: OfficialOrder = {
    ...order,
    provider: 'alipay_ai_web',
    action: 'redirect',
    payment_url: 'https://alipay.example/pay',
  }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: aiWebOrder },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { ...aiWebOrder, status: 'success' } },
  })
  const onSuccess = vi.fn()
  paymentDialog({ request: null, returnOrder: aiWebOrder.trade_no, onSuccess })
  expect(
    await screen.findByRole('dialog', { name: 'Alipay AI Web Payment' })
  ).toBeInTheDocument()
  await screen.findByText('Payment successful')
  expect(post).toHaveBeenCalledWith(
    `/api/user/official-payments/${aiWebOrder.trade_no}/sync`
  )
  expect(onSuccess).toHaveBeenCalledOnce()
})

it('polls a pending QR order and stops after closing', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: order },
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: order } })
  const onClose = vi.fn()
  vi.useFakeTimers()
  paymentDialog({ request: null, returnOrder: order.trade_no, onClose })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1)
  })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1)
  })
  expect(
    screen.getByRole('img', { name: 'Scan with WeChat to pay' })
  ).toBeInTheDocument()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(3000)
  })
  expect(get.mock.calls.length).toBeGreaterThan(1)
  fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0])
  const count = get.mock.calls.length
  await act(async () => {
    await vi.advanceTimersByTimeAsync(6000)
  })
  expect(get).toHaveBeenCalledTimes(count)
  expect(onClose).toHaveBeenCalledOnce()
})

it('restores the original checkout after a lost response and a reload', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
      },
    })
    .mockRejectedValueOnce(new Error('connection lost'))
    .mockResolvedValue({ data: { success: true, data: order } })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: order },
  })
  const view = paymentDialog()
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Confirm Payment' })
    ).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
  await waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  view.unmount()
  paymentDialog({ request: null, resume: true })
  expect(await screen.findByText('CNY 12.34')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
  await screen.findByRole('img', { name: 'Scan with WeChat to pay' })
  expect(post.mock.calls[1][1]).toEqual(post.mock.calls[2][1])
})

it.each<OfficialPaymentRequest>([
  {
    provider: 'alipay_official',
    kind: 'subscription',
    scene: 'mobile',
    plan_id: 42,
  },
  { provider: 'wechat_official', kind: 'topup', scene: 'desktop', amount: 10 },
])(
  'starts $provider checkout without randomUUID and retains its request ID after a reload',
  async (paymentRequest) => {
    // HTTP origins can expose getRandomValues without the secure-context-only randomUUID.
    vi.stubGlobal('crypto', {
      getRandomValues: globalThis.crypto.getRandomValues.bind(
        globalThis.crypto
      ),
    })
    const paidOrder = {
      ...order,
      provider: paymentRequest.provider,
      kind: paymentRequest.kind,
      status: 'success',
    }
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValueOnce({
        data: {
          success: true,
          data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
        },
      })
      .mockRejectedValueOnce(new Error('connection lost'))
      .mockResolvedValue({ data: { success: true, data: paidOrder } })
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: paidOrder },
    })
    const view = paymentDialog({ request: paymentRequest })
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Confirm Payment' })
      ).toBeEnabled()
    )
    fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
    await waitFor(() => expect(post).toHaveBeenCalledTimes(2))
    const checkoutBody = post.mock.calls[1][1] as { request_id: string }
    expect(checkoutBody.request_id).toMatch(/^[a-zA-Z0-9-]{16,64}$/)
    expect(useOfficialPaymentStore.getState().attempt?.requestID).toBe(
      checkoutBody.request_id
    )
    view.unmount()
    const onSuccess = vi.fn()
    paymentDialog({ request: null, resume: true, onSuccess })
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Confirm Payment' })
      ).toBeEnabled()
    )
    fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
    await waitFor(() => expect(onSuccess).toHaveBeenCalledOnce())
    expect(post.mock.calls[2]).toEqual([
      '/api/user/official-payments/checkout',
      post.mock.calls[1][1],
    ])
  }
)

it('requires another confirmation after the server rejects a changed quote', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { quote_id: 'old', total_cents: 1234, currency: 'CNY' },
      },
    })
    .mockResolvedValueOnce({
      data: {
        success: false,
        code: 'PAYMENT_QUOTE_CHANGED',
        message: 'quote changed',
      },
    })
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { quote_id: 'new', total_cents: 1500, currency: 'CNY' },
      },
    })
    .mockResolvedValue({ data: { success: true, data: order } })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: order },
  })
  paymentDialog()
  await screen.findByText('CNY 12.34')
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
  await screen.findByText('CNY 15')
  expect(post).toHaveBeenCalledTimes(3)
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
  await screen.findByRole('img', { name: 'Scan with WeChat to pay' })
  expect(post.mock.calls[3][1]).toMatchObject({ quote_id: 'new' })
})

it('shows external-browser guidance inside WeChat without starting checkout', async () => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(
    'iPhone MicroMessenger'
  )
  const post = vi.spyOn(api, 'post')
  paymentDialog()
  expect(
    screen.getByText('Open this page in an external browser to pay')
  ).toBeInTheDocument()
  expect(post).not.toHaveBeenCalled()
})

it('keeps official methods available and quotes directly when Epay is disabled', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        enable_online_topup: false,
        min_topup: 5,
        pay_methods: [{ type: 'alipay', name: 'Alipay' }],
        official_payments: [
          { type: 'alipay_official', desktop: true, mobile: false },
          { type: 'alipay_ai_web', desktop: true, mobile: true },
          { type: 'wechat_official', desktop: true, mobile: true },
        ],
      },
    },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { quote_id: 'quote', total_cents: 1234, currency: 'CNY' },
    },
  })
  const { result } = renderHook(() => useTopupInfo())
  await waitFor(() => expect(result.current.loading).toBe(false))
  expect(
    result.current.topupInfo?.pay_methods.map((method) => method.type)
  ).toEqual(['alipay_official', 'alipay_ai_web', 'wechat_official'])
  expect(getMinTopupAmount(result.current.topupInfo)).toBe(5)
  const type = getDefaultPaymentType(result.current.topupInfo)
  expect(await requestPaymentAmount(10, type)).toBe(12.34)
  expect(post).toHaveBeenCalledWith('/api/user/official-payments/quote', {
    provider: 'alipay_official',
    kind: 'topup',
    scene: 'desktop',
    amount: 10,
  })
})

it('does not reopen a dismissed order when an in-flight sync completes', async () => {
  let finish!: (value: unknown) => void
  vi.spyOn(api, 'post').mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: order },
  })
  const onSuccess = vi.fn()
  paymentDialog({ request: null, returnOrder: order.trade_no, onSuccess })
  await screen.findByRole('img', { name: 'Scan with WeChat to pay' })
  fireEvent.click(screen.getAllByRole('button', { name: 'Close' })[0])
  await act(async () => {
    finish({ data: { success: true, data: { ...order, status: 'success' } } })
  })
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(onSuccess).not.toHaveBeenCalled()
})

it('updates official payment labels and CNY formatting in all seven languages', async () => {
  const resources = await Promise.all([
    import('@/i18n/locales/en.json'),
    import('@/i18n/locales/zh.json'),
    import('@/i18n/locales/zh-TW.json'),
    import('@/i18n/locales/fr.json'),
    import('@/i18n/locales/ja.json'),
    import('@/i18n/locales/ru.json'),
    import('@/i18n/locales/vi.json'),
  ])
  const languages = ['en', 'zhCN', 'zhTW', 'fr', 'ja', 'ru', 'vi']
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: order },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: order },
  })
  paymentDialog({ request: null, returnOrder: order.trade_no })
  await screen.findByText('CNY 12.34')
  try {
    for (const [index, language] of languages.entries()) {
      const translation = resources[index].default.translation
      i18next.addResourceBundle(
        language,
        'translation',
        translation,
        true,
        true
      )
      await act(async () => {
        await i18next.changeLanguage(language)
      })
      expect(
        screen.getByRole('dialog', { name: translation['Official WeChat Pay'] })
      ).toBeInTheDocument()
      expect(screen.getByText(/^CNY /)).toHaveTextContent(
        ['fr', 'ru', 'vi'].includes(language) ? 'CNY 12,34' : 'CNY 12.34'
      )
    }
  } finally {
    await act(async () => {
      await i18next.changeLanguage('en')
    })
    for (const language of languages) {
      i18next.removeResourceBundle(language, 'translation')
    }
  }
})
