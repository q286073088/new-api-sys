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

test('shows current-week paid and registered user counts in revenue periods', async () => {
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
      },
    },
  })

  render(
    <QueryClientProvider client={queryClient}>
      <BusinessReport />
    </QueryClientProvider>
  )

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
