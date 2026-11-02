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
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { TopupOrder } from '../api'
import { TopupOrders } from '../index'

const order: TopupOrder = {
  id: 1,
  user_id: 42,
  username: 'finance-client',
  display_name: '',
  amount: 10,
  credited_quota: 10000,
  money: 10,
  paid_amount: 10,
  paid_currency: 'CNY',
  trade_no: 'merchant-order-1',
  platform_trade_no: '2026092322001474791408312146',
  payment_method: 'alipay_official',
  payment_provider: 'alipay_official',
  create_time: 1780272060,
  complete_time: 1780272100,
  status: 'success',
  is_gift: false,
}

function renderOrder(
  item: TopupOrder,
  history?: (page: number) => { total: number; items: TopupOrder[] }
) {
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/user/topup/details') {
      const params = config?.params as {
        p: number
        page_size: number
        user_id?: number
      }
      const page =
        params.user_id === item.user_id && history
          ? history(params.p)
          : { total: 1, items: [item] }
      return {
        data: {
          success: true,
          data: {
            ...page,
            page: params.p,
            page_size: params.page_size,
            paid_totals: [{ currency: 'CNY', amount: 110 }],
            unverified_paid_orders: 0,
          },
        },
      }
    }
    if (url === `/api/user/topup/details/${item.id}`) {
      return { data: { success: true, data: item } }
    }
    return {
      data: {
        success: true,
        data: {
          total_paid_money: 110,
          paid_totals: [{ currency: 'CNY', amount: 110 }],
          unverified_paid_orders: 0,
          total_credited_quota: 10000,
          gift_quota: 0,
          success_count: 1,
          gift_count: 0,
        },
      },
    }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <TopupOrders />
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

test('shows and copies the full Alipay transaction ID in the list and order detail', async () => {
  const user = userEvent.setup()
  renderOrder(order)
  expect(await screen.findByText(order.platform_trade_no)).toBeVisible()
  expect(screen.getByText(order.trade_no)).toBeVisible()
  await user.click(
    screen.getByRole('button', { name: 'Copy payment transaction ID' })
  )
  expect(await navigator.clipboard.readText()).toBe(
    '2026092322001474791408312146'
  )

  await user.click(screen.getByRole('button', { name: 'Details' }))
  const detail = within(await screen.findByRole('dialog'))
  expect(await detail.findByText(order.platform_trade_no)).toBeVisible()
  expect(detail.getByText(order.trade_no)).toBeVisible()
  await user.click(
    detail.getByRole('button', { name: 'Copy payment transaction ID' })
  )
  expect(await navigator.clipboard.readText()).toBe(
    '2026092322001474791408312146'
  )
})

test('leaves a missing payment transaction ID empty instead of copying the merchant order number', async () => {
  const user = userEvent.setup()
  renderOrder({
    ...order,
    payment_method: 'alipay',
    payment_provider: 'epay',
    platform_trade_no: '',
  })
  await screen.findByText(order.trade_no)
  expect(
    screen.queryByRole('button', { name: 'Copy payment transaction ID' })
  ).not.toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Details' }))
  const detail = within(await screen.findByRole('dialog'))
  await detail.findByText(order.trade_no)
  expect(detail.getByText('Payment transaction ID')).toBeVisible()
  expect(
    detail.queryByRole('button', { name: 'Copy payment transaction ID' })
  ).not.toBeInTheDocument()
})

test('opens and paginates all successful recharge orders for the selected user without list filters', async () => {
  const user = userEvent.setup()
  renderOrder(order, (page) => ({
    total: 11,
    items: [
      {
        ...order,
        id: page + 1,
        trade_no: page === 1 ? 'HISTORICAL_RECEIPT' : 'OLDER_RECEIPT',
        create_time: 946684800,
        complete_time: 946684860,
      },
    ],
  }))
  fireEvent.change(screen.getByLabelText('Start time'), {
    target: { value: '2026-10-01T00:00' },
  })
  fireEvent.change(
    screen.getByPlaceholderText(
      'Search user, order no. or payment transaction ID'
    ),
    {
      target: { value: 'recent-only' },
    }
  )
  await waitFor(() =>
    expect(
      vi
        .mocked(api.get)
        .mock.calls.some(
          ([, config]) => config?.params.keyword === 'recent-only'
        )
    ).toBe(true)
  )
  await user.click(screen.getByRole('button', { name: 'Details' }))
  const dialog = within(await screen.findByRole('dialog'))
  const trigger = await dialog.findByRole('button', {
    name: 'Recharge details',
  })
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await user.click(trigger)
  expect(trigger).toHaveAttribute('aria-expanded', 'true')
  const history = within(
    dialog.getByRole('region', { name: 'Recharge details' })
  )
  expect(await history.findByText('HISTORICAL_RECEIPT')).toBeVisible()
  const params = vi
    .mocked(api.get)
    .mock.calls.filter(
      ([url, config]) =>
        url === '/api/user/topup/details' && config?.params.user_id === 42
    )
    .map(([, config]) => config?.params)
  expect(params).toEqual([
    { p: 1, page_size: 10, user_id: 42, status: 'success' },
  ])
  expect(
    history.getByRole('button', { name: 'Go to previous page' })
  ).toBeDisabled()
  expect(history.getByText('CNY 110')).toBeVisible()
  await user.click(history.getByRole('button', { name: 'Go to next page' }))
  expect(await history.findByText('OLDER_RECEIPT')).toBeVisible()
  expect(history.queryByText('HISTORICAL_RECEIPT')).not.toBeInTheDocument()
  expect(
    history.getByRole('button', { name: 'Go to next page' })
  ).toBeDisabled()
  expect(vi.mocked(api.get).mock.calls.at(-1)?.[1]?.params).toEqual({
    p: 2,
    page_size: 10,
    user_id: 42,
    status: 'success',
  })
  await user.click(trigger)
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  expect(
    dialog.queryByRole('region', { name: 'Recharge details' })
  ).not.toBeInTheDocument()
})

test('allows retrying the user recharge history after its request fails', async () => {
  const user = userEvent.setup()
  const history = vi
    .fn()
    .mockImplementationOnce(() => {
      throw new Error('History unavailable')
    })
    .mockReturnValue({
      total: 1,
      items: [{ ...order, id: 2, trade_no: 'RECOVERED_RECEIPT' }],
    })
  renderOrder(order, history)
  await user.click(await screen.findByRole('button', { name: 'Details' }))
  const dialog = within(await screen.findByRole('dialog'))
  await user.click(
    await dialog.findByRole('button', { name: 'Recharge details' })
  )
  const region = within(
    dialog.getByRole('region', { name: 'Recharge details' })
  )
  await user.click(await region.findByRole('button', { name: 'Retry' }))
  expect(await region.findByText('RECOVERED_RECEIPT')).toBeVisible()
})
