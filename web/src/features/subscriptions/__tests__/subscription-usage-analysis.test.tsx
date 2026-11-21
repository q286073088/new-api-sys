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
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api, type ApiRequestConfig } from '@/lib/api'
import { formatQuota } from '@/lib/format'

import { SubscriptionUsageAnalysis } from '../components/subscription-usage-analysis'
import type {
  AdminSubscriptionUsage,
  SubscriptionUserUsage,
  UserSubscriptionRecord,
} from '../types'

const activeUser: SubscriptionUserUsage = {
  user_id: 1,
  username: 'alice',
  subscription_count: 2,
  user_count: 1,
  amount_used: 900,
  total_amount_used: 2400,
  limited_amount_total: 1000,
  limited_amount_used: 900,
  limited_amount_remaining: 100,
  unlimited_subscription_count: 0,
}

function usageResponse(
  users: SubscriptionUserUsage[],
  totalUsers: number,
  page: number
): AdminSubscriptionUsage {
  return {
    summary: {
      subscription_count: 12,
      user_count: 4,
      amount_used: 900,
      total_amount_used: 9100,
      limited_amount_total: 1000,
      limited_amount_used: 800,
      limited_amount_remaining: 200,
      unlimited_subscription_count: 1,
    },
    plans: [
      {
        plan_id: 1,
        title: 'Limited',
        subscription_count: 8,
        user_count: 3,
        amount_used: 800,
        total_amount_used: 7300,
        limited_amount_total: 1000,
        limited_amount_used: 800,
        limited_amount_remaining: 200,
        unlimited_subscription_count: 0,
      },
    ],
    users,
    total_users: totalUsers,
    page,
    page_size: 10,
  }
}

function subscriptionRecord(
  id: number,
  planId: number,
  status: string,
  endTime: number,
  amountUsed: number,
  amountUsedTotal: number
): UserSubscriptionRecord {
  return {
    subscription: {
      id,
      user_id: 1,
      plan_id: planId,
      status,
      start_time: endTime - 86400,
      end_time: endTime,
      amount_total: 1000,
      amount_used: amountUsed,
      amount_used_total: amountUsedTotal,
      next_reset_time: endTime - 3600,
    },
  }
}

afterEach(async () => {
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

describe('Subscription usage analysis', () => {
  it('shows totals, applies user filters and pagination, and expands current, expired, invalidated, and exhausted subscriptions', async () => {
    const requests: ApiRequestConfig[] = []
    vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
      if (String(url).endsWith('/api/subscription/admin/usage')) {
        const requestConfig = config as ApiRequestConfig
        requests.push(requestConfig)
        const params = requestConfig.params as
          | { search?: string; plan_id?: number; page?: number }
          | undefined
        const page = params?.page || 1
        const search = params?.search || ''
        let users: SubscriptionUserUsage[]
        if (search === 'bob' || page > 1) {
          users = [{ ...activeUser, user_id: 2, username: 'bob' }]
        } else {
          users = [activeUser]
        }
        return {
          data: {
            success: true,
            data: usageResponse(users, search ? 1 : 12, page),
          },
        } as never
      }
      if (
        String(url).endsWith('/api/subscription/admin/users/1/subscriptions')
      ) {
        const now = Math.floor(Date.now() / 1000)
        return {
          data: {
            success: true,
            data: [
              subscriptionRecord(1, 1, 'active', now + 3600, 250, 1250),
              subscriptionRecord(2, 99, 'active', now + 3600, 1000, 4000),
              subscriptionRecord(3, 98, 'expired', now - 1, 600, 1600),
              subscriptionRecord(4, 97, 'cancelled', now + 3600, 500, 900),
            ],
          },
        } as never
      }
      throw new Error(`Unexpected GET ${String(url)}`)
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={client}>
        <SubscriptionUsageAnalysis />
      </QueryClientProvider>
    )

    await screen.findByText('alice')
    expect(screen.getByRole('heading', { name: 'Usage by plan' })).toBeVisible()
    const currentPeriodUsed = screen.getAllByText('Latest period used')[0]
    expect(currentPeriodUsed.parentElement).toHaveTextContent(formatQuota(900))
    const allTimeUsed = screen.getAllByText('All-time used')[0]
    expect(allTimeUsed.parentElement).toHaveTextContent(formatQuota(9100))
    expect(screen.getByText('Limited')).toBeVisible()
    expect(
      screen.getByText(
        'Historical cycles reset before this feature was enabled are not included.'
      )
    ).toBeVisible()

    await user.click(
      screen.getByRole('button', { name: 'Expand subscriptions for alice' })
    )
    const details = await screen.findByRole('region', {
      name: 'Subscription details',
    })
    const detailTable = within(details).getByRole('table')
    expect(within(detailTable).getByText('Next quota reset')).toBeVisible()
    expect(within(detailTable).getByText('Latest period used')).toBeVisible()
    expect(within(detailTable).getByText('All-time used')).toBeVisible()
    expect(within(detailTable).getByText(formatQuota(750))).toBeVisible()
    expect(within(detailTable).getByText(formatQuota(1250))).toBeVisible()
    expect(within(detailTable).getByText(formatQuota(4000))).toBeVisible()
    expect(within(detailTable).getByText('Active')).toBeVisible()
    expect(within(detailTable).getByText('Exhausted')).toBeVisible()
    expect(within(detailTable).getByText('Expired')).toBeVisible()
    expect(within(detailTable).getByText('Invalidated')).toBeVisible()
    expect(within(detailTable).getByText('#99')).toBeVisible()
    expect(within(detailTable).getByText('#98')).toBeVisible()
    expect(within(detailTable).getByText('#97')).toBeVisible()
    const exhaustedRow = within(detailTable)
      .getAllByRole('row')
      .find((row) => row.textContent?.includes('#99'))
    expect(exhaustedRow).toBeDefined()
    expect(
      within(exhaustedRow as HTMLElement).getByText(formatQuota(0))
    ).toBeVisible()

    await user.click(screen.getByRole('button', { name: 'Go to next page' }))
    await screen.findByText('bob')
    await waitFor(() =>
      expect(requests.some((request) => request.params?.page === 2)).toBe(true)
    )

    const searchInput = screen.getByRole('textbox', {
      name: 'Search by username or user ID...',
    })
    await user.type(searchInput, 'bob')
    await waitFor(() =>
      expect(requests.some((request) => request.params?.search === 'bob')).toBe(
        true
      )
    )
    await screen.findByRole('button', { name: 'Expand subscriptions for bob' })

    await user.click(screen.getByRole('combobox', { name: 'Filter by plan' }))
    await user.click(await screen.findByRole('option', { name: 'Limited' }))
    await waitFor(() =>
      expect(requests.some((request) => request.params?.plan_id === 1)).toBe(
        true
      )
    )

    client.clear()
  })
})
