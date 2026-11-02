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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import type { InvoiceApplication, InvoiceOrder } from '../api'
import { InvoiceApplicationForm } from '../application-form'
import { InvoiceOrdersDialog } from '../order-dialog'

const first: InvoiceOrder = {
  topup_id: 1,
  trade_no: 'INV-01',
  amount_cents: 1299,
  payment_method: 'alipay',
  payment_provider: 'epay',
  created_at: 100,
  completed_at: 110,
}
const last: InvoiceOrder = {
  ...first,
  topup_id: 11,
  trade_no: 'INV-11',
  amount_cents: 2701,
}
const firstPage = [
  first,
  ...Array.from({ length: 9 }, (_, index) => ({
    ...first,
    topup_id: index + 2,
    trade_no: `INV-${index + 2}`,
    amount_cents: 100,
  })),
]
const invoice: InvoiceApplication = {
  id: 1,
  user_id: 42,
  type: 'general',
  amount_cents: 4000,
  tax_rate: 1,
  extra_tax_cents: 0,
  title: 'Invoice title',
  tax_number: '',
  address: '',
  phone: '',
  bank_name: '',
  bank_account: '',
  email: 'invoice@example.com',
  status: 'pending',
  file_name: '',
  admin_note: '',
  created_at: 100,
  reviewed_at: 0,
}

function renderInvoice(content: ReactNode) {
  useAuthStore
    .getState()
    .auth.setUser({ id: 42, username: 'invoice-owner', role: 1 })
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false },
    },
  })
  return render(
    <QueryClientProvider client={client}>{content}</QueryClientProvider>
  )
}

afterEach(async () => {
  useAuthStore.getState().auth.reset()
  await i18next.changeLanguage('en')
})

test('selects across pages, derives the read-only amount and submits only order IDs', async () => {
  const user = userEvent.setup()
  const submitted = vi.fn()
  vi.spyOn(api, 'get').mockImplementation(async (_url, config) => ({
    data: {
      success: true,
      data: { items: config?.params.p === 2 ? [last] : firstPage, total: 11 },
    },
  }))
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: invoice } })
  renderInvoice(
    <InvoiceApplicationForm
      userId={42}
      availableAmountCents={10000}
      onSubmitted={submitted}
    />
  )
  const amount = screen.getByRole('textbox', { name: 'Amount (CNY)' })
  expect(amount).toHaveAttribute('readonly')
  expect(
    screen.getByRole('button', { name: 'Submit invoice application' })
  ).toBeDisabled()
  await user.click(
    await screen.findByRole('checkbox', { name: 'Select order INV-01' })
  )
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await user.click(
    await screen.findByRole('checkbox', { name: 'Select order INV-11' })
  )
  expect(amount).toHaveValue('¥40')
  expect(screen.getByText('Selected orders: 2')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Go to previous page' }))
  expect(
    await screen.findByRole('checkbox', { name: 'Select order INV-01' })
  ).toBeChecked()
  await user.type(
    screen.getByRole('textbox', { name: 'Invoice title' }),
    ' Example company '
  )
  await user.click(
    screen.getByRole('button', { name: 'Submit invoice application' })
  )
  await waitFor(() => expect(submitted).toHaveBeenCalledOnce())
  expect(post).toHaveBeenCalledWith('/api/user/invoice', {
    type: 'general',
    title: 'Example company',
    tax_number: '',
    address: '',
    phone: '',
    bank_name: '',
    bank_account: '',
    email: '',
    order_ids: [1, 11],
  })
  expect(amount).toHaveValue('¥0')
  expect(
    screen.getByRole('button', { name: 'Submit invoice application' })
  ).toBeDisabled()
})

test('can clear selection and explains when selected orders exceed the remaining invoice limit', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [first], total: 1 } },
  })
  const post = vi.spyOn(api, 'post')
  renderInvoice(
    <InvoiceApplicationForm
      userId={42}
      availableAmountCents={1000}
      onSubmitted={vi.fn()}
    />
  )
  await user.click(
    await screen.findByRole('checkbox', { name: 'Select order INV-01' })
  )
  expect(screen.getByRole('alert')).toHaveTextContent(
    'The selected orders exceed your available invoice amount.'
  )
  expect(
    screen.getByRole('button', { name: 'Submit invoice application' })
  ).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Clear selection' }))
  expect(
    screen.getByRole('checkbox', { name: 'Select order INV-01' })
  ).not.toBeChecked()
  expect(screen.getByRole('textbox', { name: 'Amount (CNY)' })).toHaveValue(
    '¥0'
  )
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  expect(post).not.toHaveBeenCalled()
})

test('requires company and bank details for a special invoice before submitting', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [first], total: 1 } },
  })
  const post = vi.spyOn(api, 'post')
  renderInvoice(
    <InvoiceApplicationForm
      userId={42}
      availableAmountCents={10000}
      onSubmitted={vi.fn()}
    />
  )
  await user.click(
    await screen.findByRole('checkbox', { name: 'Select order INV-01' })
  )
  await user.click(
    screen.getByRole('button', { name: 'Special invoice (6% tax)' })
  )
  await user.type(
    screen.getByRole('textbox', { name: 'Invoice title' }),
    'Company'
  )
  await user.click(
    screen.getByRole('button', { name: 'Submit invoice application' })
  )
  await waitFor(() =>
    expect(
      screen.getByRole('textbox', { name: 'Bank account' })
    ).toHaveAttribute('aria-invalid', 'true')
  )
  expect(screen.getByRole('textbox', { name: 'Tax number' })).toHaveAttribute(
    'aria-invalid',
    'true'
  )
  expect(post).not.toHaveBeenCalled()
})

test('shows a historical invoice without fabricating order associations', async () => {
  const user = userEvent.setup()
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { orders: [], legacy: true } },
  })
  renderInvoice(<InvoiceOrdersDialog invoice={invoice} />)
  expect(get).not.toHaveBeenCalled()
  await user.click(
    screen.getByRole('button', { name: 'View orders for invoice #1' })
  )
  const dialog = await screen.findByRole('dialog', {
    name: 'Associated orders',
  })
  expect(await within(dialog).findByText('Historical invoice')).toBeVisible()
  expect(
    within(dialog).getByText(
      'Historical invoices have no linked orders. Their amounts still count toward the invoice limit.'
    )
  ).toBeVisible()
})

test('retries a failed associated-order request and displays exact CNY cents in interface locales', async () => {
  const user = userEvent.setup()
  await i18next.changeLanguage('zhCN')
  const get = vi
    .spyOn(api, 'get')
    .mockRejectedValueOnce(new Error('Request failed'))
    .mockResolvedValue({
      data: { success: true, data: { orders: [first], legacy: false } },
    })
  renderInvoice(<InvoiceOrdersDialog invoice={invoice} />)
  await user.click(
    screen.getByRole('button', { name: 'View orders for invoice #1' })
  )
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Associated orders',
  })
  expect(await within(dialog).findByText('INV-01')).toBeVisible()
  expect(within(dialog).getByText('¥12.99')).toBeVisible()
  expect(get).toHaveBeenLastCalledWith('/api/user/invoice/1/orders', {
    signal: expect.any(AbortSignal),
  })
})
