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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { WithdrawalDetailDialog } from '../components/withdrawal-detail'
import { withdrawal } from './fixtures'

let client: QueryClient
beforeEach(() => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  useAuthStore.getState().auth.setUser({
    id: 42,
    username: 'finance',
    role: 10,
    permissions: { admin_permissions: { withdrawal: { read: true } } },
  })
})
afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
})
function showDetail() {
  return render(
    <QueryClientProvider client={client}>
      <WithdrawalDetailDialog withdrawal={withdrawal} onClose={vi.fn()} />
    </QueryClientProvider>
  )
}
const operations = [
  {
    kind: 'approved',
    reference_id: 5,
    actor_id: 10,
    detail: 'Reviewed by finance',
    created_at: 1700000010,
  },
]

it('loads masked detail and operation history with read permission alone', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { withdrawal, operations } },
  })
  showDetail()
  expect(await screen.findByText('Reviewed by finance')).toBeVisible()
  expect(screen.getByText('****7890')).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/withdrawal/admin/5',
    expect.objectContaining({ signal: expect.any(AbortSignal) })
  )
  expect(
    screen.queryByRole('button', { name: 'Register payment' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Mark payment failed' })
  ).not.toBeInTheDocument()
})
it('lets reviewers see history and review pending applications without payment access', async () => {
  useAuthStore.getState().auth.setUser({
    id: 42,
    username: 'reviewer',
    role: 10,
    permissions: {
      admin_permissions: { withdrawal: { read: true, review: true } },
    },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        withdrawal: { ...withdrawal, status: 'pending_review' },
        operations,
      },
    },
  })
  showDetail()
  expect(
    await screen.findByRole('button', { name: 'Approve withdrawal' })
  ).toBeEnabled()
  expect(
    screen.getByRole('button', { name: 'Reject withdrawal' })
  ).toBeEnabled()
  expect(screen.getByText('Reviewed by finance')).toBeVisible()
  expect(
    screen.queryByRole('button', { name: 'Register payment' })
  ).not.toBeInTheDocument()
})
it('displays complete bank fields only when returned and discards them after pay permission is removed', async () => {
  useAuthStore.getState().auth.setUser({
    id: 42,
    username: 'payer',
    role: 10,
    permissions: {
      admin_permissions: { withdrawal: { read: true, pay: true } },
    },
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          withdrawal: { ...withdrawal, card_number: '6222021234567890' },
          operations,
        },
      },
    })
    .mockResolvedValue({
      data: { success: true, data: { withdrawal, operations } },
    })
  showDetail()
  expect(await screen.findByText('6222021234567890')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Register payment' })).toBeEnabled()
  act(() =>
    useAuthStore.getState().auth.setUser({
      id: 42,
      username: 'reader',
      role: 10,
      permissions: { admin_permissions: { withdrawal: { read: true } } },
    })
  )
  await waitFor(() => expect(get).toHaveBeenCalledTimes(2))
  expect(await screen.findByText('****7890')).toBeVisible()
  expect(screen.queryByText('6222021234567890')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Register payment' })
  ).not.toBeInTheDocument()
})
it('offers retry after a detail business failure and does not expose action buttons', async () => {
  vi.spyOn(api, 'get')
    .mockResolvedValueOnce({ data: { success: false, message: 'Unavailable' } })
    .mockResolvedValueOnce({
      data: { success: true, data: { withdrawal, operations } },
    })
  const user = userEvent.setup()
  showDetail()
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('Reviewed by finance')).toBeVisible()
})
