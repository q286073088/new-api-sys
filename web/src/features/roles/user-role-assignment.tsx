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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { MultiSelect } from '@/components/multi-select'
import { PermissionMatrix } from '@/components/permission-matrix'
import { Button } from '@/components/ui/button'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'
import { mergeRolePermissions } from '@/lib/admin-permissions'

import {
  getAuthorizationCatalog,
  getAuthorizationRoles,
  getRoleDisplayName,
  getUserRoles,
  useAuthorizationMutation,
} from './api'

export function UserRoleAssignment(props: {
  userId: number
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const catalog = useQuery({
    queryKey: ['authorization', 'catalog'],
    queryFn: getAuthorizationCatalog,
  })
  const roles = useQuery({
    queryKey: ['authorization', 'roles'],
    queryFn: getAuthorizationRoles,
  })
  const assignment = useQuery({
    queryKey: ['authorization', 'users', props.userId],
    queryFn: () => getUserRoles(props.userId),
  })
  const [selection, setSelection] = useState<string[] | null>(null)
  const { mutation, dialogProps } = useAuthorizationMutation(() => {
    setSelection(null)
    props.onSaved()
  })
  const keys = selection ?? assignment.data?.role_keys ?? []
  if (roles.isError || assignment.isError || catalog.isError) {
    return (
      <ErrorState
        onRetry={() => {
          void roles.refetch()
          void assignment.refetch()
          void catalog.refetch()
        }}
      />
    )
  }
  if (!roles.data || !assignment.data || !catalog.data) return <LoadingState />
  return (
    <div className='space-y-3'>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Removing all roles restores a personal account. Disabled roles grant no permissions.'
        )}
      </p>
      <MultiSelect
        aria-label={t('Assigned roles')}
        options={roles.data
          .filter(
            (role) =>
              !role.superuser && (role.enabled || keys.includes(role.key))
          )
          .map((role) => ({
            value: role.key,
            label: getRoleDisplayName(role, t),
            hint: role.enabled ? undefined : t('Disabled'),
          }))}
        selected={keys}
        onChange={setSelection}
        disabled={mutation.isPending}
      />
      <h4 className='text-sm font-medium'>{t('Effective permissions')}</h4>
      <PermissionMatrix
        catalog={catalog.data}
        value={mergeRolePermissions(roles.data, keys, catalog.data)}
      />
      <Button
        type='button'
        disabled={
          selection === null ||
          mutation.isPending ||
          !catalog.data.role_management_enabled
        }
        onClick={() =>
          mutation.mutate({
            method: 'PUT',
            path: `/api/authz/users/${props.userId}/roles`,
            payload: { role_keys: keys },
          })
        }
      >
        {t('Save role assignment')}
      </Button>
      <SecureVerificationDialog {...dialogProps} />
    </div>
  )
}
