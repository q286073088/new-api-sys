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
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { WithdrawalApply } from '../components/withdrawal-apply'
import { useWithdrawalRequests } from '../lib/withdrawal-request'
import { overview } from './fixtures'

let client: QueryClient
beforeEach(() => {
  vi.stubGlobal('crypto', webcrypto)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  useAuthStore.getState().auth.setUser({ id: 42, username: 'agent', role: 1 })
  useWithdrawalRequests.setState({ attempts: {} })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        scope: 'agent.finance',
        methods: [{ method: 'password', available: true }],
        oauth_providers: [],
        password_encryption_enabled: false,
      },
    },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        scope: 'agent.finance',
        method: 'password',
        proof_token: 'new-proof',
        expires_at: 4000000000,
      },
    },
  })
})
afterEach(() => {
  client.clear()
  useWithdrawalRequests.setState({ attempts: {} })
  useAuthStore.getState().auth.reset()
  vi.unstubAllGlobals()
})
function application(onClose = vi.fn()) {
  return (
    <QueryClientProvider client={client}>
      <WithdrawalApply overview={overview} onClose={onClose} />
    </QueryClientProvider>
  )
}

it('shows a negative available balance after a refund and blocks a new withdrawal', () => {
  render(
    <QueryClientProvider client={client}>
      <WithdrawalApply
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
  expect(screen.getByText(/Available: -CN¥15.00;/)).toBeVisible()
  expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled()
  expect(screen.getByRole('alert')).toHaveTextContent(
    'New withdrawals are currently unavailable.'
  )
})
it('keeps an ambiguous withdrawal UUID and amount across closing, verification cancellation and retry, then renews after success', async () => {
  const request = vi
    .spyOn(api, 'request')
    .mockRejectedValueOnce(new Error('Network unavailable'))
    .mockResolvedValue({ data: { success: true } })
  const user = userEvent.setup()
  const onClose = vi.fn()
  let view = render(application(onClose))
  await user.type(screen.getByLabelText('Withdrawal amount (CNY)'), '100.01')
  await user.click(screen.getByRole('button', { name: 'Continue' }))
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
  expect(
    await screen.findByRole('button', { name: 'Retry same withdrawal' })
  ).toBeEnabled()
  const first = JSON.parse(String(request.mock.calls[0][0]?.data))
  expect(first.amount_cents).toBe(10001)
  expect(first.request_key).toMatch(
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
  )
  view.unmount()
  view = render(application(onClose))
  expect(screen.getByLabelText('Withdrawal amount (CNY)')).toBeDisabled()
  expect(screen.getByLabelText('Withdrawal amount (CNY)')).toHaveValue('100.01')
  await user.click(
    screen.getByRole('button', { name: 'Retry same withdrawal' })
  )
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', {
      name: 'Continue',
    })
  )
  await screen.findByLabelText('Password', { selector: 'input' })
  await user.click(
    within(
      screen.getByRole('dialog', { name: 'Security verification' })
    ).getByRole('button', { name: 'Cancel' })
  )
  expect(
    await screen.findByRole('button', { name: 'Retry same withdrawal' })
  ).toBeEnabled()
  await user.click(
    screen.getByRole('button', { name: 'Retry same withdrawal' })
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
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
  expect(JSON.parse(String(request.mock.calls[1][0]?.data))).toEqual(first)
  view.unmount()
  view = render(application())
  await user.type(screen.getByLabelText('Withdrawal amount (CNY)'), '100.01')
  await user.click(screen.getByRole('button', { name: 'Continue' }))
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
  await waitFor(() => expect(request).toHaveBeenCalledTimes(3))
  expect(
    JSON.parse(String(request.mock.calls[2][0]?.data)).request_key
  ).not.toBe(first.request_key)
})
it('separates pending withdrawal requests by session and clears only a confirmed session', () => {
  const requests = useWithdrawalRequests.getState()
  const first = requests.confirm('session-a', 10000)
  expect(requests.confirm('session-a', 20000)).toEqual(first)
  const other = requests.confirm('session-b', 20000)
  expect(other.request_key).not.toBe(first.request_key)
  act(() => requests.clear('session-a'))
  expect(requests.confirm('session-a', 10000).request_key).not.toBe(
    first.request_key
  )
  expect(requests.confirm('session-b', 20000)).toEqual(other)
})
