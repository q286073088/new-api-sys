/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormField,
  FormControl,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'
import { usePermission } from '@/hooks/use-permission'

import { getAgentLevelOptions, updateAgentMember } from '../api'
import { useAgentMutation, useAgentScope } from '../hooks'
import { decimalToUnits, unitsToDecimal } from '../lib/values'
import type { AgentMember } from '../types'
import { AgentInput, AgentSwitch } from './form-fields'

export function MemberEditor(props: {
  member: AgentMember | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const scope = useAgentScope()
  const canRead = usePermission('agent', 'read')
  const levels = useQuery({
    queryKey: [...scope, 'level-options'],
    queryFn: getAgentLevelOptions,
    enabled: canRead,
  })
  const idInput = z
    .string()
    .regex(/^[1-9]\d*$/, t('Enter a valid positive user or level ID.'))
    .refine(
      (value) => Number.isSafeInteger(Number(value)),
      t('Enter a valid positive user or level ID.')
    )
  const schema = z.object({
    user_id: idInput,
    level_id: idInput,
    override: z.string().refine((value) => {
      const rate = decimalToUnits(value)
      return value.trim() === '' || (rate !== null && rate <= 10000)
    }, t('Enter a percentage from 0 to 100 with at most two decimal places.')),
    enabled: z.boolean(),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: {
      user_id: props.member ? String(props.member.user_id) : '',
      level_id: props.member ? String(props.member.level_id) : '',
      override:
        props.member?.override_rate_bps != null
          ? unitsToDecimal(props.member.override_rate_bps)
          : '',
      enabled: props.member?.enabled ?? true,
    },
  })
  const mutation = useAgentMutation(
    (value: z.infer<typeof schema>, verify) =>
      updateAgentMember(
        Number(value.user_id),
        {
          level_id: Number(value.level_id),
          enabled: value.enabled,
          override_rate_bps:
            value.override.trim() === ''
              ? null
              : decimalToUnits(value.override),
        },
        verify
      ),
    props.onClose
  )
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title={t('Edit agent membership')}
    >
      {canRead && levels.isPending && <LoadingState />}
      {canRead && levels.isError && (
        <ErrorState onRetry={() => void levels.refetch()} />
      )}
      {(!canRead || levels.isSuccess) && (
        <Form {...form}>
          <form
            className='space-y-4'
            onSubmit={form.handleSubmit((value) => mutation.mutate(value))}
          >
            <AgentInput
              control={form.control}
              name='user_id'
              label={t('Agent user ID')}
              inputMode='numeric'
              disabled={!!props.member || mutation.isPending}
            />
            {canRead ? (
              <FormField
                control={form.control}
                name='level_id'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Agent level')}</FormLabel>
                    <FormControl>
                      <NativeSelect {...field} disabled={mutation.isPending}>
                        <NativeSelectOption value=''>
                          {t('Select a level')}
                        </NativeSelectOption>
                        {props.member &&
                          !levels.data?.some(
                            (level) => level.id === props.member?.level_id
                          ) && (
                            <NativeSelectOption
                              value={String(props.member.level_id)}
                            >
                              {props.member.level_id}
                            </NativeSelectOption>
                          )}
                        {levels.data?.map((level) => (
                          <NativeSelectOption
                            key={level.id}
                            value={String(level.id)}
                          >
                            {level.name}
                            {level.enabled ? '' : ` (${t('Disabled')})`}
                          </NativeSelectOption>
                        ))}
                      </NativeSelect>
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            ) : (
              <AgentInput
                control={form.control}
                name='level_id'
                label={t('Level ID')}
                inputMode='numeric'
                disabled={mutation.isPending}
              />
            )}
            <AgentInput
              control={form.control}
              name='override'
              label={t('Override rate (%)')}
              inputMode='decimal'
              disabled={mutation.isPending}
            />
            <p className='text-muted-foreground text-sm'>
              {t(
                'Leave blank to inherit the level rate. Enter 0 to explicitly disable commission for this member.'
              )}
            </p>
            <AgentSwitch
              control={form.control}
              name='enabled'
              label={t('Enabled')}
              disabled={mutation.isPending}
            />
            <div className='flex justify-end'>
              <Button type='submit' disabled={mutation.isPending}>
                {t('Save')}
              </Button>
            </div>
          </form>
        </Form>
      )}
      <SecureVerificationDialog {...mutation.dialogProps} />
    </Dialog>
  )
}
