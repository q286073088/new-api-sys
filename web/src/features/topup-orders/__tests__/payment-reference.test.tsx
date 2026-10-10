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
import { render, screen, within } from '@testing-library/react'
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
  trade_no: 'merchant-order-1',
  platform_trade_no: '2026092322001474791408312146',
  payment_method: 'alipay_official',
  payment_provider: 'alipay_official',
  create_time: 1780272060,
  complete_time: 1780272100,
  status: 'success',
  is_gift: false,
}

function renderOrder(item: TopupOrder) {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/topup/details') {
      return { data: { success: true, data: { total: 1, items: [item] } } }
    }
    if (url === `/api/user/topup/details/${item.id}`) {
      return { data: { success: true, data: item } }
    }
    return {
      data: {
        success: true,
        data: {
          total_paid_money: 10,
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
