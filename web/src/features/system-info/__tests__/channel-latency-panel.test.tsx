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

afterEach(() => {
  cleanup()
  queryClients.forEach((client) => client.clear())
  queryClients.length = 0
  vi.restoreAllMocks()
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
})

it('shows the empty state before the first run', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [], total: 0 },
  })
  renderPanel()
  expect(await screen.findByText('No first-byte checks yet')).toBeVisible()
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
    screen.getByText('We could not load channel first-byte checks.')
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
