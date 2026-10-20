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
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { ApiKeyDailyUsage } from '../../types'
import { ApiKeyUsageDialog } from '../api-key-usage-dialog'

const usage: ApiKeyDailyUsage[] = [
  {
    date: '2026-10-20',
    token_id: 11,
    token_name: 'Employee A',
    count: 1234,
    token_used: 25000,
    quota: 1000000,
  },
  {
    date: '2026-10-20',
    token_id: 12,
    token_name: 'Employee B',
    count: 1,
    token_used: 0,
    quota: 0,
  },
  {
    date: '2026-10-19',
    token_id: 13,
    token_name: '',
    count: 5,
    token_used: 500,
    quota: 500000,
  },
]
let client: QueryClient

beforeEach(async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-10-20T02:00:00Z'))
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'owner', role: 1 })
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
  await i18next.changeLanguage('en')
  vi.spyOn(api, 'get').mockImplementation(async (_url, config) => {
    const ids = (config?.params as { token_ids?: string })?.token_ids
      ?.split(',')
      .map(Number)
    return {
      data: {
        success: true,
        data: ids ? usage.filter((row) => ids.includes(row.token_id)) : usage,
        collection_enabled: true,
        update_interval_minutes: 5,
      },
    }
  })
})

afterEach(async () => {
  cleanup()
  client.clear()
  useAuthStore.getState().auth.reset()
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
  localStorage.clear()
  vi.useRealTimers()
  await i18next.changeLanguage('en')
})

function renderUsage(open = true) {
  return render(
    <QueryClientProvider client={client}>
      <ApiKeyUsageDialog open={open} onOpenChange={() => undefined} />
    </QueryClientProvider>
  )
}

it('loads seven Shanghai dates including today and shows the three metrics, zero-cost requests and deleted keys in daily details', async () => {
  const user = userEvent.setup()
  renderUsage()
  expect(screen.getByRole('tab', { name: 'Usage comparison' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await user.click(screen.getByRole('tab', { name: 'Daily details' }))
  await screen.findByText('Employee A #11')
  expect(api.get).toHaveBeenCalledWith('/api/data/token/daily-usage', {
    params: {
      start_timestamp: Date.parse('2026-10-14T00:00:00+08:00') / 1000,
      end_timestamp: Date.parse('2026-10-20T23:59:59+08:00') / 1000,
    },
    signal: expect.any(AbortSignal),
  })
  expect(screen.getByRole('button', { name: 'Start Date' })).toHaveTextContent(
    '2026-10-14'
  )
  expect(screen.getByRole('button', { name: 'End Date' })).toHaveTextContent(
    '2026-10-20'
  )
  const row = screen.getByRole('row', { name: /Employee A #11/ })
  expect(within(row).getByText('1,234')).toBeInTheDocument()
  expect(within(row).getByText('25,000')).toBeInTheDocument()
  expect(within(row).getByText('$2')).toBeInTheDocument()
  expect(screen.getByText('Employee B #12')).toBeInTheDocument()
  expect(screen.getByText('Deleted Key #13')).toBeInTheDocument()
  expect(screen.getByRole('table').parentElement).toHaveClass('overflow-x-auto')
  expect(screen.getByRole('table')).toHaveClass('min-w-[660px]')
})

it('keeps all active key options available when selecting multiple keys and clearing the filter', async () => {
  const user = userEvent.setup()
  renderUsage()
  await user.click(screen.getByRole('tab', { name: 'Daily details' }))
  await screen.findByText('Employee A #11')
  const selector = screen.getByRole('combobox', { name: 'API Keys' })
  await user.click(selector)
  await user.click(
    await screen.findByRole('option', { name: 'Employee A #11' })
  )
  await waitFor(() =>
    expect(api.get).toHaveBeenLastCalledWith(
      '/api/data/token/daily-usage',
      expect.objectContaining({
        params: expect.objectContaining({ token_ids: '11' }),
      })
    )
  )
  await user.click(selector)
  await user.click(
    await screen.findByRole('option', { name: 'Employee B #12' })
  )
  await waitFor(() =>
    expect(api.get).toHaveBeenLastCalledWith(
      '/api/data/token/daily-usage',
      expect.objectContaining({
        params: expect.objectContaining({ token_ids: '11,12' }),
      })
    )
  )
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(
      within(screen.getByRole('table')).queryByText('Deleted Key #13')
    ).not.toBeInTheDocument()
  )
  await user.click(screen.getByRole('button', { name: 'Clear filters' }))
  await waitFor(() =>
    expect(
      within(screen.getByRole('table')).getByText('Deleted Key #13')
    ).toBeInTheDocument()
  )
})

it('does not request data while closed and refreshes only on user action while open', async () => {
  const user = userEvent.setup()
  const view = renderUsage(false)
  expect(api.get).not.toHaveBeenCalled()
  view.rerender(
    <QueryClientProvider client={client}>
      <ApiKeyUsageDialog open onOpenChange={() => undefined} />
    </QueryClientProvider>
  )
  await screen.findByRole('figure', { name: 'Usage comparison' })
  expect(api.get).toHaveBeenCalledTimes(1)
  await act(async () => {
    window.dispatchEvent(new Event('focus'))
    window.dispatchEvent(new Event('online'))
  })
  expect(api.get).toHaveBeenCalledTimes(1)
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  await waitFor(() => expect(api.get).toHaveBeenCalledTimes(2))
})

it('shows existing data with a collection-paused notice', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: usage,
      collection_enabled: false,
      update_interval_minutes: 10,
    },
  })
  renderUsage()
  await screen.findByRole('figure', { name: 'Usage comparison' })
  expect(
    screen.getByText(
      'Usage collection is paused. Previously collected data is still available.'
    )
  ).toBeInTheDocument()
  expect(screen.getByText(/Updates every 10 minutes/)).toBeInTheDocument()
})

it('shows an empty state in both views for a date range without usage', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: [],
      collection_enabled: true,
      update_interval_minutes: 5,
    },
  })
  renderUsage()
  await screen.findByText('No API key usage in this date range')
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  expect(screen.queryByRole('figure')).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Daily details' }))
  expect(
    screen.getByText('No API key usage in this date range')
  ).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeDisabled()
  expect(api.get).toHaveBeenCalledTimes(1)
})

it('rejects failed business responses and retries from the error state', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockResolvedValueOnce({
    data: { success: false, code: 'TOKEN_DAILY_USAGE_FAILED' },
  })
  renderUsage()
  await screen.findByRole('button', { name: 'Retry' })
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  await screen.findByRole('figure', { name: 'Usage comparison' })
})

it('paginates key comparisons and daily details with the shared controls', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: Array.from({ length: 21 }, (_, i) => ({
        ...usage[0],
        token_id: i + 1,
        token_name: `Key ${i + 1}`,
      })),
      collection_enabled: true,
      update_interval_minutes: 5,
    },
  })
  renderUsage()
  await screen.findByRole('figure', { name: 'Usage comparison' })
  expect(screen.getByText('Key 1 #1: $2')).toBeInTheDocument()
  expect(screen.queryByText('Key 9 #9: $2')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  expect(screen.getByText('Key 9 #9: $2')).toBeInTheDocument()
  expect(screen.queryByText('Key 1 #1: $2')).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Daily details' }))
  await screen.findByText('Key 1 #1')
  expect(screen.queryByText('Key 21 #21')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await screen.findByText('Key 21 #21')
  expect(screen.queryByText('Key 1 #1')).not.toBeInTheDocument()
})

it('uses the shared date picker to change the range and blocks ranges over 31 days', async () => {
  const user = userEvent.setup()
  renderUsage()
  await screen.findByRole('figure', { name: 'Usage comparison' })
  await user.click(screen.getByRole('button', { name: 'Start Date' }))
  await user.click(
    await screen.findByRole('button', { name: /October 13th, 2026/ })
  )
  await waitFor(() =>
    expect(api.get).toHaveBeenLastCalledWith(
      '/api/data/token/daily-usage',
      expect.objectContaining({
        params: expect.objectContaining({
          start_timestamp: Date.parse('2026-10-13T00:00:00+08:00') / 1000,
        }),
      })
    )
  )
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Choose the Month' }),
    '8'
  )
  await user.click(
    await screen.findByRole('button', { name: /September 1st, 2026/ })
  )
  await screen.findByRole('alert')
  expect(screen.getByRole('alert')).toHaveTextContent(
    'Choose a time range of up to 31 days.'
  )
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Refresh' })).toBeDisabled()
  expect(api.get).toHaveBeenCalledTimes(2)
})

it('updates numbers and calendar localization when the interface language changes', async () => {
  const user = userEvent.setup()
  renderUsage()
  await screen.findByRole('figure', { name: 'Usage comparison' })
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Usage metric' }),
    'token_used'
  )
  expect(screen.getByText('Employee A #11: 25,000')).toBeInTheDocument()
  for (const language of [
    'zhCN',
    'zhTW',
    'en',
    'fr',
    'ja',
    'ru',
    'vi',
    'invalid',
  ]) {
    await act(() => i18next.changeLanguage(language))
    expect(screen.getByRole('figure')).toBeInTheDocument()
    expect(screen.queryByText('Invalid Date')).not.toBeInTheDocument()
    if (language === 'zhCN' || language === 'zhTW') {
      await user.click(
        screen.getByRole('button', { name: i18next.t('Start Date') })
      )
      expect(screen.getByRole('grid')).toHaveAccessibleName(/月/u)
      await user.keyboard('{Escape}')
    }
  }
  await act(() => i18next.changeLanguage('fr'))
  expect(screen.getByText(/Employee A #11: 25\s000/u)).toBeInTheDocument()
  await user.click(
    screen.getByRole('tab', { name: i18next.t('Daily details') })
  )
  expect(
    within(screen.getByRole('table')).getByText(/25\s000/u)
  ).toBeInTheDocument()
})

it('defaults to totals per key and preserves the chosen metric and data when switching views', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: [
        ...usage,
        {
          ...usage[0],
          date: '2026-10-19',
          count: 100,
          token_used: 200,
          quota: 500000,
        },
      ],
      collection_enabled: true,
      update_interval_minutes: 5,
    },
  })
  renderUsage()
  const chart = await screen.findByRole('figure', { name: 'Usage comparison' })
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
  expect(
    within(chart)
      .getAllByRole('listitem')
      .map((item) => item.textContent)
  ).toEqual(['Employee A #11: $3', 'Deleted Key #13: $1', 'Employee B #12: $0'])
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Usage metric' }),
    'count'
  )
  expect(screen.getByText('Employee A #11: 1,334')).toBeInTheDocument()
  expect(screen.getByText('Employee B #12: 1')).toBeInTheDocument()
  await user.selectOptions(
    screen.getByRole('combobox', { name: 'Usage metric' }),
    'token_used'
  )
  expect(screen.getByText('Employee A #11: 25,200')).toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Daily details' }))
  expect(screen.getByRole('table')).toBeInTheDocument()
  expect(screen.getAllByRole('row')).toHaveLength(5)
  expect(screen.queryByRole('figure')).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Usage comparison' }))
  expect(screen.getByRole('combobox', { name: 'Usage metric' })).toHaveValue(
    'token_used'
  )
  expect(screen.getByText('Employee A #11: 25,200')).toBeInTheDocument()
  expect(api.get).toHaveBeenCalledTimes(1)
})
