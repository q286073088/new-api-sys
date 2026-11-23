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
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { useState } from 'react'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { OfficialPaymentSettings } from '../official-payment-settings'
import { PaymentSettingsSection } from '../payment-settings-section'
import { useOfficialPaymentSettings } from '../use-official-payment-settings'

const config = {
  version: 1,
  provider: 'wechat_official',
  enabled: false,
  desktop: true,
  mobile: true,
  sandbox: false,
  app_id: 'wxapp',
  merchant_id: 'merchant',
  private_key: '',
  private_key_configured: true,
  verification_mode: 'public_key',
  public_key: '',
  public_key_id: 'PUB_KEY_ID_1',
  app_certificate: '',
  root_certificate: '',
  platform_certificate: '',
  certificate_serial: 'serial',
  api_v3_key: '',
  api_v3_key_configured: true,
  website_url: 'https://example.com',
  website_name: 'Store',
}
const clients: QueryClient[] = []

function StandaloneSettings() {
  return (
    <OfficialPaymentSettings
      settings={useOfficialPaymentSettings('wechat_official')}
    />
  )
}

afterEach(() => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  vi.restoreAllMocks()
})

it('keeps saved secrets blank and saves this channel without submitting the parent form', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [config] },
  })
  const put = vi.spyOn(api, 'put').mockResolvedValue({
    data: { success: true, data: [{ ...config, version: 2 }] },
  })
  const submitParent = vi.fn()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <form onSubmit={submitParent}>
        <StandaloneSettings />
      </form>
    </QueryClientProvider>
  )
  expect(await screen.findByLabelText('Application private key')).toHaveValue(
    ''
  )
  expect(screen.getByLabelText('API v3 key')).toHaveValue('')
  fireEvent.change(screen.getByLabelText('H5 website name'), {
    target: { value: 'Updated Store' },
  })
  fireEvent.click(
    screen.getByRole('button', { name: 'Save this payment channel' })
  )
  await waitFor(() =>
    expect(put).toHaveBeenCalledWith(
      '/api/option/official-payments',
      expect.objectContaining({
        version: 1,
        provider: 'wechat_official',
        private_key: '',
        api_v3_key: '',
        website_name: 'Updated Store',
      })
    )
  )
  expect(submitParent).not.toHaveBeenCalled()
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Save this payment channel' })
    ).toBeEnabled()
  )
})

function PaymentSettingsHarness() {
  const [actions, setActions] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setActions} />
      <SettingsPageProvider actionsContainer={actions}>
        <PaymentSettingsSection
          defaultValues={{
            PayAddress: '',
            EpayId: '',
            EpayKey: '',
            EpayDomainConfigs: '[]',
            Price: 7.3,
            MinTopUp: 1,
            CustomCallbackAddress: '',
            PayMethods: '[]',
            AmountOptions: '[]',
            AmountDiscount: '{}',
            StripeApiSecret: '',
            StripeWebhookSecret: '',
            StripePriceId: '',
            StripeUnitPrice: 8,
            StripeMinTopUp: 1,
            StripePromotionCodesEnabled: false,
            CreemApiKey: '',
            CreemWebhookSecret: '',
            CreemTestMode: false,
            CreemProducts: '[]',
          }}
          waffoDefaultValues={{
            WaffoEnabled: false,
            WaffoApiKey: '',
            WaffoPrivateKey: '',
            WaffoPublicCert: '',
            WaffoSandboxPublicCert: '',
            WaffoSandboxApiKey: '',
            WaffoSandboxPrivateKey: '',
            WaffoSandbox: false,
            WaffoMerchantId: '',
            WaffoCurrency: 'USD',
            WaffoUnitPrice: 1,
            WaffoMinTopUp: 1,
            WaffoNotifyUrl: '',
            WaffoReturnUrl: '',
            WaffoPayMethods: '[]',
          }}
          waffoPancakeDefaultValues={{
            WaffoPancakeMerchantID: '',
            WaffoPancakePrivateKey: '',
            WaffoPancakeReturnURL: '',
          }}
          complianceDefaults={{
            confirmed: true,
            termsVersion: 'v1',
            confirmedAt: 1,
            confirmedBy: 1,
          }}
        />
      </SettingsPageProvider>
    </>
  )
}

function renderPaymentPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  const router = createRouter({
    routeTree: createRootRoute({ component: PaymentSettingsHarness }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  return render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

it.each([
  [
    'alipay_official',
    'Official Alipay',
    [
      'Enable official payment',
      'Desktop payment',
      'Mobile browser payment',
      'Sandbox mode',
    ],
  ],
  [
    'alipay_ai_web',
    'Alipay AI Web Payment',
    [
      'Enable official payment',
      'Desktop payment',
      'Mobile browser payment',
      'Sandbox mode',
    ],
  ],
  [
    'wechat_official',
    'Official WeChat Pay',
    ['Enable official payment', 'Desktop payment', 'Mobile browser payment'],
  ],
])(
  'saves %s switches through the page Save all settings action',
  async (provider, tab, switches) => {
    let savedConfigs = [
      'alipay_official',
      'alipay_ai_web',
      'wechat_official',
    ].map(
      (provider) => ({ ...config, provider, desktop: false, mobile: false })
    )
    vi.spyOn(api, 'get').mockImplementation(async () => ({
      data: { success: true, data: savedConfigs },
    }))
    const put = vi.spyOn(api, 'put').mockImplementation(async (_url, body) => {
      const values = body as typeof config
      savedConfigs = savedConfigs.map((saved) =>
        saved.provider === values.provider
          ? { ...saved, ...values, version: saved.version + 1 }
          : saved
      )
      return { data: { success: true, data: savedConfigs } }
    })
    const info = vi.spyOn(toast, 'info')
    const view = renderPaymentPage()
    fireEvent.click(await screen.findByRole('tab', { name: tab }))
    for (const name of switches) {
      fireEvent.click(await screen.findByRole('switch', { name }))
    }
    fireEvent.click(screen.getByRole('button', { name: 'Save all settings' }))
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(
        '/api/option/official-payments',
        expect.objectContaining({
          provider,
          enabled: true,
          desktop: true,
          mobile: true,
          sandbox:
            provider === 'alipay_official' || provider === 'alipay_ai_web',
        })
      )
    )
    expect(info).not.toHaveBeenCalledWith('No changes to save')
    view.unmount()
    renderPaymentPage()
    fireEvent.click(await screen.findByRole('tab', { name: tab }))
    for (const name of switches) {
      await waitFor(() =>
        expect(screen.getByRole('switch', { name })).toHaveAttribute(
          'aria-checked',
          'true'
        )
      )
    }
  }
)

it('preserves both channel drafts across tabs and retries only the failed channel', async () => {
  let savedConfigs = [
    'alipay_official',
    'alipay_ai_web',
    'wechat_official',
  ].map((provider) => ({
    ...config,
    provider,
  }))
  vi.spyOn(api, 'get').mockImplementation(async () => ({
    data: { success: true, data: savedConfigs },
  }))
  let failWechat = true
  const put = vi.spyOn(api, 'put').mockImplementation(async (_url, body) => {
    const values = body as typeof config
    if (values.provider === 'wechat_official' && failWechat) {
      return { data: { success: false, message: 'Merchant settings rejected' } }
    }
    savedConfigs = savedConfigs.map((saved) =>
      saved.provider === values.provider
        ? { ...saved, ...values, version: saved.version + 1 }
        : saved
    )
    return { data: { success: true, data: savedConfigs } }
  })
  const error = vi.spyOn(toast, 'error')
  const info = vi.spyOn(toast, 'info')
  renderPaymentPage()
  fireEvent.click(await screen.findByRole('tab', { name: 'Official Alipay' }))
  fireEvent.click(await screen.findByRole('switch', { name: 'Sandbox mode' }))
  fireEvent.click(screen.getByRole('tab', { name: 'Official WeChat Pay' }))
  fireEvent.change(await screen.findByLabelText('H5 website name'), {
    target: { value: 'Changed site' },
  })
  fireEvent.click(screen.getByRole('tab', { name: 'Official Alipay' }))
  expect(
    await screen.findByRole('switch', { name: 'Sandbox mode' })
  ).toHaveAttribute('aria-checked', 'true')
  fireEvent.click(screen.getByRole('button', { name: 'Save all settings' }))
  await waitFor(() =>
    expect(error).toHaveBeenCalledWith('Merchant settings rejected')
  )
  expect(put).toHaveBeenCalledTimes(2)
  fireEvent.click(screen.getByRole('tab', { name: 'Official WeChat Pay' }))
  expect(await screen.findByLabelText('H5 website name')).toHaveValue(
    'Changed site'
  )
  failWechat = false
  fireEvent.click(screen.getByRole('button', { name: 'Save all settings' }))
  await waitFor(() => expect(put).toHaveBeenCalledTimes(3))
  expect(put.mock.calls[2][1]).toEqual(
    expect.objectContaining({
      provider: 'wechat_official',
      website_name: 'Changed site',
    })
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Save all settings' })
    ).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save all settings' }))
  await waitFor(() => expect(info).toHaveBeenCalledWith('No changes to save'))
  expect(put).toHaveBeenCalledTimes(3)
})

it('lets the user retry after official settings fail to load', async () => {
  const get = vi.spyOn(api, 'get').mockRejectedValue(new Error('offline'))
  renderPaymentPage()
  fireEvent.click(await screen.findByRole('tab', { name: 'Official Alipay' }))
  await screen.findByText('Failed to load settings')
  get.mockResolvedValue({
    data: { success: true, data: [{ ...config, provider: 'alipay_official' }] },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByLabelText('Alipay seller ID')).toBeInTheDocument()
})

it('reveals the invalid channel when saving from another tab', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [{ ...config, provider: 'alipay_official' }] },
  })
  const put = vi.spyOn(api, 'put')
  renderPaymentPage()
  fireEvent.click(await screen.findByRole('tab', { name: 'Official Alipay' }))
  fireEvent.change(await screen.findByLabelText('App ID'), {
    target: { value: 'a'.repeat(65) },
  })
  fireEvent.click(screen.getByRole('tab', { name: 'General' }))
  fireEvent.click(screen.getByRole('button', { name: 'Save all settings' }))
  await waitFor(() =>
    expect(
      screen.getByRole('tab', { name: 'Official Alipay' })
    ).toHaveAttribute('aria-selected', 'true')
  )
  expect(screen.getByLabelText('App ID')).toHaveAttribute(
    'aria-invalid',
    'true'
  )
  expect(put).not.toHaveBeenCalled()
})

it('saves the HTTPS callback before enabling an official channel in the same submission', async () => {
  const configs = [{ ...config, provider: 'alipay_official' }]
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: configs },
  })
  const put = vi.spyOn(api, 'put').mockImplementation(async (url) => ({
    data: {
      success: true,
      data:
        url === '/api/option/official-payments'
          ? [{ ...configs[0], enabled: true, version: 2 }]
          : null,
    },
  }))
  renderPaymentPage()
  fireEvent.click(await screen.findByRole('tab', { name: 'Epay' }))
  fireEvent.change(await screen.findByLabelText('Callback address'), {
    target: { value: 'https://pay.example.com' },
  })
  fireEvent.click(screen.getByRole('tab', { name: 'Official Alipay' }))
  fireEvent.click(
    await screen.findByRole('switch', { name: 'Enable official payment' })
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save all settings' }))
  await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
  expect(put.mock.calls[0]).toEqual([
    '/api/option/',
    { key: 'CustomCallbackAddress', value: 'https://pay.example.com' },
  ])
  expect(put.mock.calls[1]).toEqual([
    '/api/option/official-payments',
    expect.objectContaining({ enabled: true, provider: 'alipay_official' }),
  ])
})
