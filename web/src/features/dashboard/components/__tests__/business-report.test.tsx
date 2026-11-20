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
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { BusinessReport } from '../business-report'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: false } },
})
const originalAuthUser = useAuthStore.getState().auth.user

afterEach(() => {
  queryClient.clear()
  useAuthStore.getState().auth.setUser(originalAuthUser)
  vi.restoreAllMocks()
})

const notificationSettingsUrl = '/api/option/business-report-notification'

function mockReport(
  extra: Record<string, unknown> = {},
  notificationSettings = {
    wecom_enabled: false,
    wecom_webhook_configured: false,
    dingtalk_enabled: false,
    dingtalk_webhook_configured: false,
    dingtalk_secret_configured: false,
  }
) {
  const report = {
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
  }

  vi.spyOn(api, 'get').mockImplementation(
    (url) =>
      Promise.resolve(
        url === notificationSettingsUrl
          ? { data: { success: true, data: notificationSettings } }
          : { data: { data: report } }
      ) as never
  )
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

test('does not request notification settings for a non-Root viewer', async () => {
  useAuthStore.getState().auth.setUser({
    id: 2,
    username: 'admin',
    role: ROLE.ADMIN,
  })
  mockReport()
  renderReport()

  expect(await screen.findByText('Revenue periods')).toBeInTheDocument()
  expect(
    screen.queryByRole('button', {
      name: 'Weekly business report notifications',
    })
  ).not.toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalledWith(notificationSettingsUrl)
})

test('Root sees credential status without credential values and omits blank values when saving', async () => {
  const configuredSettings = {
    wecom_enabled: false,
    wecom_webhook_configured: true,
    dingtalk_enabled: false,
    dingtalk_webhook_configured: true,
    dingtalk_secret_configured: true,
    wecom_webhook:
      'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=saved-key',
    dingtalk_webhook:
      'https://oapi.dingtalk.com/robot/send?access_token=saved-token',
    dingtalk_secret: 'SECsaved-secret',
  }
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'root',
    role: ROLE.SUPER_ADMIN,
  })
  mockReport({}, configuredSettings)
  vi.spyOn(api, 'put').mockResolvedValue({
    data: { success: true, data: configuredSettings },
  } as never)
  renderReport()

  await screen.findByText('Revenue periods')
  expect(
    screen.queryByRole('button', { name: 'Save settings' })
  ).not.toBeInTheDocument()
  fireEvent.click(
    screen.getByRole('button', {
      name: 'Weekly business report notifications',
    })
  )
  const dialog = await screen.findByRole('dialog')
  expect(
    await screen.findByText(
      'Revenue includes successful, non-gift top-ups, including payments from disabled or deleted accounts.'
    )
  ).toBeInTheDocument()
  expect(
    await screen.findByText(
      'Registration and paid-user counts exclude disabled and soft-deleted accounts; paid users are counted once per report period.'
    )
  ).toBeInTheDocument()
  const saveButton = await screen.findByRole('button', {
    name: 'Save settings',
  })
  const wecomWebhook = within(dialog).getByLabelText('WeCom webhook URL')
  const dingtalkWebhook = within(dialog).getByLabelText('DingTalk webhook URL')
  const dingtalkSecret = within(dialog).getByLabelText(
    'DingTalk signature secret (optional)'
  )
  expect(wecomWebhook).toHaveValue('')
  expect(dingtalkWebhook).toHaveValue('')
  expect(dingtalkSecret).toHaveValue('')
  expect(within(dialog).getAllByText('Configured')).toHaveLength(3)
  expect(
    screen.queryByDisplayValue(
      'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=saved-key'
    )
  ).not.toBeInTheDocument()
  expect(screen.queryByDisplayValue('SECsaved-secret')).not.toBeInTheDocument()

  fireEvent.click(saveButton)
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(notificationSettingsUrl, {
      wecom_enabled: false,
      dingtalk_enabled: false,
    })
  )
})

test('keeps entered credentials and the save error available for retry', async () => {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'root',
    role: ROLE.SUPER_ADMIN,
  })
  mockReport()
  vi.spyOn(api, 'put').mockRejectedValueOnce(new Error('Request failed'))
  renderReport()

  await screen.findByText('Revenue periods')
  fireEvent.click(
    screen.getByRole('button', {
      name: 'Weekly business report notifications',
    })
  )
  const saveButton = await screen.findByRole('button', {
    name: 'Save settings',
  })
  const wecomWebhook = screen.getByLabelText('WeCom webhook URL')
  fireEvent.change(wecomWebhook, {
    target: {
      value: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=new-key',
    },
  })
  fireEvent.click(saveButton)

  expect(
    await screen.findByText(
      'Could not save settings. Your entries are kept so you can retry.'
    )
  ).toBeInTheDocument()
  expect(wecomWebhook).toHaveValue(
    'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=new-key'
  )
  expect(saveButton).toBeEnabled()
})
