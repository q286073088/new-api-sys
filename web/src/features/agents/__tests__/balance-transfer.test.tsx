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
import { webcrypto } from 'node:crypto'

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { BalanceTransfer } from '../components/balance-transfer'
import { useBalanceTransferRequests } from '../lib/balance-transfer-request'
import { overview } from './fixtures'

let client: QueryClient
const quote = {
  amount_cents: 7300,
  quota: 5500000,
  conversion_rate_bps: 11000,
  base_price: '7.3',
  quota_per_unit: '500000',
}
beforeEach(() => {
  vi.stubGlobal('crypto', webcrypto)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  useAuthStore
    .getState()
    .auth.setUser({ id: 42, username: 'agent', role: 1, quota: 0 })
  useBalanceTransferRequests.setState({ attempts: {} })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/agent/balance-transfer-quote') {
      return { data: { success: true, data: quote } }
    }
    if (url === '/api/user/self') {
      return { data: { success: true, data: { quota: 5000000 } } }
    }
    return {
      data: {
        success: true,
        data: {
          scope: 'agent.finance',
          methods: [{ method: 'password', available: true }],
          oauth_providers: [],
          password_encryption_enabled: false,
        },
      },
    }
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        scope: 'agent.finance',
        method: 'password',
        proof_token: 'transfer-proof',
        expires_at: 4000000000,
      },
    },
  })
})
afterEach(() => {
  client.clear()
  useBalanceTransferRequests.setState({ attempts: {} })
  useAuthStore.getState().auth.reset()
  vi.unstubAllGlobals()
})

it.each([
  ['network failure', new Error('Network unavailable')],
  [
    'expired authentication',
    {
      isAxiosError: true,
      response: {
        status: 401,
        data: { success: false, message: 'Authentication required' },
      },
    },
  ],
])(
  'confirms the quotation and preserves a transfer after %s',
  async (_failure, error) => {
    const request = vi
      .spyOn(api, 'request')
      .mockRejectedValueOnce(error)
      .mockResolvedValue({ data: { success: true } })
    const user = userEvent.setup()
    const close = vi.fn()
    const application = () => (
      <QueryClientProvider client={client}>
        <BalanceTransfer overview={overview} onClose={close} />
      </QueryClientProvider>
    )
    const view = render(application())
    await user.type(screen.getByLabelText('Transfer amount (CNY)'), '73')
    await user.click(screen.getByRole('button', { name: 'Continue' }))
    const confirmation = await screen.findByRole('alertdialog')
    expect(confirmation).toHaveTextContent('CN¥73.00')
    expect(confirmation).toHaveTextContent('110%')
    expect(api.request).not.toHaveBeenCalled()
    await user.click(
      within(confirmation).getByRole('button', { name: 'Continue' })
    )
    await user.type(
      await screen.findByLabelText('Password', { selector: 'input' }),
      'test-password'
    )
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    expect(
      await screen.findByRole('button', { name: 'Retry same transfer' })
    ).toBeEnabled()
    const payload = JSON.parse(String(request.mock.calls[0][0]?.data))
    expect(payload).toMatchObject(quote)
    expect(payload.request_key).toMatch(/^[0-9a-f-]{36}$/)
    view.unmount()
    render(application())
    expect(screen.getByLabelText('Transfer amount (CNY)')).toHaveValue('73.00')
    expect(screen.getByLabelText('Transfer amount (CNY)')).toBeDisabled()
    await user.click(
      screen.getByRole('button', { name: 'Retry same transfer' })
    )
    await user.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Continue',
      })
    )
    await user.type(
      await screen.findByLabelText('Password', { selector: 'input' }),
      'test-password'
    )
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    await waitFor(() => expect(close).toHaveBeenCalledOnce())
    expect(JSON.parse(String(request.mock.calls[1][0]?.data))).toEqual(payload)
    expect(useAuthStore.getState().auth.user?.quota).toBe(5000000)
  }
)

it('shows a refund as a negative available balance and blocks conversion', () => {
  render(
    <QueryClientProvider client={client}>
      <BalanceTransfer
        overview={{
          ...overview,
          account: {
            ...overview.account,
            available_cents: 0,
            debt_cents: 1500,
          },
        }}
        onClose={vi.fn()}
      />
    </QueryClientProvider>
  )
  expect(screen.getByText('Available: -CN¥15.00')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled()
})
