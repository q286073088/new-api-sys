import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ComponentProps, ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import type { AffinityBinding, AffinityRequestFilter } from '../api'
import { CacheStatsDialog } from '../cache-stats-dialog'

const { apiGet, apiPatch, apiDelete, toastSuccess, toastError } = vi.hoisted(
  () => ({
    apiGet: vi.fn(),
    apiPatch: vi.fn(),
    apiDelete: vi.fn(),
    toastSuccess: vi.fn(),
    toastError: vi.fn(),
  })
)

vi.mock('@/lib/api', () => ({
  api: { get: apiGet, patch: apiPatch, delete: apiDelete },
}))

vi.mock('sonner', () => ({
  toast: { success: toastSuccess, error: toastError },
}))

const bindingPath = '/api/option/channel_affinity_cache/binding'
const fingerprintA = 'a'.repeat(64)
const fingerprintB = 'b'.repeat(64)
const requestFilters: AffinityRequestFilter[] = [
  { kind: 'request_path', request_path: '/v1/responses' },
  { kind: 'non_streaming' },
]
const baseTarget = {
  rule_name: 'session-rule',
  using_group: 'default',
  key_hint: '',
  key_fp: 'abcd1234',
  model: 'gpt-5',
  selected_group: 'default',
  request_path: '/v1/responses',
  request_filters: requestFilters,
}
const bindingA: AffinityBinding = {
  channel_id: 10,
  channel_name: 'Current A',
  channel_status: 1,
  revision: 3,
  manual: false,
  channels: [
    { id: 10, name: 'Current A', status: 1 },
    { id: 11, name: 'Fast', status: 1 },
  ],
}
const bindingB: AffinityBinding = {
  channel_id: 20,
  channel_name: 'Current B',
  channel_status: 1,
  revision: 41,
  manual: false,
  channels: [
    { id: 20, name: 'Current B', status: 1 },
    { id: 21, name: 'Other B', status: 1 },
  ],
}

type Target = ComponentProps<typeof CacheStatsDialog>['target']
let client: QueryClient

function renderDialog(target: Target) {
  const result = render(
    <CacheStatsDialog open onOpenChange={() => {}} target={target} />,
    {
      wrapper: (props: { children: ReactNode }) => (
        <QueryClientProvider client={client}>
          {props.children}
        </QueryClientProvider>
      ),
    }
  )
  return {
    ...result,
    rerenderTarget: (next: Target, open = true) =>
      result.rerender(
        <CacheStatsDialog open={open} onOpenChange={() => {}} target={next} />
      ),
  }
}

describe('channel affinity cache stats dialog', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    client = new QueryClient({
      defaultOptions: {
        queries: { retry: false, gcTime: Infinity },
        mutations: { retry: false },
      },
    })
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: ROLE.SUPER_ADMIN,
    })
    apiGet.mockImplementation(async (url, config) => {
      let data = {}
      if (url === bindingPath) {
        data = config.params.cache_key_fp === fingerprintB ? bindingB : bindingA
      }
      return { data: { success: true, data } }
    })
    apiPatch.mockResolvedValue({
      data: { success: true, data: { channel_id: 11 } },
    })
    apiDelete.mockResolvedValue({
      data: { success: true, data: { deleted: true } },
    })
  })

  afterEach(() => {
    cleanup()
    client.clear()
    useAuthStore.getState().auth.setUser(null)
  })

  test('an old clear response cannot erase the binding of a newly opened target', async () => {
    const user = userEvent.setup()
    let resolveClear!: (value: unknown) => void
    apiDelete.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveClear = resolve
      })
    )
    const view = renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    expect(await screen.findByText('Current A (#10)')).toBeVisible()
    await user.click(
      screen.getByRole('button', { name: 'Clear Session Binding' })
    )
    await user.click(screen.getByRole('button', { name: 'Clear binding' }))
    expect(apiDelete).toHaveBeenCalledWith(
      '/api/option/channel_affinity_cache',
      {
        params: { cache_key_fp: fingerprintA },
      }
    )

    view.rerenderTarget({ ...baseTarget, cache_key_fp: fingerprintB })
    expect(await screen.findByText('Current B (#20)')).toBeVisible()
    await act(async () => {
      resolveClear({ data: { success: true, data: { deleted: true } } })
    })
    expect(screen.getByText('Current B (#20)')).toBeVisible()
    expect(
      screen.queryByText('No channel is currently bound')
    ).not.toBeInTheDocument()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  test('serializes routing filters and refetches the authoritative revision after switching', async () => {
    const user = userEvent.setup()
    let current = bindingA
    apiGet.mockImplementation(async (url) => ({
      data: { success: true, data: url === bindingPath ? current : {} },
    }))
    apiPatch.mockImplementationOnce(async () => {
      current = {
        ...bindingA,
        channel_id: 11,
        channel_name: 'Fast',
        revision: 47,
        manual: true,
      }
      return { data: { success: true, data: { channel_id: 11 } } }
    })
    renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    expect(await screen.findByText('Current A (#10)')).toBeVisible()
    expect(apiGet).toHaveBeenCalledWith(bindingPath, {
      params: {
        cache_key_fp: fingerprintA,
        model: 'gpt-5',
        group: 'default',
        request_path: '/v1/responses',
        rule_name: 'session-rule',
        request_filters:
          '[{"kind":"request_path","request_path":"/v1/responses"},{"kind":"non_streaming"}]',
      },
      disableDuplicate: true,
    })
    await user.click(
      screen.getByRole('combobox', { name: 'Switch bound channel' })
    )
    await user.click(await screen.findByRole('option', { name: 'Fast (#11)' }))
    await user.click(screen.getByRole('button', { name: 'Switch channel' }))
    expect(await screen.findByText('Fast (#11)')).toBeVisible()
    expect(apiPatch).toHaveBeenCalledWith(bindingPath, {
      cache_key_fp: fingerprintA,
      model: 'gpt-5',
      group: 'default',
      request_path: '/v1/responses',
      rule_name: 'session-rule',
      request_filters: requestFilters,
      channel_id: 11,
      expected_revision: 3,
    })
    expect(toastSuccess).toHaveBeenCalledWith('Session binding updated')
    await user.click(
      screen.getByRole('combobox', { name: 'Switch bound channel' })
    )
    await user.click(
      await screen.findByRole('option', { name: 'Current A (#10)' })
    )
    await user.click(screen.getByRole('button', { name: 'Switch channel' }))
    expect(apiPatch).toHaveBeenLastCalledWith(
      bindingPath,
      expect.objectContaining({
        channel_id: 10,
        expected_revision: 47,
      })
    )
  })

  test.each(['http', 'business'])(
    'refreshes a %s conflict before allowing another switch',
    async (failure) => {
      const user = userEvent.setup()
      let current = bindingA
      apiGet.mockImplementation(async (url) => ({
        data: { success: true, data: url === bindingPath ? current : {} },
      }))
      apiPatch.mockImplementationOnce(async () => {
        current = { ...bindingA, revision: 83 }
        if (failure === 'http') {
          throw { response: { status: 409, data: { message: 'Conflict' } } }
        }
        return { data: { success: false, message: 'Conflict' } }
      })
      renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
      await screen.findByText('Current A (#10)')
      await user.click(
        screen.getByRole('combobox', { name: 'Switch bound channel' })
      )
      await user.click(
        await screen.findByRole('option', { name: 'Fast (#11)' })
      )
      await user.click(screen.getByRole('button', { name: 'Switch channel' }))
      await waitFor(() => expect(toastError).toHaveBeenCalledWith('Conflict'))
      expect(screen.getByText('Current A (#10)')).toBeVisible()
      expect(toastSuccess).not.toHaveBeenCalled()
      await waitFor(() =>
        expect(
          screen.getByRole('combobox', { name: 'Switch bound channel' })
        ).toBeEnabled()
      )
      await user.click(
        screen.getByRole('combobox', { name: 'Switch bound channel' })
      )
      await user.click(
        await screen.findByRole('option', { name: 'Fast (#11)' })
      )
      await user.click(screen.getByRole('button', { name: 'Switch channel' }))
      expect(apiPatch).toHaveBeenLastCalledWith(
        bindingPath,
        expect.objectContaining({ expected_revision: 83 })
      )
    }
  )

  test.each(['http', 'business'])(
    'shows a failed %s binding read without treating it as an absent binding',
    async (failure) => {
      apiGet.mockImplementation(async (url) => {
        if (url !== bindingPath) {
          return { data: { success: true, data: { total: 5, hit: 2 } } }
        }
        if (failure === 'http') throw new Error('Offline')
        return { data: { success: false, message: 'Offline' } }
      })
      renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
      expect(await screen.findByText('Request failed')).toBeVisible()
      expect(screen.getByText('2/5 (40.00%)')).toBeVisible()
      expect(
        screen.queryByText('No channel is currently bound')
      ).not.toBeInTheDocument()
      expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
      expect(apiPatch).not.toHaveBeenCalled()
    }
  )

  test('keeps the current binding and confirmation after a failed clear', async () => {
    const user = userEvent.setup()
    apiDelete.mockResolvedValueOnce({
      data: { success: false, message: 'Request failed' },
    })
    renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    await screen.findByText('Current A (#10)')
    await user.click(
      screen.getByRole('button', { name: 'Clear Session Binding' })
    )
    await user.click(screen.getByRole('button', { name: 'Clear binding' }))
    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith('Request failed')
    )
    expect(screen.getByRole('alertdialog')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByText('Current A (#10)')).toBeVisible()
    expect(toastSuccess).not.toHaveBeenCalled()
  })

  test('refetches an absent binding after a successful clear', async () => {
    const user = userEvent.setup()
    let cleared = false
    apiGet.mockImplementation(async (url) => {
      if (url !== bindingPath) return { data: { success: true, data: {} } }
      return { data: { success: true, data: cleared ? null : bindingA } }
    })
    apiDelete.mockImplementationOnce(async () => {
      cleared = true
      return { data: { success: true, data: { deleted: true } } }
    })
    renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    await screen.findByText('Current A (#10)')
    await user.click(
      screen.getByRole('button', { name: 'Clear Session Binding' })
    )
    await user.click(screen.getByRole('button', { name: 'Clear binding' }))
    expect(
      await screen.findByText('No channel is currently bound')
    ).toBeVisible()
    expect(screen.queryByText('Current A (#10)')).not.toBeInTheDocument()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(toastSuccess).toHaveBeenCalledWith('Session binding cleared')
  })

  test.each([ROLE.ADMIN, ROLE.USER])(
    'does not query or expose binding controls for role %s',
    async (role) => {
      useAuthStore
        .getState()
        .auth.setUser({ id: 2, username: 'not-root', role })
      renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
      await waitFor(() =>
        expect(screen.queryByText('Loading...')).not.toBeInTheDocument()
      )
      expect(apiGet).not.toHaveBeenCalledWith(bindingPath, expect.anything())
      expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
      expect(
        screen.queryByRole('button', { name: 'Clear Session Binding' })
      ).not.toBeInTheDocument()
      expect(apiPatch).not.toHaveBeenCalled()
      expect(apiDelete).not.toHaveBeenCalled()
    }
  )

  test('a late read for A cannot overwrite the binding of B', async () => {
    let resolveRead!: (value: unknown) => void
    apiGet.mockImplementation((url, config) => {
      if (url === bindingPath && config.params.cache_key_fp === fingerprintA) {
        return new Promise((resolve) => {
          resolveRead = resolve
        })
      }
      return Promise.resolve({
        data: { success: true, data: url === bindingPath ? bindingB : {} },
      })
    })
    const view = renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    await waitFor(() =>
      expect(apiGet).toHaveBeenCalledWith(bindingPath, expect.anything())
    )
    view.rerenderTarget({ ...baseTarget, cache_key_fp: fingerprintB })
    expect(await screen.findByText('Current B (#20)')).toBeVisible()
    await act(async () => {
      resolveRead({ data: { success: true, data: bindingA } })
    })
    expect(screen.getByText('Current B (#20)')).toBeVisible()
    expect(screen.queryByText('Current A (#10)')).not.toBeInTheDocument()
  })

  test('a late switch for A cannot reset or disable the selection of B', async () => {
    const user = userEvent.setup()
    let resolveSwitch!: (value: unknown) => void
    apiPatch.mockReturnValueOnce(
      new Promise((resolve) => {
        resolveSwitch = resolve
      })
    )
    const view = renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    await screen.findByText('Current A (#10)')
    await user.click(
      screen.getByRole('combobox', { name: 'Switch bound channel' })
    )
    await user.click(await screen.findByRole('option', { name: 'Fast (#11)' }))
    await user.click(screen.getByRole('button', { name: 'Switch channel' }))
    view.rerenderTarget({ ...baseTarget, cache_key_fp: fingerprintB })
    expect(await screen.findByText('Current B (#20)')).toBeVisible()
    await user.click(
      screen.getByRole('combobox', { name: 'Switch bound channel' })
    )
    await user.click(
      await screen.findByRole('option', { name: 'Other B (#21)' })
    )
    await act(async () => {
      resolveSwitch({ data: { success: true, data: { channel_id: 11 } } })
    })
    expect(screen.getByText('Current B (#20)')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Switch channel' })).toBeEnabled()
    await user.click(screen.getByRole('button', { name: 'Switch channel' }))
    expect(apiPatch).toHaveBeenLastCalledWith(
      bindingPath,
      expect.objectContaining({
        cache_key_fp: fingerprintB,
        channel_id: 21,
        expected_revision: 41,
      })
    )
  })

  test('keeps current channel information independent of incompatible candidates', async () => {
    const user = userEvent.setup()
    apiGet.mockImplementation(async (url) => ({
      data: {
        success: true,
        data:
          url === bindingPath
            ? {
                ...bindingA,
                channel_status: 2,
                channels: [
                  { id: 12, name: 'Disabled', status: 2 },
                  { id: 11, name: 'Fast', status: 1 },
                ],
              }
            : {},
      },
    }))
    renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    expect(await screen.findByText('Current A (#10)')).toBeVisible()
    await user.click(
      screen.getByRole('combobox', { name: 'Switch bound channel' })
    )
    const incompatible = await screen.findByRole('option', {
      name: 'Disabled (#12)',
    })
    expect(incompatible).toHaveAttribute('aria-disabled', 'true')
    await user.click(incompatible)
    await user.keyboard('{Escape}')
    expect(apiPatch).not.toHaveBeenCalled()
    expect(
      screen.getByRole('button', { name: 'Switch channel' })
    ).toBeDisabled()
    expect(screen.getByText('Current A (#10)')).toBeVisible()
  })

  test.each([
    '/v1/responses',
    '/v1/videos',
    '/v1beta/models/gemini:generateContent',
  ])(
    'keeps legacy %s bindings read-only without inventing missing filters',
    async (requestPath) => {
      renderDialog({
        ...baseTarget,
        cache_key_fp: fingerprintA,
        request_path: requestPath,
        request_filters: undefined,
      })
      expect(await screen.findByText('Current A (#10)')).toBeVisible()
      expect(screen.getByText('No data available')).toBeVisible()
      expect(
        screen.getByRole('combobox', { name: 'Switch bound channel' })
      ).toBeDisabled()
      expect(
        screen.getByRole('button', { name: 'Switch channel' })
      ).toBeDisabled()
      expect(apiGet).toHaveBeenCalledWith(
        bindingPath,
        expect.objectContaining({
          params: expect.objectContaining({
            request_path: requestPath,
            request_filters: undefined,
          }),
        })
      )
      expect(apiPatch).not.toHaveBeenCalled()
    }
  )

  test('does not reuse binding data across rules and recorded routing filters for the same fingerprint', async () => {
    apiGet.mockImplementation(async (url, config) => {
      let data = {}
      if (url === bindingPath) {
        data = config.params.rule_name === 'task-rule' ? bindingB : bindingA
      }
      return { data: { success: true, data } }
    })
    const view = renderDialog({ ...baseTarget, cache_key_fp: fingerprintA })
    await screen.findByText('Current A (#10)')
    const filters: AffinityRequestFilter[] = [
      { kind: 'request_path', request_path: '/v1/videos' },
      {
        kind: 'task_plugin_identity',
        task_plugin_key: 'video',
        task_plugin_keys: ['video'],
        task_plugin_channel_types: [1, 2],
      },
      { kind: 'node_channel_excluded' },
    ]
    view.rerenderTarget({
      ...baseTarget,
      cache_key_fp: fingerprintA,
      rule_name: 'task-rule',
      request_path: '/v1/videos',
      request_filters: filters,
    })
    expect(await screen.findByText('Current B (#20)')).toBeVisible()
    expect(screen.queryByText('Current A (#10)')).not.toBeInTheDocument()
    expect(apiGet).toHaveBeenCalledWith(
      bindingPath,
      expect.objectContaining({
        params: expect.objectContaining({
          rule_name: 'task-rule',
          request_path: '/v1/videos',
          request_filters: JSON.stringify(filters),
        }),
      })
    )
  })

  test('does not offer clearing for a log without the new cache fingerprint', async () => {
    renderDialog(baseTarget)
    await waitFor(() =>
      expect(screen.queryByText('Loading...')).not.toBeInTheDocument()
    )
    expect(
      screen.queryByRole('button', { name: 'Clear Session Binding' })
    ).not.toBeInTheDocument()
    expect(apiGet).not.toHaveBeenCalledWith(bindingPath, expect.anything())
  })
})
