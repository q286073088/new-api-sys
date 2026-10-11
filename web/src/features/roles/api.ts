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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useSecureVerification } from '@/features/auth/secure-verification'
import type {
  AdminPermissionMatrix,
  PermissionCatalog,
  PermissionRoleDef,
} from '@/lib/admin-permissions'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export interface AuthorizationRole extends PermissionRoleDef {
  description: string
  enabled: boolean
  sort: number
  read_only: boolean
  member_count: number
}

export interface RoleMember {
  id: number
  username: string
  display_name: string
  role: number
  status: number
}

export interface UserRoleAssignment {
  role_keys: string[]
  permissions: AdminPermissionMatrix
  permissions_version: number
}

export async function getAuthorizationCatalog(): Promise<PermissionCatalog> {
  return requireServerSuccess((await api.get('/api/authz/catalog')).data).data
}

export async function getAuthorizationRoles(): Promise<AuthorizationRole[]> {
  return requireServerSuccess((await api.get('/api/authz/roles')).data).data
}

export async function getRoleMembers(key: string): Promise<RoleMember[]> {
  return requireServerSuccess(
    (await api.get(`/api/authz/roles/${encodeURIComponent(key)}/users`)).data
  ).data
}

export async function getUserRoles(id: number): Promise<UserRoleAssignment> {
  return requireServerSuccess(
    (await api.get(`/api/authz/users/${id}/roles`)).data
  ).data
}

export function getRoleDisplayName(
  role: Pick<AuthorizationRole, 'key' | 'name'>,
  t: TFunction
): string {
  if (role.key === 'root') return t('Super Admin')
  if (role.key === 'admin') return t('Legacy administrator')
  if (role.key === 'finance' && role.name === 'Finance') {
    return t('Finance role', { defaultValue: 'Finance' })
  }
  if (role.key === 'operations' && role.name === 'Operations') {
    return t('Operations role', { defaultValue: 'Operations' })
  }
  const legacyId = role.key.match(/^legacy_admin_(\d+)$/)?.[1]
  if (legacyId && role.name === `Legacy permissions #${legacyId}`) {
    return t('Legacy permissions #{{id}}', { id: legacyId })
  }
  return role.name
}

// The proof binds to these exact request bytes, including the method and target.
export function useAuthorizationMutation(onSaved?: () => void) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const verification = useSecureVerification()
  const mutation = useMutation({
    mutationFn: async (input: {
      method: 'POST' | 'PUT' | 'DELETE'
      path: string
      payload?: unknown
    }) => {
      const body =
        input.payload === undefined ? '' : JSON.stringify(input.payload)
      const proof = await verification.requestVerification({
        scope: 'authorization.change',
        context: { method: input.method, path: input.path, body },
        title: t('Confirm permission changes'),
        description: t(
          'Employees whose effective permissions change must sign in again.'
        ),
      })
      if (!proof) return false
      requireServerSuccess(
        (
          await api.request({
            method: input.method,
            url: input.path,
            data: body,
            headers: {
              'Content-Type': 'application/json',
              'X-Security-Proof': proof.proof_token,
            },
          })
        ).data
      )
      return true
    },
    onSuccess: async (saved) => {
      if (!saved) return
      toast.success(t('Saved successfully'))
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['authorization'] }),
        queryClient.invalidateQueries({ queryKey: ['users'] }),
      ])
      onSaved?.()
    },
  })
  return { mutation, dialogProps: verification.dialogProps }
}
