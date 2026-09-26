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
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import type { SystemInstance } from '@/features/system-info/types'
import { api } from '@/lib/api'

import { ApiInfoSection } from '../api-info-section'

const address = {
  id: 1,
  url: 'https://api.example.com',
  route: 'Primary',
  description: 'API',
  color: 'blue',
  node_names: ['saved-node'],
}
const now = Math.floor(Date.now() / 1000)
const instances: SystemInstance[] = [
  {
    node_name: 'cn-1',
    status: 'online',
    stale_after_seconds: 90,
    last_seen_at: now,
    started_at: now - 100,
  },
]
let client: QueryClient

beforeEach(() => {
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/system-info/instances') {
      return { data: { success: true, data: instances } }
    }
    throw new Error(`Unexpected GET: ${url}`)
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

afterEach(() => {
  cleanup()
  client.clear()
  vi.restoreAllMocks()
})

it('saves multi-node associations and retains the address draft after a failed save', async () => {
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <ApiInfoSection enabled data={JSON.stringify([address])} />
    </QueryClientProvider>
  )
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  const dialog = await screen.findByRole('dialog')
  await user.click(
    within(dialog).getByRole('combobox', { name: 'Associated nodes' })
  )
  await user.click(await screen.findByRole('option', { name: 'cn-1' }))
  await user.keyboard('{Escape}')
  await user.click(within(dialog).getByRole('button', { name: 'Update' }))
  vi.mocked(api.put).mockRejectedValueOnce(new Error('Network unavailable'))
  const save = screen.getByRole('button', { name: 'Save Settings' })
  await user.click(save)
  await waitFor(() => expect(save).toBeEnabled())
  expect(screen.getByText('saved-node, cn-1')).toBeInTheDocument()
  await user.click(save)
  await waitFor(() =>
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: 'console_setting.api_info',
      value: JSON.stringify([
        { ...address, node_names: ['saved-node', 'cn-1'] },
      ]),
    })
  )
  for (const [, payload] of vi.mocked(api.put).mock.calls) {
    expect(payload).toMatchObject({ key: 'console_setting.api_info' })
  }
})
