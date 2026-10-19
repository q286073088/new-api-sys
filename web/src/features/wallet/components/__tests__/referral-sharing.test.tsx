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
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { AffiliateRewardsCard } from '../affiliate-rewards-card'
import { ReferralShareCard, ReferralShareLink } from '../referral-share-card'

let client: QueryClient
beforeEach(() => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'owner', role: 1 })
})
afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
})

it('previews and copies the URL-encoded trimmed channel using the shared copy button', async () => {
  const user = userEvent.setup()
  render(<ReferralShareLink affiliateCode='owner+code' />)
  await user.type(
    screen.getByRole('textbox', { name: 'Invite channel (optional)' }),
    '  中文 & 合作  '
  )
  const preview = screen.getByRole('textbox', {
    name: 'Referral link',
  }) as HTMLInputElement
  const url = new URL(preview.value)
  expect(url.pathname).toBe('/sign-up')
  expect(url.searchParams.get('aff')).toBe('owner+code')
  expect(url.searchParams.get('source')).toBe('中文 & 合作')
  expect(preview.value).toContain('%E4%B8%AD%E6%96%87')
  await user.click(screen.getByRole('button', { name: 'Copy referral link' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Copied' })).toBeVisible()
  )
  expect(await navigator.clipboard.readText()).toBe(preview.value)
  await user.clear(
    screen.getByRole('textbox', { name: 'Invite channel (optional)' })
  )
  expect(new URL(preview.value).searchParams.has('source')).toBe(false)
})

it('counts Unicode characters, rejects overlong channels and control characters, and never copies invalid links', async () => {
  const user = userEvent.setup()
  render(<ReferralShareLink affiliateCode='owner' />)
  const input = screen.getByRole('textbox', {
    name: 'Invite channel (optional)',
  })
  await user.click(input)
  await user.paste('😀'.repeat(64))
  expect(input).toHaveAttribute('aria-invalid', 'false')
  expect(
    screen.getByRole('button', { name: 'Copy referral link' })
  ).toBeVisible()
  await user.paste('😀')
  expect(input).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByRole('alert')).toHaveTextContent(
    'Use at most 64 characters and no control characters.'
  )
  expect(
    screen.queryByRole('button', { name: 'Copy referral link' })
  ).not.toBeInTheDocument()
  expect(screen.getByRole('textbox', { name: 'Referral link' })).toHaveValue('')
  await user.clear(input)
  await user.paste('bad\u0000source')
  expect(input).toHaveAttribute('aria-invalid', 'true')
})

it('does not show or copy the previous account link while the new account is loading', async () => {
  let finishSecond!: (result: unknown) => void
  const second = new Promise((resolve) => {
    finishSecond = resolve
  })
  const post = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({ data: { success: true, data: 'first-code' } })
    .mockReturnValueOnce(second as ReturnType<typeof api.get>)
  render(
    <QueryClientProvider client={client}>
      <ReferralShareCard />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(
      (
        screen.getByRole('textbox', {
          name: 'Referral link',
        }) as HTMLInputElement
      ).value
    ).toContain('aff=first-code')
  )
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 2, username: 'second', role: 1 })
  )
  expect(screen.queryByDisplayValue(/first-code/)).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Copy referral link' })
  ).not.toBeInTheDocument()
  await act(async () =>
    finishSecond({ data: { success: true, data: 'second-code' } })
  )
  await waitFor(() =>
    expect(
      (
        screen.getByRole('textbox', {
          name: 'Referral link',
        }) as HTMLInputElement
      ).value
    ).toContain('aff=second-code')
  )
  expect(post).toHaveBeenCalledWith(
    '/api/user/aff',
    expect.objectContaining({
      disableDuplicate: true,
      signal: expect.any(AbortSignal),
    })
  )
})

it('ignores an old account response that arrives after the active account response', async () => {
  let finishFirst!: (result: unknown) => void
  const first = new Promise((resolve) => {
    finishFirst = resolve
  })
  vi.spyOn(api, 'get')
    .mockReturnValueOnce(first as ReturnType<typeof api.get>)
    .mockResolvedValueOnce({ data: { success: true, data: 'second-code' } })
  render(
    <QueryClientProvider client={client}>
      <ReferralShareCard />
    </QueryClientProvider>
  )
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 2, username: 'second', role: 1 })
  )
  await waitFor(() =>
    expect(
      (
        screen.getByRole('textbox', {
          name: 'Referral link',
        }) as HTMLInputElement
      ).value
    ).toContain('aff=second-code')
  )
  await act(async () =>
    finishFirst({ data: { success: true, data: 'first-code' } })
  )
  expect(
    (screen.getByRole('textbox', { name: 'Referral link' }) as HTMLInputElement)
      .value
  ).toContain('aff=second-code')
})

it('reuses channel sharing in the wallet without removing the balance transfer action', async () => {
  const user = userEvent.setup()
  const transfer = vi.fn()
  render(
    <AffiliateRewardsCard
      user={null}
      affiliateCode='owner'
      onTransfer={transfer}
      onViewDetails={() => undefined}
      summary={{
        direct_count: 1,
        team_count: 0,
        available_quota: 10,
        pending_quota: 0,
        total_earned: 10,
      }}
    />
  )
  await user.type(
    screen.getByRole('textbox', { name: 'Invite channel (optional)' }),
    'partner'
  )
  expect(
    (screen.getByRole('textbox', { name: 'Referral link' }) as HTMLInputElement)
      .value
  ).toContain('source=partner')
  await user.click(screen.getByRole('button', { name: 'Transfer to Balance' }))
  expect(transfer).toHaveBeenCalledOnce()
})

it('shows a retryable share failure and never copies an absent affiliate code', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'get')
    .mockResolvedValueOnce({ data: { success: false, message: 'Unavailable' } })
    .mockResolvedValueOnce({ data: { success: true, data: 'owner' } })
  render(
    <QueryClientProvider client={client}>
      <ReferralShareCard />
    </QueryClientProvider>
  )
  const retry = await screen.findByRole('button', { name: 'Retry' })
  expect(
    screen.queryByRole('button', { name: 'Copy referral link' })
  ).not.toBeInTheDocument()
  await user.click(retry)
  expect(
    await screen.findByRole('button', { name: 'Copy referral link' })
  ).toBeVisible()
})
