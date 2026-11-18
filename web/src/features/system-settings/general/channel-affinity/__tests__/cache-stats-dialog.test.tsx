import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, test, vi } from 'vitest'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { CacheStatsDialog } from '../cache-stats-dialog'

const {
  clearAffinityBinding,
  getAffinityBinding,
  getAffinityUsageCache,
  updateAffinityBinding,
  toastSuccess,
} = vi.hoisted(() => ({
  clearAffinityBinding: vi.fn(),
  getAffinityBinding: vi.fn(),
  getAffinityUsageCache: vi.fn(),
  updateAffinityBinding: vi.fn(),
  toastSuccess: vi.fn(),
}))

vi.mock('../api', () => ({
  clearAffinityBinding,
  getAffinityBinding,
  getAffinityUsageCache,
  updateAffinityBinding,
}))

vi.mock('sonner', () => ({
  toast: { success: toastSuccess },
}))

const baseTarget = {
  rule_name: 'session-rule',
  using_group: 'default',
  key_hint: '',
  key_fp: 'abcd1234',
  model: 'gpt-5',
  selected_group: 'default',
  request_path: '/v1/responses',
}

describe('channel affinity cache stats dialog', () => {
  beforeEach(() => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: ROLE.SUPER_ADMIN,
    })
    getAffinityBinding.mockResolvedValue({ success: true, data: null })
    updateAffinityBinding.mockResolvedValue({
      success: true,
      data: { channel_id: 11 },
    })
    getAffinityUsageCache.mockResolvedValue({ success: true, data: {} })
    clearAffinityBinding.mockResolvedValue({
      success: true,
      data: { deleted: true },
    })
  })

  test('does not offer clearing for a log without the new cache fingerprint', async () => {
    render(
      <CacheStatsDialog open onOpenChange={() => {}} target={baseTarget} />
    )

    await waitFor(() =>
      expect(screen.queryByText('Loading...')).not.toBeInTheDocument()
    )
    expect(
      screen.queryByRole('button', { name: 'Clear Session Binding' })
    ).not.toBeInTheDocument()
  })

  test('shows the current binding and switches only this cache entry', async () => {
    const user = userEvent.setup()
    getAffinityBinding.mockResolvedValue({
      success: true,
      data: {
        channel_id: 10,
        channel_name: 'Current',
        channel_status: 1,
        revision: 3,
        manual: false,
        channels: [
          { id: 10, name: 'Current', status: 1 },
          { id: 11, name: 'Fast', status: 1 },
        ],
      },
    })
    render(
      <CacheStatsDialog
        open
        onOpenChange={() => {}}
        target={{ ...baseTarget, cache_key_fp: 'a'.repeat(64) }}
      />
    )

    expect(await screen.findByText('Current (#10)')).toBeVisible()
    await user.click(
      screen.getByRole('combobox', { name: 'Switch bound channel' })
    )
    await user.click(await screen.findByRole('option', { name: 'Fast (#11)' }))
    await user.click(screen.getByRole('button', { name: 'Switch channel' }))

    await waitFor(() =>
      expect(updateAffinityBinding).toHaveBeenCalledWith({
        cache_key_fp: 'a'.repeat(64),
        channel_id: 11,
        expected_revision: 3,
        model: 'gpt-5',
        group: 'default',
        request_path: '/v1/responses',
      })
    )
    expect(await screen.findByText('Fast (#11)')).toBeVisible()
    expect(toastSuccess).toHaveBeenCalledWith('Session binding updated')
  })

  test('confirms and clears the binding identified by a new log', async () => {
    const user = userEvent.setup()
    render(
      <CacheStatsDialog
        open
        onOpenChange={() => {}}
        target={{ ...baseTarget, cache_key_fp: 'a'.repeat(64) }}
      />
    )

    await user.click(
      await screen.findByRole('button', { name: 'Clear Session Binding' })
    )
    await user.click(screen.getByRole('button', { name: 'Clear binding' }))

    await waitFor(() =>
      expect(clearAffinityBinding).toHaveBeenCalledWith('a'.repeat(64))
    )
    expect(toastSuccess).toHaveBeenCalledWith('Session binding cleared')
  })
})
