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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, expect, test, vi } from 'vitest'

import type { InvoiceApplication } from '@/features/invoices/api'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import { captureDownloads, readDownload } from '@/test-utils/downloads'

import { InvoiceReview } from '../index'

const invoice: InvoiceApplication = {
  id: 1,
  user_id: 42,
  type: 'special',
  amount_cents: 125051,
  tax_rate: 6,
  extra_tax_cents: 6253,
  title: '上海示例科技有限公司',
  tax_number: '001234567890123456',
  address: '上海市示例路 1 号',
  phone: '02112345678',
  bank_name: '示例银行上海分行',
  bank_account: '001234567890123456789',
  email: 'finance@example.com',
  status: 'pending',
  file_name: '',
  admin_note: '',
  created_at: 1780272060,
  reviewed_at: 0,
}

function renderInvoices(items: InvoiceApplication[]) {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'finance',
    role: 10,
    permissions: {
      admin_permissions: {
        invoice: { read: true, review: true, export: true },
      },
    },
  })
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/user/invoice/1/orders') {
      return {
        data: {
          success: true,
          data: {
            legacy: false,
            orders: [
              {
                topup_id: 1,
                trade_no: 'REVIEW-ORDER-001',
                amount_cents: 125051,
                payment_method: 'alipay',
                payment_provider: 'epay',
                created_at: 100,
                completed_at: 110,
              },
            ],
          },
        },
      }
    }
    const status = config?.params?.status as string | undefined
    const filtered = status
      ? items.filter((item) => item.status === status)
      : items
    return {
      data: {
        success: true,
        data: {
          total: filtered.length,
          items:
            url === '/api/user/invoice/admin/export'
              ? filtered
              : filtered.slice(
                  (config?.params.p - 1) * config?.params.page_size,
                  config?.params.p * config?.params.page_size
                ),
        },
      },
    }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <InvoiceReview />
    </QueryClientProvider>
  )
}

afterEach(async () => {
  vi.unstubAllGlobals()
  useAuthStore.getState().auth.reset()
  await i18next.changeLanguage('en')
  i18next.removeResourceBundle('zh', 'translation')
})

test('copies all company and delivery details without changing invoice review state', async () => {
  const user = userEvent.setup()
  const clipboard = vi.spyOn(navigator.clipboard, 'writeText')
  const post = vi.spyOn(api, 'post')
  renderInvoices([invoice])
  const copy = await screen.findByRole('button', {
    name: 'Copy company information',
  })
  copy.focus()
  await user.keyboard('{Enter}')
  expect(clipboard).toHaveBeenCalledWith(
    'Invoice title: 上海示例科技有限公司\n' +
      'Tax number: 001234567890123456\n' +
      'Address: 上海市示例路 1 号\n' +
      'Phone: 02112345678\n' +
      'Bank name: 示例银行上海分行\n' +
      'Bank account: 001234567890123456789\n' +
      'Recipient email: finance@example.com'
  )
  expect(await screen.findByRole('button', { name: 'Copied' })).toBeVisible()
  expect(post).not.toHaveBeenCalled()
  expect(screen.getByRole('button', { name: 'Approve' })).toBeDisabled()
})

test('omits empty optional company fields when copying a general invoice', async () => {
  const user = userEvent.setup()
  const clipboard = vi.spyOn(navigator.clipboard, 'writeText')
  renderInvoices([
    {
      ...invoice,
      type: 'general',
      title: '个人抬头',
      tax_number: '',
      address: '',
      phone: '',
      bank_name: '',
      bank_account: '',
    },
  ])
  await user.click(
    await screen.findByRole('button', { name: 'Copy company information' })
  )
  expect(clipboard).toHaveBeenCalledWith(
    'Invoice title: 个人抬头\nRecipient email: finance@example.com'
  )
})

test('uses translated labels in the copied company information', async () => {
  const user = userEvent.setup()
  const clipboard = vi.spyOn(navigator.clipboard, 'writeText')
  i18next.addResourceBundle('zh', 'translation', {
    'Copy company information': '复制公司信息',
    'Invoice title': '发票抬头',
    'Tax number': '税号',
    Address: '地址',
    Phone: '电话',
    'Bank name': '开户行',
    'Bank account': '银行账号',
    'Recipient email': '接收邮箱',
  })
  await i18next.changeLanguage('zh')
  renderInvoices([invoice])
  await user.click(await screen.findByRole('button', { name: '复制公司信息' }))
  expect(clipboard).toHaveBeenCalledWith(
    '发票抬头: 上海示例科技有限公司\n' +
      '税号: 001234567890123456\n' +
      '地址: 上海市示例路 1 号\n' +
      '电话: 02112345678\n' +
      '开户行: 示例银行上海分行\n' +
      '银行账号: 001234567890123456789\n' +
      '接收邮箱: finance@example.com'
  )
})

test.each([
  { tab: 'Pending', status: 'pending', count: 1 },
  { tab: 'Approved', status: 'approved', count: 1 },
  { tab: 'Rejected', status: 'rejected', count: 1 },
  { tab: 'All', status: undefined, count: 3 },
])(
  'exports the $tab invoice filter with company details and exact CNY amounts',
  async (scenario) => {
    const downloads = captureDownloads()
    const user = userEvent.setup()
    const post = vi.spyOn(api, 'post')
    renderInvoices([
      invoice,
      {
        ...invoice,
        id: 2,
        status: 'approved',
        file_name: 'invoice.pdf',
        reviewed_at: 1780272100,
      },
      {
        ...invoice,
        id: 3,
        status: 'rejected',
        admin_note: 'Please update the title',
        reviewed_at: 1780272200,
      },
    ])
    await screen.findByRole('button', { name: 'Copy company information' })
    await user.click(screen.getByRole('tab', { name: scenario.tab }))
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
    )
    await user.click(screen.getByRole('button', { name: 'Export CSV' }))
    await waitFor(() => expect(downloads).toHaveLength(1))
    expect(api.get).toHaveBeenCalledWith('/api/user/invoice/admin/export', {
      params: { status: scenario.status },
      signal: expect.any(AbortSignal),
    })
    expect(downloads[0].filename).toMatch(/^invoice-review-\d+\.csv$/)
    const csv = await readDownload(downloads[0])
    expect(csv.trimEnd().split('\r\n')).toHaveLength(scenario.count + 1)
    expect(csv).toContain('"Amount (CNY)","Additional tax (CNY)"')
    expect(csv).toContain('"1250.51","62.53"')
    expect(csv).toContain('"上海示例科技有限公司","\t001234567890123456"')
    expect(csv).toContain('"\t001234567890123456789","finance@example.com"')
    if (scenario.status === 'approved') expect(csv).toContain('"invoice.pdf"')
    if (scenario.status === 'rejected') {
      expect(csv).toContain('"Please update the title"')
    }
    expect(post).not.toHaveBeenCalled()
  }
)

test('exports the complete invoice snapshot beyond the list page limit in one request', async () => {
  const downloads = captureDownloads()
  const user = userEvent.setup()
  renderInvoices(
    Array.from({ length: 101 }, (_, index) => ({ ...invoice, id: index + 1 }))
  )
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Export CSV' })).toBeEnabled()
  )
  await user.click(screen.getByRole('button', { name: 'Export CSV' }))
  await waitFor(() => expect(downloads).toHaveLength(1))
  const lines = (await readDownload(downloads[0])).trimEnd().split('\r\n')
  expect(lines).toHaveLength(102)
  expect(lines[101]).toContain('"101","42"')
  expect(
    vi
      .mocked(api.get)
      .mock.calls.filter(([url]) => url === '/api/user/invoice/admin/export')
  ).toHaveLength(1)
})

test('opens associated paid orders when the reviewer activates the invoice amount', async () => {
  const user = userEvent.setup()
  const post = vi.spyOn(api, 'post')
  renderInvoices([invoice])
  const amount = await screen.findByRole('button', {
    name: 'View orders for invoice #1',
  })
  expect(
    vi
      .mocked(api.get)
      .mock.calls.filter(([url]) => url === '/api/user/invoice/1/orders')
  ).toHaveLength(0)
  amount.focus()
  await user.keyboard('{Enter}')
  expect(await screen.findByText('REVIEW-ORDER-001')).toBeVisible()
  expect(
    screen.getByRole('dialog', { name: 'Associated orders' })
  ).toBeVisible()
  expect(post).not.toHaveBeenCalled()
})
