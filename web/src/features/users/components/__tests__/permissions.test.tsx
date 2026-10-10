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
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import type { AuthorizationRole } from '@/features/roles/api'
import type {
  AdminPermissionMatrix,
  PermissionCatalog,
} from '@/lib/admin-permissions'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { User } from '../../types'
import { DataTableRowActions } from '../data-table-row-actions'
import { UsersMutateDrawer } from '../users-mutate-drawer'
import { UsersProvider } from '../users-provider'

const target: User = {
  id: 2,
  username: 'employee',
  display_name: 'Employee',
  role: 1,
  status: 1,
  quota: 0,
  used_quota: 0,
  request_count: 0,
  group: 'default',
}
const catalog: PermissionCatalog = {
  role_management_enabled: true,
  roles: [],
  resources: [
    {
      resource: 'order',
      label_key: 'Order Details',
      actions: [
        { action: 'read', label_key: 'View orders', description_key: '' },
        {
          action: 'export',
          label_key: 'Export orders',
          description_key: '',
          requires: [{ resource: 'order', action: 'read' }],
        },
      ],
    },
    {
      resource: 'user',
      label_key: 'Customers',
      actions: [
        { action: 'email', label_key: 'Send user emails', description_key: '' },
      ],
    },
  ],
}
const roles: AuthorizationRole[] = [
  {
    key: 'finance',
    name: 'Finance',
    grants: { order: { read: true, export: true } },
  },
  {
    key: 'operations',
    name: 'Operations',
    grants: { order: { read: true }, user: { email: true } },
  },
  { key: 'root', name: 'Root', grants: {}, superuser: true },
].map((role) => ({
  description: '',
  enabled: true,
  sort: 0,
  read_only: false,
  member_count: 0,
  built_in: false,
  superuser: false,
  ...role,
  grants: role.grants as AdminPermissionMatrix,
}))

function renderPermissions(
  viewerRole: number,
  keys: string[] = [],
  enabled = true
) {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'operator',
    role: viewerRole,
    permissions: { admin_permissions: { user: { read: true, write: true } } },
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    let data: unknown
    switch (url) {
      case '/api/authz/catalog':
        data = { ...catalog, role_management_enabled: enabled }
        break
      case '/api/authz/roles':
        data = roles
        break
      case '/api/authz/users/2/roles':
        data = { role_keys: keys, permissions: {}, permissions_version: 1 }
        break
      case '/api/group/':
        data = ['default']
        break
      case '/api/verify/methods':
        data = {
          scope: 'authorization.change',
          methods: [{ method: 'password', available: true }],
          oauth_providers: [],
          password_encryption_enabled: false,
        }
        break
      default:
        data = target
    }
    return { data: { success: true, data } }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <UsersMutateDrawer
          open
          onOpenChange={() => undefined}
          currentRow={target}
        />
      </UsersProvider>
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
  useSystemConfigStore
    .getState()
    .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
})

function UserActions(props: { user: User }) {
  const table = useReactTable({
    data: [props.user],
    columns: [],
    getCoreRowModel: getCoreRowModel(),
  })
  return <DataTableRowActions row={table.getRowModel().rows[0]} />
}

function renderUserActions(permissions: AdminPermissionMatrix, targetRole = 1) {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'operator',
    role: 10,
    permissions: { admin_permissions: permissions },
  })
  useSystemConfigStore
    .getState()
    .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <TooltipProvider>
        <UsersProvider>
          <UserActions user={{ ...target, role: targetRole }} />
        </UsersProvider>
      </TooltipProvider>
    </QueryClientProvider>
  )
}

it('quota-only staff can adjust a customer balance without profile edit permission', async () => {
  const user = userEvent.setup()
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true },
  })
  const put = vi.spyOn(api, 'put')
  renderUserActions({ user: { read: true, quota: true } })
  expect(screen.getByRole('button', { name: 'Edit' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Open menu' }))
  await user.click(
    await screen.findByRole('menuitem', { name: 'Adjust Quota' })
  )
  const dialog = await screen.findByRole('dialog', { name: 'Adjust Quota' })
  await user.type(within(dialog).getByRole('spinbutton'), '2')
  await user.click(within(dialog).getByRole('button', { name: 'Confirm' }))
  await waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(post).toHaveBeenCalledWith('/api/user/manage', {
    id: 2,
    action: 'add_quota',
    mode: 'add',
    value: 1000000,
    gift: true,
    paid_amount_cents: 0,
  })
  await waitFor(() =>
    expect(
      screen.queryByRole('dialog', { name: 'Adjust Quota' })
    ).not.toBeInTheDocument()
  )
  expect(put).not.toHaveBeenCalled()
})

it.each<{ permissions: AdminPermissionMatrix; targetRole: number }>([
  { permissions: { user: { read: true, write: true } }, targetRole: 1 },
  { permissions: { user: { read: true, quota: true } }, targetRole: 10 },
  { permissions: { user: { read: true, quota: true } }, targetRole: 100 },
])(
  'staff cannot adjust balances without quota permission or for staff accounts ($targetRole)',
  async ({ permissions, targetRole }) => {
    const user = userEvent.setup()
    renderUserActions(permissions, targetRole)
    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    expect(
      screen.queryByRole('menuitem', { name: 'Adjust Quota' })
    ).not.toBeInTheDocument()
  }
)

it('root previews the union of roles and binds verification to the exact saved assignment', async () => {
  const user = userEvent.setup()
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true } })
  const verify = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        proof_token: 'assignment-proof',
        method: 'password',
        scope: 'authorization.change',
        expires_at: Math.floor(Date.now() / 1000) + 60,
      },
    },
  })
  const put = vi.spyOn(api, 'put')
  renderPermissions(100, ['operations'])
  const picker = await screen.findByRole('combobox', { name: 'Assigned roles' })
  expect(
    screen.getByRole('checkbox', { name: 'Send user emails' })
  ).toBeChecked()
  expect(
    screen.getByRole('checkbox', { name: 'Export orders' })
  ).not.toBeChecked()
  await user.click(picker)
  expect(screen.queryByRole('option', { name: 'Root' })).not.toBeInTheDocument()
  await user.click(await screen.findByRole('option', { name: 'Finance' }))
  await user.keyboard('{Escape}')
  expect(screen.getByRole('checkbox', { name: 'Export orders' })).toBeChecked()
  expect(
    screen.getByRole('checkbox', { name: 'Send user emails' })
  ).toBeChecked()
  expect(
    screen.getByRole('checkbox', { name: 'Export orders' })
  ).toHaveAttribute('aria-disabled', 'true')
  await user.click(screen.getByRole('button', { name: 'Save role assignment' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Confirm permission changes',
  })
  await user.type(
    within(dialog).getByLabelText('Password', { selector: 'input' }),
    'role-password'
  )
  await user.click(within(dialog).getByRole('button', { name: 'Verify' }))
  await waitFor(() => expect(request).toHaveBeenCalledOnce())
  const saved = request.mock.calls[0][0]
  const body = JSON.stringify({ role_keys: ['operations', 'finance'] })
  expect(saved).toMatchObject({
    method: 'PUT',
    url: '/api/authz/users/2/roles',
    data: body,
    headers: { 'X-Security-Proof': 'assignment-proof' },
  })
  expect(verify).toHaveBeenCalledWith(
    '/api/verify',
    expect.objectContaining({
      scope: 'authorization.change',
      context: { method: 'PUT', path: '/api/authz/users/2/roles', body },
    }),
    expect.anything()
  )
  expect(put).not.toHaveBeenCalled()
})

it('employees cannot see role assignment controls in the user editor', async () => {
  renderPermissions(10)
  await screen.findByDisplayValue('Employee')
  expect(
    screen.queryByRole('combobox', { name: 'Assigned roles' })
  ).not.toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalledWith('/api/authz/roles')
})

it('no roles shows no admin baseline and the rollout gate disables saving', async () => {
  const user = userEvent.setup()
  renderPermissions(100, [], false)
  const picker = await screen.findByRole('combobox', { name: 'Assigned roles' })
  for (const checkbox of screen.getAllByRole('checkbox')) {
    expect(checkbox).not.toBeChecked()
  }
  await user.click(picker)
  await user.click(await screen.findByRole('option', { name: 'Finance' }))
  await user.keyboard('{Escape}')
  expect(
    screen.getByRole('button', { name: 'Save role assignment' })
  ).toBeDisabled()
})
