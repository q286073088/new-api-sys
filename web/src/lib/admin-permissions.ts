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
import type { AuthUser } from '@/stores/auth-store'

import { ROLE } from './roles'

export type AdminPermissionMatrix = Record<string, Record<string, boolean>>
export type AdminCapabilities = AdminPermissionMatrix

export const ADMIN_PERMISSION_RESOURCES = {
  AGENT: 'agent',
  WITHDRAWAL: 'withdrawal',
  AGENT_REVERSAL: 'agent_reversal',
  COMMISSION_BACKFILL: 'commission_backfill',
  USER: 'user',
  ORDER: 'order',
  INVOICE: 'invoice',
  BUSINESS_REPORT: 'business_report',
  STATISTICS: 'statistics',
  SUBSCRIPTION: 'subscription',
  REDEMPTION: 'redemption',
  QUALITY_TEST: 'quality_test',
  LOG: 'log',
  TASK: 'task',
  VENDOR: 'vendor',
  MODEL: 'model',
  DEPLOYMENT: 'deployment',
  GROUP: 'group',
  AUDIT: 'audit',
  CHANNEL: 'channel',
  TASK_PLUGIN: 'task_plugin',
} as const

export const ADMIN_PERMISSION_ACTIONS = {
  EXPORT: 'export',
  DELETE: 'delete',
  PAY: 'pay',
  REVIEW: 'review',
  GRANT: 'grant',
  RESET: 'reset',
  REVOKE: 'revoke',
  GENERATE: 'generate',
  STATUS: 'status',
  EMAIL: 'email',
  QUOTA: 'quota',
  SECURITY: 'security',
  COMPLETE: 'complete',
  READ: 'read',
  OPERATE: 'operate',
  WRITE: 'write',
  SENSITIVE_WRITE: 'sensitive_write',
  SECRET_VIEW: 'secret_view',
  BIND: 'bind',
} as const

// The role whose baseline grants are used as defaults in the permission editor.
export const ADMIN_ROLE_KEY = 'admin'

// The permission catalog (resources, actions, labels and role baselines) is owned
// by the backend authz package and fetched from GET /api/authz/catalog. It is
// intentionally NOT duplicated here so the schema stays defined in one place.
// These types mirror the backend JSON shape.
export interface PermissionActionDef {
  action: string
  label_key: string
  description_key: string
  root_only?: boolean
  requires?: { resource: string; action: string }[]
}

export interface PermissionResourceDef {
  resource: string
  label_key: string
  actions: PermissionActionDef[]
}

export interface PermissionRoleDef {
  key: string
  name: string
  built_in: boolean
  superuser: boolean
  grants: AdminPermissionMatrix
}

export interface PermissionCatalog {
  role_management_enabled?: boolean
  resources: PermissionResourceDef[]
  roles: PermissionRoleDef[]
}

export const EMPTY_PERMISSION_CATALOG: PermissionCatalog = {
  resources: [],
  roles: [],
}

export function hasPermission(
  user: AuthUser | null | undefined,
  resource: string,
  action: string
): boolean {
  if (!user) return false
  if (user.role === ROLE.SUPER_ADMIN) return true
  if (user.role !== ROLE.ADMIN) return false
  return user.permissions?.admin_permissions?.[resource]?.[action] === true
}

// roleGrants returns the baseline grant matrix for the given role key.
export function roleGrants(
  catalog: PermissionCatalog,
  roleKey: string
): AdminPermissionMatrix {
  return catalog.roles.find((role) => role.key === roleKey)?.grants ?? {}
}

// Missing grants are always denied; an employee never inherits an admin baseline.
export function normalizeAdminPermissions(
  value: AdminPermissionMatrix | null | undefined,
  catalog: PermissionCatalog
): AdminPermissionMatrix {
  const normalized: AdminPermissionMatrix = {}
  for (const resource of catalog.resources) {
    const actions: Record<string, boolean> = {}
    for (const action of resource.actions) {
      actions[action.action] =
        value?.[resource.resource]?.[action.action] === true &&
        !action.root_only
    }
    normalized[resource.resource] = actions
  }
  return normalized
}

export function mergeRolePermissions(
  roles: (PermissionRoleDef & { enabled: boolean })[],
  keys: string[],
  catalog: PermissionCatalog
): AdminPermissionMatrix {
  const grants: AdminPermissionMatrix = {}
  for (const role of roles) {
    if (!role.enabled || role.superuser || !keys.includes(role.key)) continue
    for (const [resource, actions] of Object.entries(role.grants)) {
      grants[resource] ??= {}
      for (const [action, allowed] of Object.entries(actions)) {
        grants[resource][action] ||= allowed
      }
    }
  }
  const effective = normalizeAdminPermissions(grants, catalog)
  for (const resource of catalog.resources) {
    for (const action of resource.actions) {
      if (
        action.requires?.some(
          (dependency) => !effective[dependency.resource]?.[dependency.action]
        )
      ) {
        effective[resource.resource][action.action] = false
      }
    }
  }
  return effective
}

export function canVisitAdminPage(
  user: AuthUser | null | undefined,
  path: string
): boolean {
  if (
    ['/roles', '/system-settings', '/system-info', '/task-plugins'].some(
      (prefix) => path.startsWith(prefix)
    )
  ) {
    return user?.role === ROLE.SUPER_ADMIN
  }
  if (path === '/models' || path === '/models/') {
    return ['model', 'vendor', 'deployment'].some((resource) =>
      hasPermission(user, resource, 'read')
    )
  }
  if (path.startsWith('/models/metadata')) {
    return hasPermission(user, 'model', 'read')
  }
  if (path === '/agents' || path.startsWith('/agents/')) {
    return (
      hasPermission(user, 'agent', 'read') ||
      hasPermission(user, 'agent', 'write') ||
      hasPermission(user, 'agent_reversal', 'write') ||
      hasPermission(user, 'commission_backfill', 'write')
    )
  }
  const routes: Record<string, string> = {
    '/withdrawals': 'withdrawal',
    '/channels': 'channel',
    '/users': 'user',
    '/topup-orders': 'order',
    '/invoice-review': 'invoice',
    '/redemption-codes': 'redemption',
    '/subscriptions': 'subscription',
    '/models/vendors': 'vendor',
    '/models/deployments': 'deployment',
    '/dashboard/business': 'business_report',
    '/dashboard/users': 'statistics',
  }
  const match = Object.entries(routes).find(
    ([prefix]) => path === prefix || path.startsWith(`${prefix}/`)
  )
  return !match || hasPermission(user, match[1], 'read')
}
