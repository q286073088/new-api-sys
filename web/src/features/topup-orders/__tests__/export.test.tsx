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
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'
import { captureDownloads, readDownload } from '@/test-utils/downloads'

import type { TopupOrder } from '../api'
import { TopupOrders } from '../index'

const order: TopupOrder = {
  id: 1,
  user_id: 42,
  username: 'finance-client',
  display_name: '公司财务',
  amount: 12,
  credited_quota: 1250500,
  money: 12.01,
  paid_amount: 12.01,
  paid_currency: 'CNY',
  trade_no: '0001234567890123456789',
  platform_trade_no: '2026092322001474791408312146',
  payment_method: 'alipay_official',
  payment_provider: 'alipay_official',
  create_time: 1780272060,
  complete_time: 1780272100,
  status: 'success',
  is_gift: false,
}

function renderOrders() {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'finance',
    role: 10,
    permissions: {
      admin_permissions: { order: { read: true, export: true } },
    },
  })
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <TopupOrders />
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  useAuthStore.getState().auth.reset()
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG },
  })
  localStorage.clear()
})

test('exports one complete order snapshot using the active search, status and inclusive end minute', async () => {
  const downloads = captureDownloads()
  const user = userEvent.setup()
  // Exports must include more than a list page without reading a shifting second page.
  const orders = Array.from({ length: 101 }, (_, index) => ({
    ...order,
    id: index + 1,
    trade_no: `${order.trade_no}${index}`,
    platform_trade_no: index === 0 ? order.platform_trade_no : '',
  }))
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    const params = config?.params as { p: number; page_size: number }
    return {
      data: {
        success: true,
        data: {
          total: orders.length,
          items:
            url === '/api/user/topup/details/export'
              ? orders
              : orders.slice(
                  (params.p - 1) * params.page_size,
                  params.p * params.page_size
                ),
        },
      },
    }
  })
  renderOrders()
  fireEvent.change(
    screen.getByPlaceholderText(
      'Search user, order no. or payment transaction ID'
    ),
    {
      target: { value: 'finance-client' },
    }
  )
  fireEvent.change(screen.getByLabelText('User ID'), {
    target: { value: '42' },
  })
  fireEvent.change(screen.getByLabelText('Status'), {
    target: { value: 'success' },
  })
  fireEvent.change(screen.getByLabelText('Start time'), {
    target: { value: '2026-06-01T00:00' },
  })
  fireEvent.change(screen.getByLabelText('End time'), {
    target: { value: '2026-06-30T23:59' },
  })
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
  )
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
  )
  await user.click(screen.getByRole('button', { name: 'Export CSV' }))
  await waitFor(() => expect(downloads).toHaveLength(1))

  const requests = vi
    .mocked(api.get)
    .mock.calls.filter(([url]) => url === '/api/user/topup/details/export')
    .map(([, config]) => config?.params)
  expect(requests).toEqual([
    {
      user_id: 42,
      keyword: 'finance-client',
      status: 'success',
      from: new Date('2026-06-01T00:00').getTime() / 1000,
      to: new Date('2026-06-30T23:59').getTime() / 1000 + 60,
    },
  ])
  expect(downloads[0].filename).toMatch(/^topup-orders-\d+\.csv$/)
  const csv = await readDownload(downloads[0])
  const lines = csv.trimEnd().split('\r\n')
  expect(lines).toHaveLength(102)
  expect(lines[0]).toContain('"Payment transaction ID"')
  expect(lines[1]).toContain('"\t00012345678901234567890"')
  expect(lines[1]).toContain('"\t2026092322001474791408312146"')
  expect(lines[101]).toContain('"101","42","finance-client"')
  expect(lines[101]).toContain('"\t0001234567890123456789100","",')
  expect(csv).toContain('"CNY 12.01"')
  expect(csv).toContain('"alipay_official","alipay_official","Success","No"')
})

test('disables repeated exports while loading and reports failure without downloading a partial file', async () => {
  const downloads = captureDownloads()
  const user = userEvent.setup()
  const errorToast = vi.spyOn(toast, 'error')
  let rejectExport: (error: Error) => void = () => undefined
  const pending = new Promise<never>((_resolve, reject) => {
    rejectExport = reject
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/topup/details/export') return pending
    return { data: { success: true, data: { total: 1, items: [order] } } }
  })
  renderOrders()
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
  )
  await user.click(screen.getByRole('button', { name: 'Export CSV' }))
  const busy = screen.getByRole('button', { name: 'Exporting...' })
  expect(busy).toBeDisabled()
  expect(busy).toHaveAttribute('aria-busy', 'true')
  await user.click(busy)
  await act(async () => rejectExport(new Error('Export access denied')))
  await waitFor(() =>
    expect(errorToast).toHaveBeenCalledWith('Export access denied')
  )
  expect(downloads).toEqual([])
  expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
  expect(
    vi
      .mocked(api.get)
      .mock.calls.filter(([url]) => url === '/api/user/topup/details/export')
  ).toHaveLength(1)
})

test('keeps export disabled when no orders match the current filters', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { total: 0, items: [] } },
  })
  renderOrders()
  await screen.findByText('No recharge orders match the current filters.')
  expect(screen.getByRole('button', { name: 'Export CSV' })).toBeDisabled()
})

test('cancels an in-flight export when leaving the orders page', async () => {
  const downloads = captureDownloads()
  const user = userEvent.setup()
  type Response = {
    data: { success: boolean; data: { total: number; items: TopupOrder[] } }
  }
  let resolveExport: (response: Response) => void = () => undefined
  const pending = new Promise<Response>((resolve) => {
    resolveExport = resolve
  })
  let exportSignal: AbortSignal | undefined
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/user/topup/details/export') {
      exportSignal = config?.signal as AbortSignal
      return pending
    }
    return { data: { success: true, data: { total: 1, items: [order] } } }
  })
  const view = renderOrders()
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
  )
  await user.click(screen.getByRole('button', { name: 'Export CSV' }))
  view.unmount()
  expect(exportSignal?.aborted).toBe(true)
  await act(async () =>
    resolveExport({
      data: { success: true, data: { total: 1, items: [order] } },
    })
  )
  expect(downloads).toEqual([])
})
