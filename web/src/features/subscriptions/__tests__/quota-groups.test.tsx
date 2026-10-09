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
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import viLocale from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'

import { SubscriptionQuotaGroups } from '../components/subscription-quota-groups'
import { SubscriptionsMutateDrawer } from '../components/subscriptions-mutate-drawer'
import { SubscriptionsProvider } from '../components/subscriptions-provider'
import { formatQuotaLabel } from '../lib/format'
import {
  PLAN_FORM_DEFAULTS,
  formValuesToPlanPayload,
  planToFormValues,
} from '../lib/plan-form'
import type { PlanRecord, SubscriptionPlan } from '../types'

const record: PlanRecord = {
  plan: {
    id: 1,
    title: 'Weekly plan',
    price_amount: 138,
    currency: 'USD',
    duration_unit: 'day',
    duration_value: 28,
    quota_reset_period: 'custom',
    quota_reset_custom_seconds: 604800,
    enabled: true,
    sort_order: 0,
    allow_balance_pay: true,
    allow_wallet_overflow: true,
    max_purchase_per_user: 0,
    total_amount: 46000000,
    allowed_groups: ['vip'],
    upgrade_group: 'default',
  },
}

afterEach(async () => {
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

describe('Plan quota groups', () => {
  it('loads a legacy plan as unrestricted and sends an explicit empty list when cleared', () => {
    const legacy = { ...record.plan, allowed_groups: undefined }
    expect(planToFormValues(legacy).allowed_groups).toEqual([])
    expect(
      formValuesToPlanPayload({
        ...PLAN_FORM_DEFAULTS,
        title: 'Plan',
        allowed_groups: [],
      }).plan.allowed_groups
    ).toEqual([])
  })

  it('edits concrete groups and saves them independently from the upgrade group', async () => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      if (String(url).includes('/group')) {
        return {
          data: { success: true, data: ['default', 'vip', 'backup', 'auto'] },
        }
      }
      return { data: { success: true, data: [] } }
    })
    const save = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const onOpenChange = vi.fn()
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={client}>
        <SubscriptionsProvider>
          <SubscriptionsMutateDrawer
            open
            onOpenChange={onOpenChange}
            currentRow={record}
          />
        </SubscriptionsProvider>
      </QueryClientProvider>
    )
    const input = screen.getByRole('combobox', { name: 'Plan quota groups' })
    await user.click(input)
    const option = await screen.findByRole('option', { name: 'backup' })
    expect(
      screen.queryByRole('option', { name: /^auto$/i })
    ).not.toBeInTheDocument()
    await user.click(option)
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith(
        '/api/subscription/admin/plans/1',
        expect.objectContaining({
          plan: expect.objectContaining({
            allowed_groups: ['vip', 'backup'],
            upgrade_group: 'default',
            duration_value: 28,
            quota_reset_custom_seconds: 604800,
          }),
        })
      )
    )
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    client.clear()
  })

  it('shows the scope without the access explanation in all seven languages and responds to language changes', async () => {
    const locales = { en, zh, 'zh-TW': zhTW, fr, ja, ru, vi: viLocale }
    for (const [language, resource] of Object.entries(locales)) {
      i18next.addResourceBundle(
        language,
        'translation',
        resource.translation,
        true,
        true
      )
    }
    const view = render(<SubscriptionQuotaGroups groups={['vip', 'backup']} />)
    for (const [language, resource] of Object.entries(locales)) {
      await act(() => i18next.changeLanguage(language))
      expect(
        screen.getByText(`${resource.translation['Plan quota groups']}:`)
      ).toBeVisible()
      expect(
        screen.queryByText(
          resource.translation['Quota scope does not grant group access.']
        )
      ).not.toBeInTheDocument()
      expect(formatQuotaLabel(record.plan, i18next.t)).toBe(
        resource.translation['Weekly quota']
      )
      expect(screen.getByText('vip')).toBeVisible()
      expect(screen.getByText('backup')).toBeVisible()
    }
    view.rerender(<SubscriptionQuotaGroups groups={[]} />)
    expect(
      screen.getByText(viLocale.translation['All accessible groups'])
    ).toBeVisible()
    view.rerender(<SubscriptionQuotaGroups groups={['vip']} compact />)
    expect(
      within(view.container).queryByText(
        `${viLocale.translation['Plan quota groups']}:`
      )
    ).not.toBeInTheDocument()
  })

  it.each<{
    plan: Partial<SubscriptionPlan>
    label: string
  }>([
    { plan: {}, label: 'Total Quota' },
    { plan: { quota_reset_period: 'never' }, label: 'Total Quota' },
    { plan: { quota_reset_period: 'daily' }, label: 'Daily quota' },
    { plan: { quota_reset_period: 'weekly' }, label: 'Weekly quota' },
    { plan: { quota_reset_period: 'monthly' }, label: 'Monthly quota' },
    {
      plan: {
        quota_reset_period: 'custom',
        quota_reset_custom_seconds: 604800,
      },
      label: 'Weekly quota',
    },
    {
      plan: { quota_reset_period: 'custom', quota_reset_custom_seconds: 86400 },
      label: 'Daily quota',
    },
    {
      plan: {
        quota_reset_period: 'custom',
        quota_reset_custom_seconds: 2592000,
      },
      label: 'Quota per 30 days',
    },
    {
      plan: { quota_reset_period: 'custom', quota_reset_custom_seconds: 5400 },
      label: 'Quota per 90 minutes',
    },
    {
      plan: { quota_reset_period: 'custom', quota_reset_custom_seconds: 90 },
      label: 'Quota per 90 seconds',
    },
    { plan: { quota_reset_period: 'custom' }, label: 'Quota per cycle' },
  ])(
    'labels quota as $label for reset configuration $plan',
    ({ plan, label }) => {
      expect(formatQuotaLabel(plan, i18next.t)).toBe(label)
    }
  )
})
