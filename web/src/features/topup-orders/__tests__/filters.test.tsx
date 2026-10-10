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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { TopupOrders } from '../index'

type Params = { keyword?: string; to?: number }

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: { page: 1, page_size: 20, total: 0, items: [] },
    },
  })
})

afterEach(() => {
  vi.restoreAllMocks()
})

function renderOrders() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <TopupOrders />
    </QueryClientProvider>
  )
}

function requestedParams() {
  return vi
    .mocked(api.get)
    .mock.calls.map(([, config]) => (config?.params ?? {}) as Params)
}

it('includes every second of the selected end minute in the time filter', async () => {
  renderOrders()
  fireEvent.change(await screen.findByLabelText('End time'), {
    target: { value: '2026-09-26T10:00' },
  })
  const minuteStart = Math.floor(new Date('2026-09-26T10:00').getTime() / 1000)
  await waitFor(() =>
    expect(requestedParams().at(-1)?.to).toBe(minuteStart + 60)
  )
})

it('searches once typing pauses instead of on every keystroke', async () => {
  const user = userEvent.setup()
  renderOrders()
  await user.type(
    await screen.findByPlaceholderText(
      'Search user, order no. or payment transaction ID'
    ),
    'abc'
  )
  await waitFor(() =>
    expect(requestedParams().some((params) => params.keyword === 'abc')).toBe(
      true
    )
  )
  const keywords = requestedParams().map((params) => params.keyword)
  expect(keywords).not.toContain('a')
  expect(keywords).not.toContain('ab')
})
