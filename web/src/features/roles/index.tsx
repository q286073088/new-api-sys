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

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'

import {
  type AuthorizationRole,
  getAuthorizationCatalog,
  getAuthorizationRoles,
  getRoleDisplayName,
  getRoleMembers,
  useAuthorizationMutation,
} from './api'
import { RoleEditor } from './role-editor'

export function Roles() {
  const { t } = useTranslation()
  const catalog = useQuery({
    queryKey: ['authorization', 'catalog'],
    queryFn: getAuthorizationCatalog,
  })
  const roles = useQuery({
    queryKey: ['authorization', 'roles'],
    queryFn: getAuthorizationRoles,
  })
  const [editor, setEditor] = useState<{
    role?: AuthorizationRole
    clone?: boolean
  } | null>(null)
  const [members, setMembers] = useState<AuthorizationRole | null>(null)
  const [deleting, setDeleting] = useState<AuthorizationRole | null>(null)
  const { mutation, dialogProps } = useAuthorizationMutation(() =>
    setDeleting(null)
  )
  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>{t('Role management')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='space-y-4 overflow-auto'>
          {catalog.data?.role_management_enabled === false && (
            <p role='status' className='text-muted-foreground text-sm'>
              {t('Role management is disabled until every server is upgraded.')}
            </p>
          )}
          <div className='flex items-center justify-between gap-3'>
            <p className='text-muted-foreground text-sm'>
              {t('Assign one or more roles from the user editor.')}
            </p>
            <Button
              disabled={!catalog.data?.role_management_enabled}
              onClick={() => setEditor({})}
            >
              {t('Create role')}
            </Button>
          </div>
          {(roles.isLoading || catalog.isLoading) && <LoadingState />}
          {(roles.isError || catalog.isError) && (
            <ErrorState
              onRetry={() => {
                void roles.refetch()
                void catalog.refetch()
              }}
            />
          )}
          {roles.data && (
            <StaticDataTable
              data={roles.data}
              getRowKey={(role) => role.key}
              columns={[
                {
                  id: 'name',
                  header: t('Role name'),
                  cell: (role) => (
                    <div>
                      <span className='font-medium'>
                        {getRoleDisplayName(role, t)}
                      </span>
                      <p className='text-muted-foreground text-xs whitespace-normal'>
                        {role.built_in ? t(role.description) : role.description}
                      </p>
                    </div>
                  ),
                },
                {
                  id: 'enabled',
                  header: t('Status'),
                  cell: (role) => (role.enabled ? t('Enabled') : t('Disabled')),
                },
                {
                  id: 'members',
                  header: t('Members'),
                  cell: (role) => (
                    <Button
                      variant='ghost'
                      disabled={role.superuser}
                      onClick={() => setMembers(role)}
                    >
                      {role.member_count}
                    </Button>
                  ),
                },
                {
                  id: 'actions',
                  header: t('Actions'),
                  cell: (role) => (
                    <div className='flex flex-wrap gap-2'>
                      {!role.superuser && (
                        <Button
                          variant='outline'
                          size='sm'
                          disabled={
                            !role.read_only &&
                            !catalog.data?.role_management_enabled
                          }
                          onClick={() => setEditor({ role })}
                        >
                          {role.read_only ? t('View') : t('Edit')}
                        </Button>
                      )}
                      {!role.superuser && (
                        <Button
                          variant='outline'
                          size='sm'
                          disabled={!catalog.data?.role_management_enabled}
                          onClick={() => setEditor({ role, clone: true })}
                        >
                          {t('Copy role')}
                        </Button>
                      )}
                      {!role.read_only && (
                        <Button
                          variant='destructive'
                          size='sm'
                          disabled={
                            role.member_count > 0 ||
                            !catalog.data?.role_management_enabled
                          }
                          onClick={() => setDeleting(role)}
                        >
                          {t('Delete')}
                        </Button>
                      )}
                    </div>
                  ),
                },
              ]}
            />
          )}
        </div>
        {editor && catalog.data && (
          <RoleEditor
            {...editor}
            catalog={catalog.data}
            onClose={() => setEditor(null)}
          />
        )}
        {members && (
          <RoleMembers role={members} onClose={() => setMembers(null)} />
        )}
        <ConfirmDialog
          open={!!deleting}
          onOpenChange={(open) => {
            if (!open) setDeleting(null)
          }}
          title={t('Delete role')}
          desc={t('Delete the unused role {{name}}?', { name: deleting?.name })}
          destructive
          isLoading={mutation.isPending}
          handleConfirm={() => {
            if (deleting) {
              mutation.mutate({
                method: 'DELETE',
                path: `/api/authz/roles/${deleting.key}`,
              })
            }
          }}
        />
        <SecureVerificationDialog {...dialogProps} />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

function RoleMembers(props: { role: AuthorizationRole; onClose: () => void }) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['authorization', 'members', props.role.key],
    queryFn: () => getRoleMembers(props.role.key),
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Role members')}
      description={getRoleDisplayName(props.role, t)}
    >
      {query.isLoading && <LoadingState />}
      {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
      {query.data && (
        <StaticDataTable
          data={query.data}
          getRowKey={(member) => member.id}
          emptyContent={t('No members')}
          columns={[
            { id: 'id', header: t('User ID'), cell: (member) => member.id },
            {
              id: 'username',
              header: t('Username'),
              cell: (member) => member.username,
            },
            {
              id: 'display_name',
              header: t('Display Name'),
              cell: (member) => member.display_name,
            },
          ]}
        />
      )}
    </Dialog>
  )
}
