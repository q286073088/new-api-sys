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
import { cleanup, render, screen, within } from '@testing-library/react'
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

function renderPanel() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ChannelLatencyPanel />
    </QueryClientProvider>
  )
  return client
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('lists every checked channel with its alert state', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [alertRun], total: 1 },
  })
  const client = renderPanel()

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

  const slowRow = screen.getByText('#7 slow-channel').closest('tr')
  const healthyRow = screen.getByText('#8 healthy-channel').closest('tr')
  expect(slowRow).not.toBeNull()
  expect(healthyRow).not.toBeNull()
  expect(within(slowRow as HTMLElement).getByText('Alerted')).toBeVisible()
  expect(within(healthyRow as HTMLElement).getByText('Normal')).toBeVisible()
  expect(within(slowRow as HTMLElement).getByText('12s')).toBeVisible()
  client.clear()
})

it('shows the empty state before the first run', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [], total: 0 },
  })
  const client = renderPanel()
  expect(await screen.findByText('No first-byte checks yet')).toBeVisible()
  client.clear()
})
