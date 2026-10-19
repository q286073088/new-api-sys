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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { usePermission } from '@/hooks/use-permission'

import { USER_ROLE, isUserDeleted } from '../constants'
import { USER_BINDING_FIELDS } from '../lib/user-bindings'
import type { User } from '../types'
import { UserBindingDialog } from './dialogs/user-binding-dialog'
import { useUsers } from './users-provider'

export function UserBindingsCell(props: { user: User }) {
  const { t } = useTranslation()
  const canSecurity = usePermission('user', 'security')
  const { triggerRefresh } = useUsers()
  const [open, setOpen] = useState(false)
  const accounts: Array<{ key: string; label: string; value: string }> =
    USER_BINDING_FIELDS.flatMap((binding) => {
      const value = props.user[binding.field]
      return binding.key !== 'email' && value
        ? [{ key: binding.key, label: binding.label, value }]
        : []
    })
  for (const binding of props.user.oauth_bindings ?? []) {
    accounts.push({
      key: `oauth_${binding.provider_id}`,
      label: binding.provider_name || String(binding.provider_id),
      value: binding.provider_user_id,
    })
  }
  const canManage =
    canSecurity &&
    props.user.role !== USER_ROLE.ROOT &&
    !isUserDeleted(props.user)

  return (
    <>
      <Button
        variant='ghost'
        size='sm'
        className='-ml-2 h-auto max-w-full justify-start py-1 text-start font-normal disabled:opacity-100'
        aria-label={`${t('Manage Bindings')}: ${props.user.username}`}
        disabled={!canManage}
        onClick={() => setOpen(true)}
      >
        {accounts.length > 0 ? (
          <span className='flex min-w-0 flex-col gap-1'>
            {accounts.map((account) => (
              <span
                key={account.key}
                className='truncate text-xs'
                title={`${account.label}: ${account.value}`}
              >
                <span className='font-medium'>{account.label}</span>
                {': '}
                {account.value}
              </span>
            ))}
          </span>
        ) : (
          <span className='text-muted-foreground'>{t('Not bound')}</span>
        )}
      </Button>
      {open && canManage && (
        <UserBindingDialog
          open={open}
          onOpenChange={setOpen}
          userId={props.user.id}
          onUnbindSuccess={triggerRefresh}
        />
      )}
    </>
  )
}
