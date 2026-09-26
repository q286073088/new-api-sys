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
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import {
  channelPolicySyncState,
  isValidNodeName,
  parseNodeChannelPolicies,
} from '@/features/system-info/channel-policy'
import { ChannelPolicyReport } from '@/features/system-info/components/channel-policy-report'
import { SystemInstancesPanel } from '@/features/system-info/components/system-instances-panel'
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
let instances: SystemInstance[]
let clients: QueryClient[] = []

function renderSettings(policies = '{}', addresses = [address]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  const view = render(
    <QueryClientProvider client={client}>
      <ApiInfoSection
        enabled
        data={JSON.stringify(addresses)}
        nodeChannelPolicies={policies}
      />
    </QueryClientProvider>
  )
  return { ...view, client }
}

beforeEach(() => {
  instances = [
    {
      node_name: 'cn-1',
      status: 'online',
      stale_after_seconds: 90,
      last_seen_at: now,
      started_at: now - 100,
      info: {
        channel_policy: { source: 'environment', excluded_channel_ids: [12] },
      },
    },
  ]
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/system-info/instances') {
      return { data: { success: true, data: instances } }
    }
    if (url === '/api/channel') {
      return {
        data: {
          success: true,
          data: {
            items: [
              { id: 12, name: 'Primary provider' },
              { id: 34, name: 'Backup provider' },
            ],
            total: 2,
          },
        },
      }
    }
    throw new Error(`Unexpected GET: ${url}`)
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

afterEach(() => {
  cleanup()
  for (const client of clients) client.clear()
  clients = []
  vi.restoreAllMocks()
})

it('saves an explicit empty override, waits for a fresh heartbeat, and deletes the key to restore environment fallback', async () => {
  const user = userEvent.setup()
  const { client } = renderSettings()
  const toggle = await screen.findByRole('switch', {
    name: 'Override environment exclusions',
  })
  expect(toggle).not.toBeChecked()
  await user.click(toggle)
  await screen.findByRole('combobox', { name: 'Excluded channels' })
  await user.click(screen.getByRole('button', { name: 'Save node policies' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith('/api/option/', {
      key: 'NodeChannelPolicies',
      value: '{"cn-1":[]}',
    })
  )
  expect(
    screen.getByText('Waiting for node synchronization')
  ).toBeInTheDocument()
  instances = [
    {
      ...instances[0],
      last_seen_at: now + 1,
      info: { channel_policy: { source: 'admin', excluded_channel_ids: [] } },
    },
  ]
  await act(async () => {
    await client.invalidateQueries({ queryKey: ['system-info', 'instances'] })
  })
  expect(
    await screen.findByText('Reported policy matches saved settings')
  ).toBeInTheDocument()
  await user.click(toggle)
  await user.click(screen.getByRole('button', { name: 'Save node policies' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: 'NodeChannelPolicies',
      value: '{}',
    })
  )
  expect(
    screen.getByText('Waiting for node synchronization')
  ).toBeInTheDocument()
  instances = [
    {
      ...instances[0],
      last_seen_at: now + 2,
      info: {
        channel_policy: { source: 'environment', excluded_channel_ids: [12] },
      },
    },
  ]
  await act(async () => {
    await client.invalidateQueries({ queryKey: ['system-info', 'instances'] })
  })
  expect(
    await screen.findByText('Reported policy matches saved settings')
  ).toBeInTheDocument()
})

it.each(['constructor', 'toString', '__proto__'])(
  'handles %s as an ordinary node key, never as an inherited override',
  async (node) => {
    instances = [{ ...instances[0], node_name: node }]
    const user = userEvent.setup()
    renderSettings('{}', [])
    const toggle = await screen.findByRole('switch', {
      name: 'Override environment exclusions',
    })
    expect(toggle).not.toBeChecked()
    await user.click(toggle)
    await user.click(screen.getByRole('button', { name: 'Save node policies' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'NodeChannelPolicies',
        value: JSON.stringify({ [node]: [] }),
      })
    )
    await user.click(toggle)
    await user.click(screen.getByRole('button', { name: 'Save node policies' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
        key: 'NodeChannelPolicies',
        value: '{}',
      })
    )
  }
)

it('retains selected exclusions after business failure and preserves unrelated node policies on retry', async () => {
  const user = userEvent.setup()
  vi.mocked(api.put).mockResolvedValueOnce({
    data: { success: false, message: 'Storage unavailable' },
  })
  renderSettings('{"us-1":[99]}')
  await user.click(
    await screen.findByRole('switch', {
      name: 'Override environment exclusions',
    })
  )
  const channels = await screen.findByRole('combobox', {
    name: 'Excluded channels',
  })
  await waitFor(() => expect(channels).toBeEnabled())
  await user.click(channels)
  await user.click(
    await screen.findByRole('option', { name: 'Backup provider (#34)' })
  )
  await user.keyboard('{Escape}')
  const save = screen.getByRole('button', { name: 'Save node policies' })
  await user.click(save)
  await waitFor(() => expect(save).toBeEnabled())
  expect(
    screen.getByText(
      'Unsaved changes are not included in synchronization status.'
    )
  ).toBeInTheDocument()
  expect(screen.getByText('Backup provider (#34)')).toBeInTheDocument()
  await user.click(save)
  await waitFor(() =>
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: 'NodeChannelPolicies',
      value: '{"us-1":[99],"cn-1":[34]}',
    })
  )
})

it('saves multi-node associations separately, retains address drafts on failure, and does not delete policies with an address', async () => {
  const user = userEvent.setup()
  renderSettings('{"cn-1":[12]}')
  await screen.findByRole('switch', { name: 'Override environment exclusions' })
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  const dialog = await screen.findByRole('dialog')
  const association = within(dialog).getByRole('combobox', {
    name: 'Associated nodes',
  })
  await user.click(association)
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
  await user.click(screen.getByRole('button', { name: 'Open menu' }))
  await user.click(await screen.findByRole('menuitem', { name: 'Delete' }))
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', {
      name: 'Delete',
    })
  )
  await user.click(save)
  await waitFor(() =>
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: 'console_setting.api_info',
      value: '[]',
    })
  )
  expect(
    screen.getByRole('switch', { name: 'Override environment exclusions' })
  ).toBeChecked()
  for (const [, payload] of vi.mocked(api.put).mock.calls) {
    expect(payload).toMatchObject({ key: 'console_setting.api_info' })
  }
})

it('shows instance and channel loading failures without erasing saved configuration and supports retry', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockResolvedValue({
    data: { success: false, message: 'Unavailable' },
  })
  renderSettings('{"cn-1":[34]}')
  expect(
    await screen.findByText('We could not load instances.')
  ).toBeInTheDocument()
  expect(await screen.findByText('Failed to load channels')).toBeInTheDocument()
  expect(
    screen.getByText('Unable to verify synchronization')
  ).toBeInTheDocument()
  expect(screen.getByText('#34')).toBeInTheDocument()
  expect(
    screen.getByRole('combobox', { name: 'Excluded channels' })
  ).toBeDisabled()
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: { items: [{ id: 34, name: 'Backup provider' }], total: 1 },
    },
  })
  await user.click(screen.getAllByRole('button', { name: 'Retry' })[1])
  expect(await screen.findByText('Backup provider (#34)')).toBeInTheDocument()
})

it('searches all channels and paginates rather than limiting selection to the first page', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockImplementation(async (url, config) => {
    if (url === '/api/system-info/instances') {
      return { data: { success: true, data: instances } }
    }
    const lastPage = config?.params?.p === 2
    if (url === '/api/channel/search') {
      return {
        data: {
          success: true,
          data: { items: [{ id: 123, name: 'Searched provider' }], total: 1 },
        },
      }
    }
    return {
      data: {
        success: true,
        data: {
          items: [
            {
              id: lastPage ? 88 : 12,
              name: lastPage ? 'Second page' : 'First page',
            },
          ],
          total: 51,
        },
      },
    }
  })
  renderSettings('{"cn-1":[999]}')
  const next = await screen.findByRole('button', { name: 'Next page' })
  await waitFor(() => expect(next).toBeEnabled())
  await user.click(next)
  const select = screen.getByRole('combobox', { name: 'Excluded channels' })
  await waitFor(() => expect(select).toBeEnabled())
  await user.click(select)
  await user.click(
    await screen.findByRole('option', { name: 'Second page (#88)' })
  )
  await user.keyboard('{Escape}')
  await user.type(
    screen.getByRole('textbox', { name: 'Search channels by name or ID' }),
    'Searched'
  )
  await waitFor(() =>
    expect(api.get).toHaveBeenCalledWith('/api/channel/search', {
      params: {
        p: 1,
        page_size: 50,
        id_sort: true,
        tag_mode: false,
        keyword: 'Searched',
      },
    })
  )
  await waitFor(() => expect(select).toBeEnabled())
  await user.click(select)
  await user.click(
    await screen.findByRole('option', { name: 'Searched provider (#123)' })
  )
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Save node policies' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: 'NodeChannelPolicies',
      value: '{"cn-1":[999,88,123]}',
    })
  )
})

it('blocks malformed policies rather than silently replacing them with empty rules', async () => {
  renderSettings('{"cn-1":null}')
  expect(
    await screen.findByText(
      'Invalid node channel policies; reload settings before editing.'
    )
  ).toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Save node policies' })
  ).toBeDisabled()
  expect(api.put).not.toHaveBeenCalled()
})

it('shows reported policy and source in the system instance panel without treating old nodes as applied', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  instances.push({ ...instances[0], node_name: 'old-node', info: {} })
  render(
    <QueryClientProvider client={client}>
      <SystemInstancesPanel />
    </QueryClientProvider>
  )
  expect(
    await screen.findByText('Reported exclusions: #12')
  ).toBeInTheDocument()
  expect(screen.getByText('Environment fallback')).toBeInTheDocument()
  expect(
    screen.getByText(
      'Policy not reported; deploy a supported version to verify application.'
    )
  ).toBeInTheDocument()
})

it('accepts valid Unicode node names using the same 128-character limit as the server', () => {
  expect(isValidNodeName('😀'.repeat(128))).toBe(true)
  expect(isValidNodeName('😀'.repeat(129))).toBe(false)
  expect(isValidNodeName('node\u0000')).toBe(false)
  expect(isValidNodeName('node\u0085')).toBe(false)
  expect(isValidNodeName('\u3000node')).toBe(false)
  expect(
    parseNodeChannelPolicies(JSON.stringify({ ['😀'.repeat(128)]: [] }))
  ).not.toBeNull()
})

describe('heartbeat confirmation', () => {
  it('distinguishes missing reports, stale nodes, fresh matches, and differing source or IDs', () => {
    const instance = instances[0]
    expect(channelPolicySyncState({ ...instance, info: {} }, [])).toBe(
      'unreported'
    )
    expect(
      channelPolicySyncState(
        {
          ...instance,
          info: { channel_policy: { excluded_channel_ids: [] } },
        } as unknown as SystemInstance,
        []
      )
    ).toBe('unreported')
    expect(
      channelPolicySyncState({ ...instance, status: 'stale' }, undefined)
    ).toBe('offline')
    expect(
      channelPolicySyncState(
        { ...instance, last_seen_at: now - 100 },
        undefined
      )
    ).toBe('offline')
    expect(channelPolicySyncState(instance, undefined, now)).toBe('pending')
    expect(channelPolicySyncState(instance, undefined)).toBe('matched')
    expect(channelPolicySyncState(instance, [12])).toBe('pending')
    const admin: SystemInstance = {
      ...instance,
      info: {
        channel_policy: { source: 'admin', excluded_channel_ids: [34, 12] },
      },
    }
    expect(channelPolicySyncState(admin, [12, 34])).toBe('matched')
    expect(channelPolicySyncState(admin, [12])).toBe('pending')
    expect(channelPolicySyncState(admin, undefined)).toBe('pending')
    render(<ChannelPolicyReport instance={admin} expected={{ ids: [12] }} />)
    expect(screen.getByText('Admin override')).toBeInTheDocument()
    expect(
      screen.getByText('Waiting for node synchronization')
    ).toBeInTheDocument()
    expect(parseNodeChannelPolicies('{"__proto__":[]}')).toEqual(
      JSON.parse('{"__proto__":[]}')
    )
    expect(parseNodeChannelPolicies('{" cn-1":[]}')).toBeNull()
  })
})
