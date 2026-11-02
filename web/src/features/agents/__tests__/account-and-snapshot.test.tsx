/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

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
  render,
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { AccountSummary } from '../components/account-summary'
import { ReversalPanel } from '../components/reversal-panel'
import { ReversalSnapshot } from '../components/reversal-snapshot'
import { useAgentFormat } from '../lib/format'
import { overview } from './fixtures'

const client = new QueryClient({
  defaultOptions: { queries: { retry: false } },
})
afterEach(async () => {
  client.clear()
  await i18next.changeLanguage('en')
})
it('shows disabled effective membership and preserves historical balances for an absent member', () => {
  const view = render(<AccountSummary overview={overview} />)
  expect(screen.getByText(/Partner.*Disabled/)).toBeVisible()
  expect(screen.getByText(/500.00/)).toBeVisible()
  view.rerender(<AccountSummary overview={{ ...overview, member: null }} />)
  expect(
    screen.getByText(
      'No active agent membership. Historical balances and records remain accessible.'
    )
  ).toBeVisible()
  expect(screen.getByText(/500.00/)).toBeVisible()
})
it('explains non-CNY order exclusion and preserves the supplied currency', () => {
  const view = render(
    <ReversalSnapshot
      snapshot={{
        top_up_id: 1,
        eligible: false,
        reason: 'unverified_or_non_cny_currency',
        currency: 'USD',
        paid_cents: 10000,
        created_at: 1700000000,
        path_snapshot: '[]',
      }}
    />
  )
  expect(screen.getByText('Not eligible')).toBeVisible()
  expect(screen.getByText('USD')).toBeVisible()
  expect(
    screen.getByText('Unverified or non-CNY payment currency')
  ).toBeVisible()
  view.rerender(<ReversalSnapshot snapshot={null} />)
  expect(screen.getByRole('status')).toHaveTextContent(
    'No commission snapshot is recorded for this order.'
  )
})
it('invalidates an old reversal preview as soon as the trade number changes', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        top_up_id: 1,
        trade_no: 'trade-a',
        already_reversed: false,
        order_snapshot: null,
        commissions: [
          { id: 1, user_id: 42, amount_cents: 100, status: 'settled' },
        ],
      },
    },
  })
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <ReversalPanel />
    </QueryClientProvider>
  )
  await user.type(screen.getByLabelText('Trade number'), 'trade-a')
  await user.click(screen.getByRole('button', { name: 'Preview reversal' }))
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Reverse commissions' })
    ).toBeEnabled()
  )
  await user.clear(screen.getByLabelText('Trade number'))
  await user.type(screen.getByLabelText('Trade number'), 'trade-b')
  expect(
    screen.getByRole('button', { name: 'Reverse commissions' })
  ).toBeDisabled()
  expect(screen.queryByText('Ready for reversal')).not.toBeInTheDocument()
})
it('switches CNY/percentage formats with interface language including zhCN and zhTW', async () => {
  const hook = renderHook(() => useAgentFormat())
  expect(hook.result.current.money(12345)).toContain('123.45')
  expect(hook.result.current.rate(100)).toBe('1%')
  for (const language of ['fr', 'ru', 'vi']) {
    await act(async () => {
      await i18next.changeLanguage(language)
    })
    expect(hook.result.current.money(12345)).toContain('123,45')
  }
  await act(async () => {
    await i18next.changeLanguage('ja')
  })
  expect(hook.result.current.money(12345)).toContain('123.45')
  await act(async () => {
    await i18next.changeLanguage('zhCN')
  })
  expect(hook.result.current.money(12345)).toContain('123.45')
  await act(async () => {
    await i18next.changeLanguage('zhTW')
  })
  expect(hook.result.current.rate(100)).toBe('1%')
  await act(async () => {
    await i18next.changeLanguage('invalid_locale')
  })
  expect(hook.result.current.money(12345)).toContain('123.45')
})

it('preserves every cent through the supported cash limit and negative ledger deltas', () => {
  const hook = renderHook(() => useAgentFormat())
  expect(hook.result.current.money(8_999_999_999_999_999)).toContain(
    '89,999,999,999,999.99'
  )
  expect(hook.result.current.money(-1)).toContain('-CN¥0.01')
})
