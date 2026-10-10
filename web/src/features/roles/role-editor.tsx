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
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Dialog } from '@/components/dialog'
import { PermissionMatrix } from '@/components/permission-matrix'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'
import {
  normalizeAdminPermissions,
  type PermissionCatalog,
} from '@/lib/admin-permissions'

import { type AuthorizationRole, useAuthorizationMutation } from './api'

const schema = z.object({
  name: z.string().trim().min(1, 'Role name is required').max(100),
  description: z.string().trim().max(2000),
  enabled: z.boolean(),
  grants: z.record(z.string(), z.record(z.string(), z.boolean())),
})

export function RoleEditor(props: {
  role?: AuthorizationRole
  clone?: boolean
  catalog: PermissionCatalog
  onClose: () => void
}) {
  const { t } = useTranslation()
  const readOnly = !!props.role?.read_only && !props.clone
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: props.clone
        ? `${props.role?.name ?? ''} ${t('Copy')}`
        : (props.role?.name ?? ''),
      description: props.role?.description ?? '',
      enabled: props.clone || props.role?.enabled !== false,
      grants: normalizeAdminPermissions(props.role?.grants, props.catalog),
    },
  })
  const { mutation, dialogProps } = useAuthorizationMutation(props.onClose)
  const submit = (data: z.infer<typeof schema>) => {
    if (readOnly) return
    if (props.clone && props.role) {
      mutation.mutate({
        method: 'POST',
        path: `/api/authz/roles/${props.role.key}/clone`,
        payload: { name: data.name },
      })
    } else {
      mutation.mutate({
        method: props.role ? 'PUT' : 'POST',
        path: props.role
          ? `/api/authz/roles/${props.role.key}`
          : '/api/authz/roles',
        payload: { ...data, sort: props.role?.sort ?? 0 },
      })
    }
  }
  let title = t('Create role')
  if (props.role) title = t('Edit role')
  if (readOnly) title = t('Role permissions')
  if (props.clone) title = t('Copy role')
  return (
    <>
      <Dialog
        open
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) props.onClose()
        }}
        title={title}
        description={t(
          'Enabled roles are combined. Module permissions cover all business data.'
        )}
        contentClassName='sm:max-w-4xl'
        footer={
          <>
            <Button
              variant='outline'
              onClick={props.onClose}
              disabled={mutation.isPending}
            >
              {t('Close')}
            </Button>
            {!readOnly && (
              <Button
                form='role-form'
                type='submit'
                disabled={mutation.isPending}
              >
                {mutation.isPending ? t('Saving...') : t('Save changes')}
              </Button>
            )}
          </>
        }
      >
        <Form {...form}>
          <form
            id='role-form'
            className='space-y-4'
            onSubmit={form.handleSubmit(submit)}
          >
            <FormField
              control={form.control}
              name='name'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Role name')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      disabled={readOnly || mutation.isPending}
                      maxLength={100}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='description'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Description')}</FormLabel>
                  <FormControl>
                    <Textarea
                      {...field}
                      disabled={readOnly || props.clone || mutation.isPending}
                      maxLength={2000}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <FormItem className='flex items-center gap-3'>
                  <FormLabel>{t('Enabled')}</FormLabel>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                      disabled={readOnly || props.clone || mutation.isPending}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='grants'
              render={({ field }) => (
                <FormItem>
                  <PermissionMatrix
                    catalog={props.catalog}
                    value={field.value}
                    onChange={field.onChange}
                    disabled={readOnly || props.clone || mutation.isPending}
                  />
                  <FormMessage />
                </FormItem>
              )}
            />
          </form>
        </Form>
      </Dialog>
      <SecureVerificationDialog {...dialogProps} />
    </>
  )
}
