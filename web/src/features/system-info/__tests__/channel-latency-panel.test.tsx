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
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ChannelLatencyPanel } from '../components/channel-latency-panel'

const alertRun = {
  id: 1,
  task_id: 'latency-run',
  type: 'channel_latency_alert',
  status: 'succeeded',
  created_at: 100,
  updated_at: 200,
  result: {
    window_minutes: 10,
    threshold_seconds: 10,
    consecutive_threshold: 3,
    alerted_count: 1,
    notification: 'sent',
    channels: [
      {
        channel_id: 7,
        channel_name: 'slow-channel',
        requests: 12,
        slow: 4,
        no_first_byte: 1,
        avg_ttft_ms: 12000,
        consecutive_slow: 4,
        alerted: true,
        cooldown: false,
      },
      {
        channel_id: 8,
        channel_name: 'healthy-channel',
        requests: 30,
        slow: 0,
        no_first_byte: 0,
        avg_ttft_ms: 800,
        consecutive_slow: 0,
        alerted: false,
        cooldown: false,
      },
    ],
  },
}

const earlierRun = {
  ...alertRun,
  id: 2,
  task_id: 'earlier-latency-run',
  updated_at: 150,
  result: {
    ...alertRun.result,
    window_minutes: 15,
    threshold_seconds: 8,
    consecutive_threshold: 2,
    notification: 'failed',
    notification_error: 'Robot delivery failed',
    channels: [
      {
        ...alertRun.result.channels[0],
        channel_id: 6,
        channel_name: 'earlier-channel',
        requests: 25,
        slow: 6,
        consecutive_slow: 5,
        avg_ttft_ms: 15000,
      },
    ],
  },
}

const queryClients: QueryClient[] = []

function renderPanel() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClients.push(client)
  render(
    <QueryClientProvider client={client}>
      <ChannelLatencyPanel />
    </QueryClientProvider>
  )
  return client
}

afterEach(async () => {
  cleanup()
  queryClients.forEach((client) => client.clear())
  queryClients.length = 0
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

it('lists every checked channel with its alert state', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [alertRun], total: 1 },
  })
  renderPanel()

  expect(await screen.findByText('#7 slow-channel')).toBeVisible()
  expect(screen.getByText('Alert sent')).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/system-task/list',
    expect.objectContaining({
      params: expect.objectContaining({
        type: 'channel_latency_alert',
        scope: 'history',
      }),
    })
  )

  const slowRow = screen.getByRole('row', { name: /#7 slow-channel/ })
  const healthyRow = screen.getByRole('row', { name: /#8 healthy-channel/ })
  expect(within(slowRow).getByText('Alerted')).toBeVisible()
  expect(within(healthyRow).getByText('Normal')).toBeVisible()
  expect(within(slowRow).getByText('12s')).toBeVisible()
  expect(screen.getByText('First-byte results: 2 of 2')).toBeVisible()
  expect(screen.queryByText('Monitoring warnings')).not.toBeInTheDocument()
})

it('shows the empty state before the first run', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [], total: 0 },
  })
  renderPanel()
  expect(await screen.findByText('No channel alert checks yet')).toBeVisible()
  expect(
    within(screen.getByRole('navigation', { name: 'Page' })).getByText('0')
  ).toBeVisible()
  expect(screen.getByText('1 / 1')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Go to previous page' })
  ).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeDisabled()
})

it('requests each history page from the server and shows earlier channel and notification results', async () => {
  const user = userEvent.setup()
  const get = vi.spyOn(api, 'get').mockImplementation(async (_url, config) => ({
    data: {
      success: true,
      data: config?.params?.offset === 20 ? [earlierRun] : [alertRun],
      total: 21,
    },
  }))
  renderPanel()

  expect(await screen.findByText('#7 slow-channel')).toBeVisible()
  expect(
    within(screen.getByRole('navigation', { name: 'Page' })).getByText('21')
  ).toBeVisible()
  expect(screen.getByText('1 / 2')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Go to previous page' })
  ).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeEnabled()
  expect(get).toHaveBeenLastCalledWith(
    '/api/system-task/list',
    expect.objectContaining({
      params: {
        limit: 20,
        offset: 0,
        scope: 'history',
        type: 'channel_latency_alert',
      },
    })
  )

  await user.click(screen.getByRole('button', { name: 'Go to next page' }))

  const earlierRow = await screen.findByRole('row', {
    name: /#6 earlier-channel/,
  })
  expect(
    within(earlierRow)
      .getAllByRole('cell')
      .map((cell) => cell.textContent)
  ).toEqual(['#6 earlier-channel', '25', '6', '5', '15s', 'Alerted'])
  const earlierWindow = screen.getByText(/Window: 15 min/)
  expect(earlierWindow).toHaveTextContent('Threshold: 8s')
  expect(earlierWindow).toHaveTextContent('Consecutive: 2')
  expect(screen.getByText('Alert failed')).toBeVisible()
  expect(screen.getByText('Robot delivery failed')).toBeVisible()
  expect(screen.queryByText('#7 slow-channel')).not.toBeInTheDocument()
  expect(screen.queryByText('Alert sent')).not.toBeInTheDocument()
  expect(screen.getByText('2 / 2')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Go to previous page' })
  ).toBeEnabled()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeDisabled()
  expect(get).toHaveBeenLastCalledWith(
    '/api/system-task/list',
    expect.objectContaining({
      params: {
        limit: 20,
        offset: 20,
        scope: 'history',
        type: 'channel_latency_alert',
      },
    })
  )

  await user.click(screen.getByRole('button', { name: 'Go to previous page' }))

  expect(await screen.findByText('#7 slow-channel')).toBeVisible()
  expect(screen.queryByText('#6 earlier-channel')).not.toBeInTheDocument()
  expect(screen.getByText('1 / 2')).toBeVisible()
  await waitFor(() =>
    expect(get).toHaveBeenLastCalledWith(
      '/api/system-task/list',
      expect.objectContaining({
        params: expect.objectContaining({ offset: 0 }),
      })
    )
  )
})

it('hides previous page results while the new page loads or fails and retries that page', async () => {
  const user = userEvent.setup()
  let rejectPage!: (reason: Error) => void
  const pendingPage = new Promise<never>((_resolve, reject) => {
    rejectPage = reject
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: { success: true, data: [alertRun], total: 21 },
    })
    .mockImplementationOnce(() => pendingPage)
    .mockResolvedValue({
      data: { success: true, data: [earlierRun], total: 21 },
    })
  renderPanel()
  expect(await screen.findByText('#7 slow-channel')).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'Go to next page' }))

  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeDisabled()
  )
  expect(screen.queryByText('#7 slow-channel')).not.toBeInTheDocument()
  expect(screen.queryByText('Alert sent')).not.toBeInTheDocument()

  await act(async () => {
    rejectPage(new Error('Earlier checks unavailable'))
  })

  expect(await screen.findByText('Earlier checks unavailable')).toBeVisible()
  expect(
    screen.getByText('We could not load channel alert checks.')
  ).toBeVisible()
  expect(screen.queryByText('#7 slow-channel')).not.toBeInTheDocument()
  expect(screen.queryByText('Alert sent')).not.toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Retry' }))

  expect(await screen.findByText('#6 earlier-channel')).toBeVisible()
  expect(
    screen.queryByText('Earlier checks unavailable')
  ).not.toBeInTheDocument()
  expect(screen.getByText('2 / 2')).toBeVisible()
  expect(get).toHaveBeenLastCalledWith(
    '/api/system-task/list',
    expect.objectContaining({
      params: {
        limit: 20,
        offset: 20,
        scope: 'history',
        type: 'channel_latency_alert',
      },
    })
  )
})

it('returns to an available page when the history total shrinks', async () => {
  const user = userEvent.setup()
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: { success: true, data: [alertRun], total: 21 },
    })
    .mockResolvedValueOnce({ data: { success: true, data: [], total: 1 } })
    .mockResolvedValue({ data: { success: true, data: [alertRun], total: 1 } })
  renderPanel()
  expect(await screen.findByText('#7 slow-channel')).toBeVisible()

  await user.click(screen.getByRole('button', { name: 'Go to next page' }))

  await waitFor(() => expect(screen.getByText('1 / 1')).toBeVisible())
  expect(await screen.findByText('#7 slow-channel')).toBeVisible()
  expect(
    within(screen.getByRole('navigation', { name: 'Page' })).getByText('1')
  ).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Go to previous page' })
  ).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeDisabled()
  expect(get).toHaveBeenLastCalledWith(
    '/api/system-task/list',
    expect.objectContaining({ params: expect.objectContaining({ offset: 0 }) })
  )
})

it('shows combined alert totals, capped disable results and only the top three spenders', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      total: 1,
      data: [
        {
          ...alertRun,
          result: {
            ...alertRun.result,
            notification: 'skipped',
            total_channels: 12,
            total_error_channels: 5,
            total_disable_results: 7,
            total_high_spend_users: 9,
            result_limit: 100,
            truncated: true,
            error_channels: [
              {
                channel_id: 9,
                channel_name: 'failing',
                consecutive: 3,
                threshold: 3,
                threshold_reached: true,
              },
            ],
            auto_disabled_channels: [
              {
                channel_id: 9,
                channel_name: 'failing',
                consecutive: 3,
                attempted: true,
                succeeded: true,
              },
              {
                channel_id: 10,
                channel_name: 'protected',
                consecutive: 4,
                attempted: false,
                succeeded: false,
                reason: 'auto_disable_not_enabled',
              },
            ],
            high_spend_users: [
              {
                user_id: 1,
                username: 'big-quota',
                amount: '9007199254740993',
                threshold: '100',
                currency: 'TOKENS',
                currency_symbol: '¥',
              },
              {
                user_id: 2,
                username: 'dollar-user',
                amount: '140.123456',
                threshold: '100.000001',
                currency: 'USD',
                currency_symbol: '$',
              },
              {
                user_id: 3,
                username: 'custom-user',
                amount: '120',
                threshold: '100',
                currency: 'CUSTOM',
                currency_symbol: '€',
              },
              {
                user_id: 4,
                username: 'fourth-user',
                amount: '110',
                threshold: '100',
                currency: 'USD',
                currency_symbol: '$',
              },
            ],
          },
        },
      ],
    },
  })
  renderPanel()

  expect(await screen.findByText('First-byte results: 2 of 12')).toBeVisible()
  expect(screen.getByText('Consecutive channel errors: 1 of 5')).toBeVisible()
  expect(screen.getByText('Automatic disable results: 2 of 7')).toBeVisible()
  expect(screen.getByText('Top 3 high-spend users')).toBeVisible()
  expect(
    screen.getByText(/One or more result lists are capped at 100 entries/)
  ).toBeVisible()
  expect(screen.getByText('No robot configured')).toBeVisible()
  expect(screen.getByText(/Disable threshold reached \(3\)/)).toBeVisible()
  expect(screen.getByText(/Disabled successfully/)).toBeVisible()
  expect(
    screen.getByText('Global auto-disable or channel AutoBan is off.', {
      exact: false,
    })
  ).toBeVisible()
  expect(
    screen.getByText(/9,007,199,254,740,993 Internal quota units/)
  ).toBeVisible()
  expect(screen.queryByText(/¥9/)).not.toBeInTheDocument()
  expect(screen.getByText(/\$140\.123456.*\$100\.000001/)).toBeVisible()
  expect(screen.getByText(/€120.*€100/)).toBeVisible()
  expect(screen.queryByText(/fourth-user/)).not.toBeInTheDocument()
})

it('explains semicolon-separated monitoring warnings without reporting a disable as successful', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      total: 1,
      data: [
        {
          ...alertRun,
          result: {
            ...alertRun.result,
            channels: null,
            notification: 'failed',
            monitor_warning:
              'channel_names_unavailable; channel_error_samples_incomplete;user_spend_query_failed;task_lease_unavailable;task_cancelled;notification_config_unavailable;monitor_error;notification_config_unavailable;future_warning;',
            auto_disabled_channels: [
              {
                channel_id: 9,
                channel_name: 'paused',
                consecutive: 3,
                attempted: false,
                succeeded: false,
                reason: 'monitor_error',
              },
            ],
          },
        },
      ],
    },
  })
  renderPanel()

  expect(await screen.findByText('Monitoring warnings')).toBeVisible()
  const warning = screen.getByRole('alert')
  for (const message of [
    'Channel names could not be loaded.',
    'Channel error samples are incomplete; automatic disabling was skipped.',
    'The user spend query failed.',
    'The monitor task could not verify its lease; automatic disabling was skipped.',
    'The monitor task was cancelled before automatic disabling.',
    'Notification settings could not be loaded.',
    'Monitor state could not be read; automatic disabling was skipped.',
    'An unknown monitoring issue occurred.',
    'Monitoring issues only raise alerts; automatic channel disabling is skipped.',
  ]) {
    expect(within(warning).getByText(message)).toBeVisible()
  }
  expect(within(warning).queryByText('future_warning')).not.toBeInTheDocument()
  expect(
    within(warning).getAllByText('Notification settings could not be loaded.')
  ).toHaveLength(1)
  expect(screen.getByText(/Disable not attempted/)).toBeVisible()
  expect(screen.queryByText('Disabled successfully')).not.toBeInTheDocument()
  expect(screen.getByText('No streamed requests in the window.')).toBeVisible()
  expect(screen.getByText('Alert failed')).toBeVisible()
})

it('keeps skip and failure reasons readable in results from older backends without totals', async () => {
  const reasons = [
    [
      'mixed_keys',
      'Errors involved multiple keys; automatic disabling was skipped.',
    ],
    [
      'missing_key',
      'The affected key could not be identified; automatic disabling was skipped.',
    ],
    [
      'unreliable_or_changed',
      'Error samples were incomplete or channel settings changed; automatic disabling was skipped.',
    ],
    [
      'channel_lookup_failed',
      'Channel status could not be loaded; automatic disabling was skipped.',
    ],
    [
      'channel_state_changed',
      'Channel status or settings changed before automatic disabling.',
    ],
    ['disable_failed', 'The channel status update failed.'],
  ]
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      total: 1,
      data: [
        {
          ...alertRun,
          result: {
            ...alertRun.result,
            notification: 'none',
            auto_disabled_channels: reasons.map(([reason], index) => ({
              channel_id: index + 1,
              channel_name: `channel-${reason}`,
              consecutive: 3,
              attempted: reason === 'disable_failed',
              succeeded: false,
              reason,
            })),
          },
        },
      ],
    },
  })
  renderPanel()
  expect(
    await screen.findByText('Automatic disable results: 6 of 6')
  ).toBeVisible()
  for (const [, message] of reasons) {
    expect(screen.getByText(message, { exact: false })).toBeVisible()
  }
  expect(screen.getByText(/Could not disable channel/)).toBeVisible()
  expect(screen.getByText('No alert')).toBeVisible()
})

it.each([
  ['zhCN', '1,000.123456'],
  ['zhTW', '1,000.123456'],
  ['en', '1,000.123456'],
  ['fr', '1\u202f000,123456'],
  ['ru', '1\u00a0000,123456'],
  ['ja', '1,000.123456'],
  ['vi', '1.000,123456'],
  ['invalid_locale_!', '1,000.123456'],
])(
  'formats historical currency amounts after changing the interface language to %s',
  async (language, amount) => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        total: 1,
        data: [
          {
            ...alertRun,
            result: {
              ...alertRun.result,
              high_spend_users: [
                {
                  user_id: 1,
                  username: 'spender',
                  amount: '1000.123456',
                  threshold: '100',
                  currency: 'CNY',
                  currency_symbol: '¥',
                },
              ],
            },
          },
        ],
      },
    })
    renderPanel()
    expect(await screen.findByText(/spender.*¥1,000\.123456/)).toBeVisible()
    await act(() => i18next.changeLanguage(language))
    expect(
      screen.getByText(
        (_, element) =>
          element?.tagName === 'LI' &&
          Boolean(element.textContent?.includes(`¥${amount}`))
      )
    ).toBeVisible()
  }
)
