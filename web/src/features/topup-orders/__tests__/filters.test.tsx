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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import type { TopupOrder } from '../api'
import { TopupOrders } from '../index'

type Params = {
  p?: number
  page_size?: number
  user_id?: number
  keyword?: string
  from?: number
  to?: number
}

const order: TopupOrder = {
  id: 1,
  user_id: 42,
  username: 'receipt-owner',
  display_name: '',
  amount: 10,
  credited_quota: 10000,
  money: 999,
  paid_amount: 12.34,
  paid_currency: 'CNY',
  trade_no: 'PAID_RECEIPT',
  platform_trade_no: '',
  payment_method: 'alipay',
  payment_provider: 'epay',
  create_time: 1780272060,
  complete_time: 1780272100,
  status: 'success',
  is_gift: false,
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 9, 12, 10, 34, 45))
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: { page: 1, page_size: 20, total: 0, items: [] },
    },
  })
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

function renderOrders() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <TopupOrders />
    </QueryClientProvider>
  )
}

function requestedParams() {
  return vi
    .mocked(api.get)
    .mock.calls.map(([, config]) => (config?.params ?? {}) as Params)
}

it('initially queries the last seven calendar days in local time', async () => {
  renderOrders()
  expect(await screen.findByLabelText('Start time')).toHaveValue(
    '2026-10-06T00:00'
  )
  expect(screen.getByLabelText('End time')).toHaveValue('2026-10-12T10:34')
  await waitFor(() =>
    expect(requestedParams()[0]).toMatchObject({
      from: new Date(2026, 9, 6).getTime() / 1000,
      to: new Date(2026, 9, 12, 10, 35).getTime() / 1000,
    })
  )
})

it('allows clearing the time range to query all historical orders', async () => {
  renderOrders()
  fireEvent.change(await screen.findByLabelText('Start time'), {
    target: { value: '' },
  })
  fireEvent.change(screen.getByLabelText('End time'), {
    target: { value: '' },
  })
  await waitFor(() =>
    expect(requestedParams().at(-1)).toMatchObject({
      from: undefined,
      to: undefined,
    })
  )
})

it('restores the recent seven days when resetting custom filters', async () => {
  renderOrders()
  fireEvent.change(await screen.findByLabelText('Start time'), {
    target: { value: '2026-09-01T00:00' },
  })
  fireEvent.change(screen.getByLabelText('End time'), {
    target: { value: '2026-09-30T23:59' },
  })
  fireEvent.change(screen.getByLabelText('User ID'), {
    target: { value: '42' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Reset' }))
  expect(screen.getByLabelText('User ID')).toHaveValue('')
  expect(screen.getByLabelText('Start time')).toHaveValue('2026-10-06T00:00')
  expect(screen.getByLabelText('End time')).toHaveValue('2026-10-12T10:34')
  await waitFor(() =>
    expect(requestedParams().at(-1)).toMatchObject({
      from: new Date(2026, 9, 6).getTime() / 1000,
      to: new Date(2026, 9, 12, 10, 35).getTime() / 1000,
    })
  )
})

it('includes every second of the selected end minute in the time filter', async () => {
  renderOrders()
  fireEvent.change(await screen.findByLabelText('End time'), {
    target: { value: '2026-09-26T10:00' },
  })
  const minuteStart = Math.floor(new Date('2026-09-26T10:00').getTime() / 1000)
  await waitFor(() =>
    expect(requestedParams().at(-1)?.to).toBe(minuteStart + 60)
  )
})

it('searches once typing pauses instead of on every keystroke', async () => {
  const user = userEvent.setup()
  renderOrders()
  await user.type(
    await screen.findByPlaceholderText(
      'Search user, order no. or payment transaction ID'
    ),
    'abc'
  )
  await waitFor(() =>
    expect(requestedParams().some((params) => params.keyword === 'abc')).toBe(
      true
    )
  )
  const keywords = requestedParams().map((params) => params.keyword)
  expect(keywords).not.toContain('a')
  expect(keywords).not.toContain('ab')
})

it('sends an exact numeric user ID and starts at the first page when changing or clearing it', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        total: 41,
        items: [order],
        paid_totals: [],
        unverified_paid_orders: 0,
      },
    },
  })
  renderOrders()
  const next = screen.getByRole('button', { name: 'Go to next page' })
  await waitFor(() => expect(next).toBeEnabled())
  await user.click(next)
  await waitFor(() => expect(requestedParams().at(-1)?.p).toBe(2))
  fireEvent.change(screen.getByLabelText('User ID'), {
    target: { value: '123' },
  })
  await waitFor(() =>
    expect(requestedParams().at(-1)).toMatchObject({ user_id: 123, p: 1 })
  )
  fireEvent.change(screen.getByLabelText('User ID'), { target: { value: '' } })
  await waitFor(() =>
    expect(requestedParams().at(-1)).toMatchObject({ user_id: undefined, p: 1 })
  )
})

it.each(['0', '-12', '1.2', 'abc', '9007199254740992'])(
  'rejects invalid user ID %s without requesting a broader list',
  async (value) => {
    renderOrders()
    await screen.findByText('No recharge orders match the current filters.')
    const input = screen.getByLabelText('User ID')
    const requestCount = requestedParams().length
    fireEvent.change(input, { target: { value } })
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('alert')).toHaveTextContent('Invalid user ID')
    expect(requestedParams()).toHaveLength(requestCount)
    fireEvent.change(input, { target: { value: '12' } })
    await waitFor(() => expect(requestedParams().at(-1)?.user_id).toBe(12))
    expect(input).toHaveAttribute('aria-invalid', 'false')
  }
)

it('keeps the server total for all matching pages separate from row amounts and currencies', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockImplementation(async (_url, config) => {
    const params = config?.params as Params
    return {
      data: {
        success: true,
        data: {
          total: 21,
          items:
            params.p === 2
              ? [
                  {
                    ...order,
                    id: 2,
                    trade_no: 'UNVERIFIED_RECEIPT',
                    paid_amount: null,
                    paid_currency: '',
                  },
                ]
              : [order],
          paid_totals: [
            { currency: 'CNY', amount: 1234.56 },
            { currency: 'USD', amount: 20 },
          ],
          unverified_paid_orders: 2,
        },
      },
    }
  })
  renderOrders()
  expect(await screen.findByText('CNY 12.34')).toBeVisible()
  expect(screen.getByText('CNY 1,234.56')).toBeVisible()
  expect(screen.getByText('USD 20')).toBeVisible()
  expect(
    screen.getByText('2 orders without verified paid amounts are excluded.')
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  expect(await screen.findByText('UNVERIFIED_RECEIPT')).toBeVisible()
  expect(screen.queryByText('CNY 12.34')).not.toBeInTheDocument()
  expect(screen.getByText('CNY 1,234.56')).toBeVisible()
  expect(screen.getByText('USD 20')).toBeVisible()
})
