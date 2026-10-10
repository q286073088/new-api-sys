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
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import type { PermissionCatalog } from '@/lib/admin-permissions'
import { api } from '@/lib/api'
import { createAppQueryClient } from '@/lib/query-client'

import type { AuthorizationRole } from '../api'
import { Roles } from '../index'

const catalog: PermissionCatalog = {
  role_management_enabled: true,
  roles: [],
  resources: [
    {
      resource: 'order',
      label_key: 'Orders',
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
      resource: 'channel',
      label_key: 'Channels',
      actions: [
        {
          action: 'secret_view',
          label_key: 'View channel secrets',
          description_key: '',
          root_only: true,
        },
      ],
    },
  ],
}
const finance: AuthorizationRole = {
  key: 'finance',
  name: 'Finance',
  description: 'Finance team',
  enabled: true,
  built_in: false,
  superuser: false,
  read_only: false,
  sort: 20,
  member_count: 1,
  grants: {
    order: { read: true, export: true },
    channel: { secret_view: false },
  },
}
const legacy: AuthorizationRole = {
  ...finance,
  key: 'admin',
  name: 'Legacy administrator',
  built_in: true,
  read_only: true,
}
const clients: QueryClient[] = []

function renderRoles(options: { enabled?: boolean; fail?: boolean } = {}) {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (options.fail && url === '/api/authz/roles') {
      throw new Error('Roles unavailable')
    }
    let data: unknown
    switch (url) {
      case '/api/authz/catalog':
        data = {
          ...catalog,
          role_management_enabled: options.enabled !== false,
        }
        break
      case '/api/authz/roles':
        data = [finance, legacy]
        break
      case '/api/authz/roles/finance/users':
        data = [
          {
            id: 2,
            username: 'accountant',
            display_name: 'Accounts',
            role: 10,
            status: 1,
          },
        ]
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
        throw new Error(`Unexpected endpoint ${url}`)
    }
    return { data: { success: true, data } }
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        proof_token: 'role-proof',
        method: 'password',
        scope: 'authorization.change',
        expires_at: Math.floor(Date.now() / 1000) + 60,
      },
    },
  })
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true } })
  const client = createAppQueryClient()
  client.setDefaultOptions({
    queries: { retry: false },
    mutations: { retry: false },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <Roles />
    </QueryClientProvider>
  )
  return request
}

afterEach(() => {
  for (const client of clients.splice(0)) client.clear()
  vi.restoreAllMocks()
})

it('a failed role save preserves the edit and retries once with a fresh security proof', async () => {
  const user = userEvent.setup()
  const errorToast = vi.spyOn(toast, 'error')
  const request = renderRoles()
  request.mockResolvedValueOnce({
    data: { success: false, message: 'Role save unavailable' },
  })
  const row = await screen.findByRole('row', { name: /Finance Finance team/ })
  await user.click(within(row).getByRole('button', { name: 'Edit' }))
  const editor = screen.getByRole('dialog', { name: 'Edit role' })
  await user.clear(within(editor).getByRole('textbox', { name: 'Role name' }))
  await user.type(
    within(editor).getByRole('textbox', { name: 'Role name' }),
    'Accounts review'
  )
  await user.type(
    within(editor).getByRole('textbox', { name: 'Description' }),
    ' draft'
  )
  await user.click(
    within(editor).getByRole('checkbox', { name: 'Export orders' })
  )
  await user.click(within(editor).getByRole('switch', { name: 'Enabled' }))
  await user.click(within(editor).getByRole('button', { name: 'Save changes' }))
  let verification = await screen.findByRole('dialog', {
    name: 'Confirm permission changes',
  })
  await user.type(
    within(verification).getByLabelText('Password', { selector: 'input' }),
    'role-password'
  )
  await user.click(within(verification).getByRole('button', { name: 'Verify' }))
  await waitFor(() =>
    expect(errorToast).toHaveBeenCalledWith('Role save unavailable')
  )
  expect(
    within(editor).getByRole('textbox', { name: 'Role name' })
  ).toHaveValue('Accounts review')
  expect(
    within(editor).getByRole('textbox', { name: 'Description' })
  ).toHaveValue('Finance team draft')
  expect(
    within(editor).getByRole('checkbox', { name: 'Export orders' })
  ).not.toBeChecked()
  expect(
    within(editor).getByRole('switch', { name: 'Enabled' })
  ).not.toBeChecked()
  expect(request).toHaveBeenCalledOnce()

  vi.mocked(api.post).mockResolvedValueOnce({
    data: {
      success: true,
      data: {
        proof_token: 'retry-proof',
        method: 'password',
        scope: 'authorization.change',
        expires_at: Math.floor(Date.now() / 1000) + 60,
      },
    },
  })
  type Response = { data: { success: boolean } }
  let resolveRetry: (response: Response) => void = () => undefined
  const retry = new Promise<Response>((resolve) => {
    resolveRetry = resolve
  })
  request.mockImplementationOnce(() => retry)
  await user.click(within(editor).getByRole('button', { name: 'Save changes' }))
  verification = await screen.findByRole('dialog', {
    name: 'Confirm permission changes',
  })
  expect(
    within(verification).getByLabelText('Password', { selector: 'input' })
  ).toHaveValue('')
  await user.type(
    within(verification).getByLabelText('Password', { selector: 'input' }),
    'role-password'
  )
  await user.click(within(verification).getByRole('button', { name: 'Verify' }))
  await waitFor(() => expect(request).toHaveBeenCalledTimes(2))
  const saving = within(editor).getByRole('button', { name: 'Saving...' })
  expect(saving).toBeDisabled()
  await user.click(saving)
  expect(request).toHaveBeenCalledTimes(2)
  expect(request.mock.calls[1][0]).toMatchObject({
    data: request.mock.calls[0][0].data,
    headers: { 'X-Security-Proof': 'retry-proof' },
  })
  await act(async () => resolveRetry({ data: { success: true } }))
  await waitFor(() =>
    expect(
      screen.queryByRole('dialog', { name: 'Edit role' })
    ).not.toBeInTheDocument()
  )
})

it('cancelling security verification retains changes and submits only after a new verification', async () => {
  const user = userEvent.setup()
  const request = renderRoles()
  const row = await screen.findByRole('row', { name: /Finance Finance team/ })
  await user.click(within(row).getByRole('button', { name: 'Edit' }))
  const editor = screen.getByRole('dialog', { name: 'Edit role' })
  await user.click(
    within(editor).getByRole('checkbox', { name: 'Export orders' })
  )
  await user.click(within(editor).getByRole('button', { name: 'Save changes' }))
  let verification = await screen.findByRole('dialog', {
    name: 'Confirm permission changes',
  })
  await user.type(
    within(verification).getByLabelText('Password', { selector: 'input' }),
    'discarded-password'
  )
  await user.click(within(verification).getByRole('button', { name: 'Cancel' }))
  await waitFor(() =>
    expect(
      within(editor).getByRole('button', { name: 'Save changes' })
    ).toBeEnabled()
  )
  expect(
    within(editor).getByRole('checkbox', { name: 'Export orders' })
  ).not.toBeChecked()
  expect(request).not.toHaveBeenCalled()
  expect(api.post).not.toHaveBeenCalled()
  await user.click(within(editor).getByRole('button', { name: 'Save changes' }))
  verification = await screen.findByRole('dialog', {
    name: 'Confirm permission changes',
  })
  expect(
    within(verification).getByLabelText('Password', { selector: 'input' })
  ).toHaveValue('')
  await user.type(
    within(verification).getByLabelText('Password', { selector: 'input' }),
    'role-password'
  )
  await user.click(within(verification).getByRole('button', { name: 'Verify' }))
  await waitFor(() => expect(request).toHaveBeenCalledOnce())
  expect(
    JSON.parse(request.mock.calls[0][0].data as string).grants.order
  ).toEqual({ read: true, export: false })
})

it('creating a role enforces view dependencies and never makes root secrets assignable', async () => {
  const user = userEvent.setup()
  renderRoles()
  await screen.findByRole('row', { name: /Finance Finance team/ })
  await user.click(screen.getByRole('button', { name: 'Create role' }))
  const dialog = screen.getByRole('dialog', { name: 'Create role' })
  const view = within(dialog).getByRole('checkbox', { name: 'View orders' })
  const exportOrders = within(dialog).getByRole('checkbox', {
    name: 'Export orders',
  })
  const secret = within(dialog).getByRole('checkbox', {
    name: /View channel secrets/,
  })
  expect(view).not.toBeChecked()
  expect(secret).toHaveAttribute('aria-disabled', 'true')
  await user.click(exportOrders)
  expect(view).toBeChecked()
  await user.click(view)
  expect(exportOrders).not.toBeChecked()
  await user.click(within(dialog).getByRole('button', { name: 'Save changes' }))
  expect(await screen.findByText('Role name is required')).toBeVisible()
  expect(
    screen.queryByRole('dialog', { name: 'Confirm permission changes' })
  ).not.toBeInTheDocument()
})

it('disabling a role sends its reviewed permissions only after security verification', async () => {
  const user = userEvent.setup()
  const request = renderRoles()
  const row = await screen.findByRole('row', { name: /Finance Finance team/ })
  await user.click(within(row).getByRole('button', { name: 'Edit' }))
  const editor = screen.getByRole('dialog', { name: 'Edit role' })
  await user.click(within(editor).getByRole('switch', { name: 'Enabled' }))
  await user.click(within(editor).getByRole('button', { name: 'Save changes' }))
  expect(request).not.toHaveBeenCalled()
  const verification = await screen.findByRole('dialog', {
    name: 'Confirm permission changes',
  })
  await user.type(
    within(verification).getByLabelText('Password', { selector: 'input' }),
    'role-password'
  )
  await user.click(within(verification).getByRole('button', { name: 'Verify' }))
  await waitFor(() => expect(request).toHaveBeenCalledOnce())
  expect(request.mock.calls[0][0]).toMatchObject({
    method: 'PUT',
    url: '/api/authz/roles/finance',
    headers: { 'X-Security-Proof': 'role-proof' },
  })
  expect(JSON.parse(request.mock.calls[0][0].data as string)).toEqual({
    name: 'Finance',
    description: 'Finance team',
    enabled: false,
    grants: finance.grants,
    sort: 20,
  })
})

it('roles with members cannot be deleted and show the correct assigned employees', async () => {
  const user = userEvent.setup()
  renderRoles()
  const row = await screen.findByRole('row', { name: /Finance Finance team/ })
  expect(within(row).getByRole('button', { name: 'Delete' })).toBeDisabled()
  await user.click(within(row).getByRole('button', { name: '1' }))
  const dialog = await screen.findByRole('dialog', { name: 'Role members' })
  expect(await within(dialog).findByText('accountant')).toBeVisible()
  expect(api.get).toHaveBeenCalledWith('/api/authz/roles/finance/users')
})

it('compatibility roles can be inspected and copied but never edited in place', async () => {
  const user = userEvent.setup()
  renderRoles()
  const row = await screen.findByRole('row', { name: /Legacy administrator/ })
  expect(
    within(row).queryByRole('button', { name: 'Delete' })
  ).not.toBeInTheDocument()
  await user.click(within(row).getByRole('button', { name: 'View' }))
  const view = screen.getByRole('dialog', { name: 'Role permissions' })
  expect(
    within(view).getByRole('textbox', { name: 'Role name' })
  ).toBeDisabled()
  expect(
    within(view).queryByRole('button', { name: 'Save changes' })
  ).not.toBeInTheDocument()
  await user.click(within(view).getAllByRole('button', { name: 'Close' })[0])
  await user.click(within(row).getByRole('button', { name: 'Copy role' }))
  const clone = screen.getByRole('dialog', { name: 'Copy role' })
  expect(within(clone).getByRole('textbox', { name: 'Role name' })).toHaveValue(
    'Legacy administrator Copy'
  )
  expect(
    within(clone).getByRole('checkbox', { name: 'Export orders' })
  ).toBeChecked()
  expect(
    within(clone).getByRole('textbox', { name: 'Role name' })
  ).toBeEnabled()
})

it('the rollout gate prevents creating roles before all servers are upgraded', async () => {
  renderRoles({ enabled: false })
  await screen.findByText(
    'Role management is disabled until every server is upgraded.'
  )
  expect(screen.getByRole('button', { name: 'Create role' })).toBeDisabled()
})
