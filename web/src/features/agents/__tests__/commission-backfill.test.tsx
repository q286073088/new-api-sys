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
import { createHash, webcrypto } from 'node:crypto'

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import type { CommissionBackfillPreview } from '@/features/agents/types'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { CommissionBackfillPanel } from '../components/commission-backfill-panel'

const previewSnapshot: CommissionBackfillPreview = {
  order_type: 'topup',
  top_up_id: 125,
  trade_no: 'BACKFILL-125',
  user_id: 42,
  username: 'invitee',
  order_status: 'success',
  complete_time: 1_700_000_000,
  paid_cents: 10_000,
  currency: 'CNY',
  paid_source: 'verified_payment',
  base_quota: 500_000,
  base_source: 'order_snapshot',
  base_price: '1',
  quota_per_unit: '500000',
  referral_enabled: true,
  agent_enabled: true,
  referral_delay_days: 3,
  agent_delay_days: 2,
  path: [{ user_id: 8, level_id: 1, rate_bps: 1000, active: true }],
  referral_rewards: [
    { user_id: 8, level: 1, rate: 10, base_quota: 500_000, quota: 50_000 },
  ],
  agent_commissions: [
    {
      id: 0,
      top_up_id: 125,
      trade_no: 'BACKFILL-125',
      user_id: 8,
      invitee_id: 42,
      paid_cents: 10_000,
      rate_bps: 1000,
      covered_rate_bps: 0,
      referral_deduction_cents: 0,
      amount_cents: 1000,
      status: 'pending',
      created_at: 0,
      available_at: 0,
      settled_at: 0,
      path_snapshot: '[]',
    },
  ],
  eligible: true,
  blocked_reason: '',
  preview_hash: 'a'.repeat(64),
  backfill: null,
}

const historyRecord = {
  id: 1,
  top_up_id: previewSnapshot.top_up_id,
  trade_no: previewSnapshot.trade_no,
  actor_id: 7,
  reason: 'Approved historical correction',
  created_at: 1_700_000_100,
}

let client: QueryClient
let backfillPreview: CommissionBackfillPreview
beforeEach(() => {
  vi.stubGlobal('crypto', webcrypto)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  backfillPreview = previewSnapshot
  useAuthStore
    .getState()
    .auth.setUser({ id: 7, username: 'finance', role: 10, quota: 0 })
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/agent/admin/commission-backfills/history') {
      return {
        data: { success: true, data: { items: [historyRecord], total: 1 } },
      }
    }
    if (url === '/api/agent/admin/commission-backfills') {
      const params = config as { params?: { trade_no?: string } } | undefined
      return {
        data: {
          success: true,
          data: {
            ...backfillPreview,
            trade_no: params?.params?.trade_no ?? backfillPreview.trade_no,
          },
        },
      }
    }
    return {
      data: {
        success: true,
        data: {
          scope: 'agent.finance',
          methods: [{ method: 'password', available: true }],
          oauth_providers: [],
          password_encryption_enabled: false,
        },
      },
    }
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        scope: 'agent.finance',
        method: 'password',
        proof_token: 'backfill-proof',
        expires_at: 4_000_000_000,
      },
    },
  })
  vi.spyOn(api, 'request').mockResolvedValue({
    data: { success: true, data: null },
  })
})

afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
  vi.unstubAllGlobals()
})

function renderPanel() {
  return render(
    <QueryClientProvider client={client}>
      <CommissionBackfillPanel />
    </QueryClientProvider>
  )
}

it('shows subscription commissions without referral rewards', async () => {
  backfillPreview = {
    ...previewSnapshot,
    order_type: 'subscription',
    base_quota: 0,
    base_source: '',
    referral_rewards: [],
  }
  const user = userEvent.setup()
  renderPanel()
  await screen.findByRole('table')
  await user.type(
    screen.getByLabelText('Trade number'),
    previewSnapshot.trade_no
  )
  await user.click(screen.getByRole('button', { name: 'Preview backfill' }))

  const preview = await screen.findByRole('region', {
    name: 'Commission preview',
  })
  expect(within(preview).getByText('Order type')).toBeVisible()
  expect(within(preview).getByText('Subscription order')).toBeVisible()
  expect(
    within(preview).queryByText('Referral rewards (API invitation balance)')
  ).not.toBeInTheDocument()
  expect(
    within(preview).getByRole('heading', { name: 'Agent cash commissions' })
  ).toBeVisible()
})

it('does not allow confirmation before a successful preview', async () => {
  const user = userEvent.setup()
  renderPanel()
  await screen.findByRole('table')
  await user.type(
    screen.getByLabelText('Trade number'),
    previewSnapshot.trade_no
  )
  await user.type(
    screen.getByLabelText('Backfill reason'),
    'Correct missed rewards'
  )

  expect(
    screen.getByRole('button', { name: 'Backfill commissions' })
  ).toBeDisabled()
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalledWith(
    '/api/agent/admin/commission-backfills',
    expect.anything()
  )
})

it('invalidates the displayed preview as soon as the order number changes', async () => {
  const user = userEvent.setup()
  renderPanel()
  await screen.findByRole('table')
  const tradeInput = screen.getByLabelText('Trade number')
  await user.type(tradeInput, previewSnapshot.trade_no)
  await user.click(screen.getByRole('button', { name: 'Preview backfill' }))
  expect(
    await screen.findByRole('region', { name: 'Commission preview' })
  ).toBeVisible()

  await user.clear(tradeInput)
  await user.type(tradeInput, 'ANOTHER-ORDER')

  expect(
    screen.queryByRole('region', { name: 'Commission preview' })
  ).not.toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Backfill commissions' })
  ).toBeDisabled()
})

it('shows an already backfilled order as read-only when opened from history', async () => {
  backfillPreview = {
    ...previewSnapshot,
    eligible: false,
    blocked_reason: 'already_backfilled',
    preview_hash: '',
    backfill: { ...historyRecord },
  }
  const user = userEvent.setup()
  renderPanel()
  await user.click(
    await screen.findByRole('button', { name: historyRecord.trade_no })
  )

  expect(await screen.findByText('Already backfilled')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Backfill commissions' })
  ).toBeDisabled()
  expect(screen.getByLabelText('Backfill reason')).toBeDisabled()
})

it('binds the confirmed request and financial verification to the preview hash', async () => {
  const user = userEvent.setup()
  renderPanel()
  await screen.findByRole('table')
  await user.type(
    screen.getByLabelText('Trade number'),
    previewSnapshot.trade_no
  )
  await user.click(screen.getByRole('button', { name: 'Preview backfill' }))
  await screen.findByRole('region', { name: 'Commission preview' })
  await user.type(
    screen.getByLabelText('Backfill reason'),
    'Correct missed rewards'
  )
  await user.click(screen.getByRole('button', { name: 'Backfill commissions' }))
  const confirmation = await screen.findByRole('alertdialog')
  await user.click(
    within(confirmation).getByRole('button', { name: 'Continue' })
  )
  await user.type(
    await screen.findByLabelText('Password', { selector: 'input' }),
    'test-password'
  )
  await user.click(screen.getByRole('button', { name: 'Verify' }))

  await waitFor(() => expect(api.request).toHaveBeenCalledOnce())
  const payload = {
    trade_no: previewSnapshot.trade_no,
    preview_hash: previewSnapshot.preview_hash,
    reason: 'Correct missed rewards',
  }
  expect(api.request).toHaveBeenCalledWith(
    expect.objectContaining({
      method: 'POST',
      url: '/api/agent/admin/commission-backfills',
      data: JSON.stringify(payload),
    })
  )
  const verification = vi
    .mocked(api.post)
    .mock.calls.find(([url]) => url === '/api/verify')
  expect(verification?.[1]).toMatchObject({
    scope: 'agent.finance',
    context: {
      method: 'POST',
      path: '/api/agent/admin/commission-backfills',
      body_hash: createHash('sha256')
        .update(JSON.stringify(payload), 'utf8')
        .digest('hex'),
    },
  })
  expect(
    screen.queryByRole('region', { name: 'Commission preview' })
  ).not.toBeInTheDocument()
})

it('invalidates the preview after a failed backfill confirmation', async () => {
  vi.mocked(api.request).mockRejectedValueOnce(new Error('Backfill rejected'))
  const user = userEvent.setup()
  renderPanel()
  await screen.findByRole('table')
  await user.type(
    screen.getByLabelText('Trade number'),
    previewSnapshot.trade_no
  )
  await user.click(screen.getByRole('button', { name: 'Preview backfill' }))
  await screen.findByRole('region', { name: 'Commission preview' })
  await user.type(
    screen.getByLabelText('Backfill reason'),
    'Correct missed rewards'
  )
  await user.click(screen.getByRole('button', { name: 'Backfill commissions' }))
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', {
      name: 'Continue',
    })
  )
  await user.type(
    await screen.findByLabelText('Password', { selector: 'input' }),
    'test-password'
  )
  await user.click(screen.getByRole('button', { name: 'Verify' }))

  await waitFor(() =>
    expect(
      screen.queryByRole('region', { name: 'Commission preview' })
    ).not.toBeInTheDocument()
  )
  expect(
    screen.getByRole('button', { name: 'Backfill commissions' })
  ).toBeDisabled()
})
