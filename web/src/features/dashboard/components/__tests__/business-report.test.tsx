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
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { BusinessReport } from '../business-report'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: false } },
})

afterEach(() => {
  queryClient.clear()
  vi.restoreAllMocks()
})

function mockReport(extra: Record<string, unknown> = {}) {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      data: {
        updated_at: 0,
        overview: {
          registered_users: 100,
          paid_users: 20,
          paid_conversion: 20,
          revenue: 1000,
        },
        periods: {
          today: 10,
          week: 20,
          month: 30,
          total: 40,
          week_paid_users: 1234,
          week_registered_users: 5678,
        },
        trend: [],
        payment_quality: { arppu: 50, arpu: 10, paid_users: 20 },
        referral: {
          registrations: 4,
          direct_rebate: 2,
          team_rebate: 1,
          total_rebate: 3,
        },
        gifts: { amount: 0, quota_orders: 3 },
        ...extra,
      },
    },
  })
}

function renderReport() {
  render(
    <QueryClientProvider client={queryClient}>
      <BusinessReport />
    </QueryClientProvider>
  )
}

test('shows current-week paid and registered user counts in revenue periods', async () => {
  mockReport()
  renderReport()

  const revenuePeriods = await screen.findByText('Revenue periods')
  const card = revenuePeriods.closest('[data-slot="card"]')
  expect(card).not.toBeNull()
  const reportCard = card as HTMLElement
  expect(
    within(reportCard).getByText('Paid users this week')
  ).toBeInTheDocument()
  expect(
    within(reportCard).getByText('New registered users this week')
  ).toBeInTheDocument()
  expect(within(reportCard).getByText('1,234')).toBeInTheDocument()
  expect(within(reportCard).getByText('5,678')).toBeInTheDocument()
  expect(screen.getByText('Gift orders: 3')).toBeInTheDocument()
})

test('renders one weekly trend chart per metric when the report includes weekly buckets', async () => {
  mockReport({
    weekly_trend: [
      {
        week_start: '2026-09-14',
        registered_users: 12,
        revenue: 300,
        orders: 9,
        paid_users: 6,
        arppu: 50,
      },
      {
        week_start: '2026-09-21',
        registered_users: 4,
        revenue: 80,
        orders: 3,
        paid_users: 2,
        arppu: 40,
      },
    ],
  })
  renderReport()

  const title = await screen.findByText('Weekly trend')
  const card = title.closest('[data-slot="card"]') as HTMLElement
  expect(card).not.toBeNull()
  for (const metric of [
    'Weekly registrations',
    'Weekly paid amount',
    'Weekly paid orders',
    'Average paid amount per payer',
  ]) {
    expect(within(card).getByRole('region', { name: metric })).toBeVisible()
  }
})

test('omits the weekly trend when the report has no weekly buckets', async () => {
  mockReport()
  renderReport()

  expect(await screen.findByText('Revenue periods')).toBeInTheDocument()
  expect(screen.queryByText('Weekly trend')).not.toBeInTheDocument()
})
