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
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { DataTableView } from '@/components/data-table'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { userSchema, type User } from '../../types'
import { useUsersColumns } from '../users-columns'
import { UsersProvider } from '../users-provider'

function EmailTable() {
  const columns = useUsersColumns().filter(
    (column) => 'accessorKey' in column && column.accessorKey === 'email'
  )
  const users: User[] = [
    {
      id: 1,
      username: 'bound',
      display_name: '',
      email: 'bound@example.com',
      quota: 0,
      used_quota: 0,
      request_count: 0,
      group: 'default',
      status: 1,
      role: 1,
    },
    {
      id: 2,
      username: 'unbound',
      display_name: '',
      email: '',
      quota: 0,
      used_quota: 0,
      request_count: 0,
      group: 'default',
      status: 1,
      role: 1,
    },
  ]
  const table = useReactTable({
    columns,
    data: users,
    getCoreRowModel: getCoreRowModel(),
  })
  return <DataTableView table={table} />
}

it('shows the bound email and a placeholder when no email is bound', () => {
  render(<EmailTable />)
  expect(
    screen.getByRole('columnheader', { name: 'Email' })
  ).toBeInTheDocument()
  expect(
    screen.getByRole('cell', { name: 'bound@example.com' })
  ).toBeInTheDocument()
  expect(
    screen.getByRole('cell', { name: 'No email bound' })
  ).toBeInTheDocument()
})

const boundUser: User = {
  id: 7,
  username: 'bound-user',
  display_name: '',
  email: 'user@example.com',
  github_id: 'github-user',
  discord_id: 'discord-user',
  wechat_id: 'wechat-user',
  oidc_id: 'oidc-user',
  telegram_id: 'telegram-user',
  linux_do_id: 'linuxdo-user',
  oauth_bindings: [
    {
      provider_id: 9,
      provider_name: 'Disabled provider',
      provider_user_id: 'custom-user',
    },
    { provider_id: 10, provider_name: '', provider_user_id: 'orphan-user' },
  ],
  quota: 0,
  used_quota: 0,
  request_count: 0,
  group: 'default',
  status: 1,
  role: 1,
}

function BindingsTable(props: { user: User }) {
  const columns = useUsersColumns().filter(
    (column) => column.id === 'oauth_bindings'
  )
  const table = useReactTable({
    columns,
    data: [props.user],
    getCoreRowModel: getCoreRowModel(),
  })
  return <DataTableView table={table} />
}

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

it('shows stored built-in and custom account IDs without fetching each user or provider', () => {
  const get = vi.spyOn(api, 'get')
  render(
    <UsersProvider>
      <BindingsTable user={boundUser} />
    </UsersProvider>
  )
  expect(
    screen.getByRole('columnheader', { name: 'Third-party accounts' })
  ).toBeInTheDocument()
  const cell = screen.getByRole('cell')
  for (const account of [
    'GitHub: github-user',
    'Discord: discord-user',
    'WeChat: wechat-user',
    'OIDC: oidc-user',
    'Telegram: telegram-user',
    'LinuxDO: linuxdo-user',
    'Disabled provider: custom-user',
    '10: orphan-user',
  ]) {
    expect(cell).toHaveTextContent(account)
  }
  expect(cell).not.toHaveTextContent('user@example.com')
  expect(get).not.toHaveBeenCalled()
  expect(userSchema.parse(boundUser)).toMatchObject({
    discord_id: 'discord-user',
    oauth_bindings: boundUser.oauth_bindings,
  })
})

it.each([
  { canSecurity: false, role: 1, status: 1, DeletedAt: null, disabled: true },
  { canSecurity: true, role: 100, status: 1, DeletedAt: null, disabled: true },
  {
    canSecurity: true,
    role: 1,
    status: 1,
    DeletedAt: '2026-10-19',
    disabled: true,
  },
  { canSecurity: true, role: 1, status: 1, DeletedAt: null, disabled: false },
])(
  'preserves binding-management permissions (security=$canSecurity, role=$role, deleted=$DeletedAt)',
  (testCase) => {
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'operator',
      role: 10,
      permissions: {
        admin_permissions: {
          user: { read: true, security: testCase.canSecurity },
        },
      },
    })
    render(
      <UsersProvider>
        <BindingsTable user={{ ...boundUser, ...testCase }} />
      </UsersProvider>
    )
    const button = screen.getByRole('button', {
      name: 'Manage Bindings: bound-user',
    })
    if (testCase.disabled) expect(button).toBeDisabled()
    else expect(button).toBeEnabled()
  }
)

it('shows the unbound state when no third-party account is stored', () => {
  render(
    <UsersProvider>
      <BindingsTable
        user={{
          ...boundUser,
          github_id: '',
          discord_id: '',
          wechat_id: '',
          oidc_id: '',
          telegram_id: '',
          linux_do_id: '',
          oauth_bindings: [],
        }}
      />
    </UsersProvider>
  )
  expect(screen.getByRole('cell')).toHaveTextContent('Not bound')
})
