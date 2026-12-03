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
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { checkIsActive } from '@/components/layout/lib/url-utils'
import type { AgentOverview } from '@/features/agents/types'
import { SidebarModulesCard } from '@/features/profile/components/sidebar-modules-card'
import {
  parseSidebarModulesAdmin,
  serializeSidebarModulesAdmin,
} from '@/features/system-settings/maintenance/config'
import { api } from '@/lib/api'
import { useAuthStore, type AuthUser } from '@/stores/auth-store'

import { useSidebarConfig } from '../use-sidebar-config'
import { useSidebarData } from '../use-sidebar-data'

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: false, message: 'Unavailable' },
  })
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  useAuthStore.getState().auth.reset()
})

function sidebarFor(
  admin?: object,
  user?: object,
  canConfigure = true,
  identity?: Partial<AuthUser>,
  overview?: AgentOverview
) {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: Infinity, gcTime: 0 },
    },
  })
  client.setQueryData(['status'], {
    SidebarModulesAdmin: admin ? JSON.stringify(admin) : '',
  })
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'alice',
    role: 1,
    permissions: { sidebar_settings: canConfigure },
    sidebar_modules: user ? JSON.stringify(user) : '',
    ...identity,
  })
  if (overview) {
    client.setQueryData(
      ['agents', identity?.id ?? 1, undefined, 'overview'],
      overview
    )
  }
  function Wrapper(props: { children: ReactNode }) {
    return (
      <QueryClientProvider client={client}>
        {props.children}
      </QueryClientProvider>
    )
  }
  const result = renderHook(
    () => useSidebarConfig(useSidebarData().navGroups),
    { wrapper: Wrapper }
  )
  return { ...result, client, wrapper: Wrapper }
}

describe('role permissions and sidebar preferences', () => {
  it('shows Agent Management to finance users with commission backfill permission', () => {
    const { result } = sidebarFor(undefined, undefined, true, {
      role: 10,
      permissions: {
        sidebar_settings: true,
        admin_permissions: { commission_backfill: { write: true } },
      },
    })
    const links = result.current.flatMap((group) => group.items)
    expect(links).toContainEqual(
      expect.objectContaining({ title: 'Agent Management', url: '/agents' })
    )
  })

  it('finance sees its three modules and cannot grant itself more entries through preferences', () => {
    const { result } = sidebarFor(
      undefined,
      {
        admin: {
          enabled: true,
          user: true,
          channel: true,
          role_management: true,
        },
      },
      true,
      {
        role: 10,
        permissions: {
          sidebar_settings: true,
          admin_permissions: {
            order: { read: true },
            invoice: { read: true },
            business_report: { read: true },
          },
        },
      }
    )
    const titles = result.current
      .flatMap((group) => group.items)
      .map((item) => item.title)
    expect(titles).toEqual(
      expect.arrayContaining([
        'Order Details',
        'Invoice review',
        'Business Report',
      ])
    )
    expect(titles).not.toContain('Users')
    expect(titles).not.toContain('Channels')
    expect(titles).not.toContain('Role management')
    expect(titles).not.toContain('System Settings')
  })

  it('disabling the admin menu also hides roles and the business report for root', () => {
    const { result } = sidebarFor(
      { admin: { enabled: false } },
      undefined,
      false,
      { role: 100 }
    )
    const titles = result.current
      .flatMap((group) => group.items)
      .map((item) => item.title)
    expect(titles).not.toContain('Role management')
    expect(titles).not.toContain('Business Report')
    expect(titles).not.toContain('Order Details')
  })
})

describe('security sidebar visibility', () => {
  it('old configurations show Security & Access immediately after Profile and keep API Keys', () => {
    const { result } = sidebarFor(
      { personal: { enabled: true, personal: true, topup: true } },
      { personal: { enabled: true, personal: true } }
    )
    expect(
      result.current
        .find((group) => group.id === 'personal')
        ?.items.map((item) => item.title)
    ).toEqual([
      'Wallet',
      'Invoice Center',
      'Profile',
      'Security & Access',
      'Referral Rewards',
    ])
    expect(
      result.current
        .flatMap((group) => group.items)
        .some((item) => item.title === 'API Keys')
    ).toBe(true)
  })
  it.each([
    [{ personal: { enabled: true, security: false } }, undefined],
    [{ personal: { enabled: false } }, { personal: { security: true } }],
    [undefined, { personal: { enabled: true, security: false } }],
    [undefined, { personal: { enabled: false } }],
  ])(
    'admin or user disablement hides Security & Access (%j, %j)',
    (admin, user) => {
      const { result } = sidebarFor(admin, user)
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.title === 'Security & Access')
      ).toBe(false)
    }
  )
  it('users without sidebar configuration permission retain the admin view', () => {
    const { result } = sidebarFor(
      undefined,
      { personal: { security: false } },
      false
    )
    expect(
      result.current
        .flatMap((group) => group.items)
        .some((item) => item.title === 'Security & Access')
    ).toBe(true)
  })
})

describe('audit log sidebar entry', () => {
  it('admin settings default Audit Logs to visible and preserve its independent toggle when saved', () => {
    const config = parseSidebarModulesAdmin(
      '{"console":{"enabled":true,"log":true}}'
    )
    expect(config.console.audit).toBe(true)
    config.console.audit = false
    const saved = parseSidebarModulesAdmin(serializeSidebarModulesAdmin(config))
    const { result } = sidebarFor(saved)
    const titles = result.current
      .flatMap((group) => group.items)
      .map((item) => item.title)
    expect(titles).not.toContain('Audit Logs')
    expect(titles).toContain('Usage Logs')
  })

  it('legacy configurations show a separate Audit Logs link immediately after Usage Logs', () => {
    const { result } = sidebarFor(
      { console: { enabled: true, log: true } },
      { console: { enabled: true, log: true } }
    )
    const items =
      result.current.find((group) => group.id === 'general')?.items ?? []
    const usageIndex = items.findIndex((item) => item.title === 'Usage Logs')
    expect(items[usageIndex + 1]).toMatchObject({
      title: 'Audit Logs',
      url: '/usage-logs/audit',
    })
    const selected = items.filter((item) =>
      checkIsActive('/usage-logs/audit', item)
    )
    expect(selected.map((item) => item.title)).toEqual(['Audit Logs'])
  })

  it.each([
    [{ console: { enabled: true, audit: false } }, undefined],
    [{ console: { enabled: false } }, { console: { audit: true } }],
    [undefined, { console: { enabled: true, audit: false } }],
    [undefined, { console: { enabled: false } }],
  ])(
    'admin and personal visibility rules can hide Audit Logs (%j, %j)',
    (admin, user) => {
      const { result } = sidebarFor(admin, user)
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.title === 'Audit Logs')
      ).toBe(false)
    }
  )

  it('hiding Usage Logs does not hide the independently configured Audit Logs entry', () => {
    const { result } = sidebarFor({ console: { enabled: true, log: false } })
    const titles = result.current
      .flatMap((group) => group.items)
      .map((item) => item.title)
    expect(titles).not.toContain('Usage Logs')
    expect(titles).toContain('Audit Logs')
  })
})

const activeAgentOverview = {
  member: {
    user_id: 1,
    level_id: 1,
    enabled: true,
    effective_enabled: true,
    override_rate_bps: null,
    rate_bps: 100,
    level_name: 'Partner',
  },
  account: {
    available_cents: 0,
    frozen_cents: 0,
    debt_cents: 0,
    withdrawn_cents: 0,
  },
  pending_cents: 0,
  invite_code: 'invite',
  settings: {
    enabled: true,
    delay_days: 3,
    minimum_withdrawal_cents: 10000,
    withdrawal_fee_bps: 100,
    balance_transfer_rate_bps: 10000,
  },
} satisfies AgentOverview

function agentEntries(overview?: AgentOverview, identity?: Partial<AuthUser>) {
  const sidebar = sidebarFor(
    undefined,
    { personal: { enabled: true, agent: true } },
    true,
    identity,
    overview
  )
  render(<SidebarModulesCard />, { wrapper: sidebar.wrapper })
  return sidebar
}

describe('personal agent entry visibility', () => {
  it.each([
    {
      condition: 'the plan is enabled but the user is not an agent',
      overview: { ...activeAgentOverview, member: null },
      visible: false,
    },
    {
      condition: 'the personal agent membership is disabled',
      overview: {
        ...activeAgentOverview,
        member: { ...activeAgentOverview.member, enabled: false },
      },
      visible: false,
    },
    {
      condition: 'the agent level is disabled (effective_enabled=false)',
      overview: {
        ...activeAgentOverview,
        member: { ...activeAgentOverview.member, effective_enabled: false },
      },
      visible: false,
    },
    {
      condition: 'the plan and the effective agent membership are enabled',
      overview: activeAgentOverview,
      visible: true,
    },
    {
      condition: 'the agent plan is disabled',
      overview: {
        ...activeAgentOverview,
        settings: { ...activeAgentOverview.settings, enabled: false },
      },
      visible: false,
    },
  ])(
    '$condition: sidebar and personal configuration visibility is $visible',
    ({ overview, visible }) => {
      const { result } = agentEntries(overview)
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.url === '/agent')
      ).toBe(visible)
      if (visible) {
        expect(screen.getByText('Agent center')).toBeVisible()
      } else {
        expect(screen.queryByText('Agent center')).not.toBeInTheDocument()
      }
    }
  )

  it('keeps both entries hidden while a shared overview request is pending, then shows them on success', async () => {
    let resolveOverview: (overview: AgentOverview) => void = () => undefined
    const response = new Promise<AgentOverview>((resolve) => {
      resolveOverview = resolve
    })
    const get = vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/user/agent/overview') {
        return { data: { success: true, data: await response } }
      }
      return { data: { success: false, message: 'Unavailable' } }
    })
    const { result } = agentEntries()
    expect(
      result.current
        .flatMap((group) => group.items)
        .some((item) => item.url === '/agent')
    ).toBe(false)
    expect(screen.queryByText('Agent center')).not.toBeInTheDocument()
    expect(
      get.mock.calls.filter(([url]) => url === '/api/user/agent/overview')
    ).toHaveLength(1)

    await act(async () => {
      resolveOverview(activeAgentOverview)
      await response
    })
    await waitFor(() => {
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.url === '/agent')
      ).toBe(true)
      expect(screen.getByText('Agent center')).toBeVisible()
    })
    expect(
      get.mock.calls.filter(([url]) => url === '/api/user/agent/overview')
    ).toHaveLength(1)
  })

  it.each(['network rejection', 'unsuccessful response'])(
    'keeps both entries hidden after an overview %s',
    async (failure) => {
      if (failure === 'network rejection') {
        vi.mocked(api.get).mockRejectedValue(new Error('offline'))
      }
      const { result, client } = agentEntries()
      await waitFor(() =>
        expect(
          client.getQueryState(['agents', 1, undefined, 'overview'])?.status
        ).toBe('error')
      )
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.url === '/agent')
      ).toBe(false)
      expect(screen.queryByText('Agent center')).not.toBeInTheDocument()
    }
  )

  it('hides both entries when a refresh fails despite an earlier active-agent overview', async () => {
    const { result, client } = agentEntries(activeAgentOverview)
    expect(screen.getByText('Agent center')).toBeVisible()
    await act(async () => {
      await client.invalidateQueries({
        queryKey: ['agents', 1, undefined, 'overview'],
      })
    })
    await waitFor(() => {
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.url === '/agent')
      ).toBe(false)
      expect(screen.queryByText('Agent center')).not.toBeInTheDocument()
    })
  })

  it('does not reuse a previous user overview after the current user changes', async () => {
    const { result } = agentEntries(activeAgentOverview)
    expect(screen.getByText('Agent center')).toBeVisible()
    act(() =>
      useAuthStore.getState().auth.setUser({ id: 2, username: 'bob', role: 1 })
    )
    await waitFor(() => {
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.url === '/agent')
      ).toBe(false)
      expect(screen.queryByText('Agent center')).not.toBeInTheDocument()
    })
  })

  it.each<{
    permissions: NonNullable<AuthUser['permissions']>['admin_permissions']
    expected: string[]
  }>([
    { permissions: { agent: { read: true } }, expected: ['/agents'] },
    { permissions: { withdrawal: { read: true } }, expected: ['/withdrawals'] },
    { permissions: {}, expected: [] },
  ])(
    'keeps admin and finance entries governed by existing permissions ($permissions)',
    ({ permissions, expected }) => {
      const { result } = agentEntries(
        { ...activeAgentOverview, member: null },
        {
          role: 10,
          permissions: {
            sidebar_settings: true,
            admin_permissions: permissions,
          },
        }
      )
      expect(
        result.current
          .flatMap((group) => group.items)
          .filter(
            (item) => item.url === '/agents' || item.url === '/withdrawals'
          )
          .map((item) => item.url)
      ).toEqual(expected)
      expect(
        result.current
          .flatMap((group) => group.items)
          .some((item) => item.url === '/agent')
      ).toBe(false)
      expect(screen.queryByText('Agent center')).not.toBeInTheDocument()
    }
  )
})
