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
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { cloneElement, type ReactElement, type ReactNode } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'
import {
  parseSidebarModulesAdmin,
  serializeSidebarModulesAdmin,
} from '@/features/system-settings/maintenance/config'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { aggregateTokenUsage } from '../../../lib/token-usage'
import type { DashboardFilters, TokenUsagePoint } from '../../../types'
import { TokenUsageSection } from '../token-usage-section'

const chart = vi.hoisted(() => ({
  showTooltip: false,
  point: {} as TokenUsagePoint,
}))

// SVG layout is a browser boundary. Keep the real shared chart container and
// tooltip so their label contract is exercised together with this feature.
vi.mock('recharts', () => ({
  ResponsiveContainer: (props: { children: ReactNode }) => props.children,
  ComposedChart: (props: { data: TokenUsagePoint[]; children: ReactNode }) => {
    chart.point = props.data[0]
    return (
      <div data-testid='trend'>
        {JSON.stringify(props.data)}
        {chart.showTooltip && props.children}
      </div>
    )
  },
  Tooltip: (props: { content: ReactElement }) =>
    cloneElement(props.content, {
      active: true,
      label: chart.point.created_at,
      payload: [
        {
          name: 'cache_read_tokens',
          dataKey: 'cache_read_tokens',
          value: chart.point.cache_read_tokens,
          payload: chart.point,
        },
      ],
    } as object),
  Legend: () => null,
  Area: () => null,
  CartesianGrid: () => null,
  Line: () => null,
  XAxis: () => null,
  YAxis: () => null,
}))

const point: TokenUsagePoint = {
  created_at: 1791410400,
  input_uncached_tokens: 1000,
  output_tokens: 20,
  cache_write_tokens: 0,
  cache_read_tokens: 9000,
  input_total_tokens: 10000,
  requests: 2,
  included_requests: 1,
}
const filters = {
  start_timestamp: new Date(point.created_at * 1000),
  end_timestamp: new Date((point.created_at + 7200) * 1000),
  username: 'alice',
}
let client: QueryClient

beforeEach(() => {
  chart.showTooltip = false
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(['status'], { token_usage_user_enabled: false })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'alice', role: 1 })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [point] },
  })
})

it.each([
  ['hour', '2026-10-08 10:00'],
  ['day', '2026-10-08 00:00'],
  ['week', '2026-10-05 00:00'],
] as const)(
  'shows the hovered %s timestamp through the real shared tooltip with a numeric time axis',
  async (granularity, expected) => {
    chart.showTooltip = true
    const created_at = new Date(2026, 9, 8, 10).getTime() / 1000
    vi.mocked(api.get).mockResolvedValue({
      data: { success: true, data: [{ ...point, created_at }] },
    })
    client.setQueryData(['status'], { token_usage_user_enabled: true })
    renderSection(granularity)
    await screen.findByTestId('trend')
    expect(screen.queryByText('Invalid Date')).not.toBeInTheDocument()
    expect(screen.getByText(expected)).toBeInTheDocument()
  }
)
afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
})

function renderSection(
  granularity: DashboardFilters['time_granularity'] = 'hour'
) {
  return render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <TokenUsageSection
          filters={{ ...filters, time_granularity: granularity }}
          models={[{ model_name: 'model-a', created_at: point.created_at }]}
        />
      </ThemeProvider>
    </QueryClientProvider>
  )
}

it('keeps user trends disabled in legacy settings and persists an explicit toggle', () => {
  const config = parseSidebarModulesAdmin(
    '{"console":{"enabled":true,"detail":true}}'
  )
  expect(config.console.token_usage).toBe(false)
  config.console.token_usage = true
  expect(
    parseSidebarModulesAdmin(serializeSidebarModulesAdmin(config)).console
      .token_usage
  ).toBe(true)
})

it('staff without statistics permission follow the personal trend visibility setting', () => {
  useAuthStore.getState().auth.setUser({
    id: 3,
    username: 'finance',
    role: 10,
    permissions: { admin_permissions: { order: { read: true } } },
  })
  renderSection()
  expect(screen.queryByText('Token usage trends')).not.toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalled()
})

it('hides the chart for users by default; enabling it fetches only their own data and disabling cancels requests', async () => {
  renderSection()
  expect(screen.queryByText('Token usage trends')).not.toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalled()
  act(() => client.setQueryData(['status'], { token_usage_user_enabled: true }))
  await screen.findByTestId('trend')
  expect(api.get).toHaveBeenCalledWith(
    '/api/data/token-usage',
    expect.objectContaining({
      params: expect.objectContaining({ username: undefined }),
    })
  )
  expect(screen.getByRole('status')).toHaveTextContent(
    'Included 1 of 2 requests'
  )
  expect(screen.getByRole('status')).toHaveTextContent('90%')

  let signal: AbortSignal | undefined
  vi.mocked(api.get).mockImplementation((_url, options) => {
    signal = options?.signal as AbortSignal
    return new Promise(() => undefined)
  })
  await userEvent.click(screen.getByRole('button', { name: 'Refresh' }))
  await waitFor(() => expect(signal).toBeDefined())
  act(() =>
    client.setQueryData(['status'], { token_usage_user_enabled: false })
  )
  await waitFor(() => expect(signal?.aborted).toBe(true))
  expect(screen.queryByText('Token usage trends')).not.toBeInTheDocument()
})

it.each([10, 100])(
  'keeps administrators visible with the user switch off (role %s)',
  async (role) => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'admin',
      role,
      permissions: { admin_permissions: { statistics: { read: true } } },
    })
    renderSection()
    await screen.findByTestId('trend')
    expect(api.get).toHaveBeenCalledWith(
      '/api/data/token-usage',
      expect.objectContaining({
        params: expect.objectContaining({ username: 'alice' }),
      })
    )
    await userEvent.click(screen.getByRole('combobox'))
    await userEvent.click(screen.getByRole('option', { name: 'model-a' }))
    await waitFor(() =>
      expect(api.get).toHaveBeenLastCalledWith(
        '/api/data/token-usage',
        expect.objectContaining({
          params: expect.objectContaining({ model_name: 'model-a' }),
        })
      )
    )
  }
)

it('does not reuse another account’s trend and hides data after permission is revoked', async () => {
  act(() => client.setQueryData(['status'], { token_usage_user_enabled: true }))
  renderSection()
  await screen.findByTestId('trend')
  vi.mocked(api.get).mockResolvedValue({
    data: { success: false, code: 'TOKEN_USAGE_DISABLED' },
  })
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 2, username: 'bob', role: 1 })
  )
  await screen.findByText('Token usage trends are not enabled for users.')
  expect(screen.queryByTestId('trend')).not.toBeInTheDocument()
})

it('shows an empty state when no log has comparable usage', async () => {
  act(() => client.setQueryData(['status'], { token_usage_user_enabled: true }))
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: [
        {
          ...point,
          included_requests: 0,
          cache_read_tokens: 0,
          input_total_tokens: 0,
        },
      ],
    },
  })
  renderSection()
  await screen.findByText(
    'No recorded cache usage in this range. Try another model or time range.'
  )
  expect(screen.queryByTestId('trend')).not.toBeInTheDocument()
})

it('weights the daily hit rate by tokens, preserves unknown usage, and plots idle buckets at zero', () => {
  const day = new Date(2026, 9, 8).getTime() / 1000
  const points = aggregateTokenUsage(
    [
      { ...point, created_at: day },
      {
        ...point,
        created_at: day + 3600,
        input_uncached_tokens: 100,
        input_total_tokens: 100,
        cache_read_tokens: 0,
      },
      {
        ...point,
        created_at: day + 86400,
        included_requests: 0,
        input_total_tokens: 0,
        cache_read_tokens: 0,
      },
      {
        ...point,
        created_at: day + 2 * 86400,
        requests: 0,
        included_requests: 0,
        input_total_tokens: 0,
        input_uncached_tokens: 0,
        output_tokens: 0,
        cache_read_tokens: 0,
      },
    ],
    'day'
  )
  expect(points[0].cache_hit_rate).toBeCloseTo((9000 / 10100) * 100)
  expect(points[0].input_uncached_tokens).toBe(1100)
  expect(points[1].cache_read_tokens).toBeNull()
  expect(points[1].cache_hit_rate).toBeNull()
  expect(points[2].cache_read_tokens).toBe(0)
  expect(points[2].cache_hit_rate).toBe(0)
})

it('formats counts for both Chinese locale codes and responds to language changes', async () => {
  act(() => client.setQueryData(['status'], { token_usage_user_enabled: true }))
  renderSection()
  await screen.findByTestId('trend')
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
    expect(screen.getByTestId('trend')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('90%')
  }
  await act(() => i18next.changeLanguage('en'))
})
