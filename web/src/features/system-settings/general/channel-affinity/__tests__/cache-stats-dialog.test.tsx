import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, test, vi } from 'vitest'

import { CacheStatsDialog } from '../cache-stats-dialog'

const { clearAffinityBinding, getAffinityUsageCache, toastSuccess } =
  vi.hoisted(() => ({
    clearAffinityBinding: vi.fn(),
    getAffinityUsageCache: vi.fn(),
    toastSuccess: vi.fn(),
  }))

vi.mock('../api', () => ({
  clearAffinityBinding,
  getAffinityUsageCache,
}))

vi.mock('sonner', () => ({
  toast: { success: toastSuccess },
}))

const baseTarget = {
  rule_name: 'session-rule',
  using_group: 'default',
  key_hint: '',
  key_fp: 'abcd1234',
}

describe('channel affinity cache stats dialog', () => {
  beforeEach(() => {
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
