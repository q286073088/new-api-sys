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
import { expect, it } from 'vitest'

import {
  canVisitAdminPage,
  hasPermission,
  mergeRolePermissions,
  normalizeAdminPermissions,
  type AdminPermissionMatrix,
  type PermissionCatalog,
  type PermissionRoleDef,
} from '../admin-permissions'

const catalog: PermissionCatalog = {
  roles: [],
  resources: [
    {
      resource: 'order',
      label_key: 'Orders',
      actions: [
        { action: 'read', label_key: 'View', description_key: '' },
        {
          action: 'export',
          label_key: 'Export',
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
          label_key: 'Secrets',
          description_key: '',
          root_only: true,
        },
      ],
    },
  ],
}
const roles: (PermissionRoleDef & { enabled: boolean })[] = [
  {
    key: 'view',
    name: 'View',
    built_in: false,
    superuser: false,
    enabled: true,
    grants: { order: { read: true } },
  },
  {
    key: 'export',
    name: 'Export',
    built_in: false,
    superuser: false,
    enabled: true,
    grants: { order: { export: true } },
  },
  {
    key: 'stopped',
    name: 'Stopped',
    built_in: false,
    superuser: false,
    enabled: false,
    grants: { order: { read: true, export: true } },
  },
  {
    key: 'root',
    name: 'Root',
    built_in: true,
    superuser: true,
    enabled: true,
    grants: { channel: { secret_view: true } },
  },
]

it('missing grants and ordinary users never inherit administrator permissions', () => {
  expect(
    hasPermission({ id: 1, role: 10, username: 'empty' }, 'order', 'read')
  ).toBe(false)
  expect(
    hasPermission(
      {
        id: 1,
        role: 1,
        username: 'personal',
        permissions: { admin_permissions: { order: { read: true } } },
      },
      'order',
      'read'
    )
  ).toBe(false)
  expect(normalizeAdminPermissions(undefined, catalog).order.read).toBe(false)
})

it('effective preview joins enabled roles and enforces view dependencies after the union', () => {
  expect(
    mergeRolePermissions(roles, ['view', 'export'], catalog).order
  ).toEqual({ read: true, export: true })
  expect(mergeRolePermissions(roles, ['export'], catalog).order).toEqual({
    read: false,
    export: false,
  })
  expect(mergeRolePermissions(roles, ['stopped'], catalog).order).toEqual({
    read: false,
    export: false,
  })
  expect(
    mergeRolePermissions(roles, ['root'], catalog).channel.secret_view
  ).toBe(false)
})

it('page access uses the exact granted module and keeps root-only configuration protected', () => {
  const employee = {
    id: 1,
    username: 'finance',
    role: 10,
    permissions: {
      admin_permissions: {
        order: { read: true },
        business_report: { read: true },
        vendor: { read: true },
      },
    },
  }
  expect(canVisitAdminPage(employee, '/topup-orders')).toBe(true)
  expect(canVisitAdminPage(employee, '/dashboard/business')).toBe(true)
  expect(canVisitAdminPage(employee, '/models')).toBe(true)
  expect(canVisitAdminPage(employee, '/models/vendors')).toBe(true)
  for (const path of [
    '/users',
    '/channels',
    '/roles',
    '/models/metadata',
    '/dashboard/users',
    '/system-settings/site',
  ]) {
    expect(canVisitAdminPage(employee, path)).toBe(false)
  }
  expect(canVisitAdminPage({ ...employee, role: 100 }, '/roles')).toBe(true)
})

it.each<{ path: string; permissions: AdminPermissionMatrix; allowed: boolean }>(
  [
    { path: '/agents', permissions: {}, allowed: false },
    { path: '/agents', permissions: { agent: { read: true } }, allowed: true },
    {
      path: '/agents/',
      permissions: { agent: { write: true } },
      allowed: true,
    },
    {
      path: '/agents',
      permissions: { agent_reversal: { write: true } },
      allowed: true,
    },
    {
      path: '/agents',
      permissions: { commission_backfill: { write: true } },
      allowed: true,
    },
    { path: '/withdrawals', permissions: {}, allowed: false },
    {
      path: '/withdrawals',
      permissions: { withdrawal: { review: true } },
      allowed: false,
    },
    {
      path: '/withdrawals',
      permissions: { withdrawal: { pay: true } },
      allowed: false,
    },
    {
      path: '/withdrawals/',
      permissions: { withdrawal: { read: true } },
      allowed: true,
    },
  ]
)(
  'requires the independent module grant for $path: $allowed',
  ({ path, permissions, allowed }) => {
    expect(
      canVisitAdminPage(
        {
          id: 1,
          username: 'finance',
          role: 10,
          permissions: { admin_permissions: permissions },
        },
        path
      )
    ).toBe(allowed)
  }
)
