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
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { OfficialPaymentSettings } from '../official-payment-settings'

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
        <OfficialPaymentSettings provider='wechat_official' />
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
