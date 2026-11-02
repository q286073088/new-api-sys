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
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'
import { formatTimestampForInput, parseTimestampFromInput } from '@/lib/format'

import { failWithdrawal, payWithdrawal, reviewWithdrawal } from '../api'
import { useAgentMutation } from '../hooks'
import { useAgentFormat } from '../lib/format'
import type { AgentWithdrawal } from '../types'
import { AgentInput } from './form-fields'

export type WithdrawalActionKind = 'approve' | 'reject' | 'pay' | 'fail'

export function WithdrawalAction(props: {
  withdrawal: AgentWithdrawal
  action: WithdrawalActionKind
  onDone: () => void
  onCancel: () => void
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const [confirm, setConfirm] = useState(false)
  const required = t('This field is required')
  const reasonRequired = props.action === 'reject' || props.action === 'fail'
  const schema = z.object({
    reason: z
      .string()
      .trim()
      .max(500, t('Use at most {{count}} characters.', { count: 500 }))
      .refine((value) => !reasonRequired || value.length > 0, required),
    bank_reference: z
      .string()
      .trim()
      .max(200, t('Use at most {{count}} characters.', { count: 200 }))
      .refine((value) => props.action !== 'pay' || value.length > 0, required),
    paid_at: z.string().refine((value) => {
      if (props.action !== 'pay') return true
      const seconds = parseTimestampFromInput(value)
      return (
        Number.isSafeInteger(seconds) &&
        seconds >= props.withdrawal.created_at &&
        seconds <= Math.floor(Date.now() / 1000)
      )
    }, t('Enter the actual payment time between application creation and now.')),
  })
  const now = new Date()
  const paidAt = `${formatTimestampForInput(Math.floor(now.getTime() / 1000))}:${String(now.getSeconds()).padStart(2, '0')}`
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { reason: '', bank_reference: '', paid_at: paidAt },
  })
  const mutation = useAgentMutation(
    async (value: z.infer<typeof schema>, verify) => {
      const id = props.withdrawal.id
      if (props.action === 'pay') {
        await payWithdrawal(
          id,
          {
            bank_reference: value.bank_reference,
            paid_at: parseTimestampFromInput(value.paid_at),
          },
          verify
        )
      } else if (props.action === 'fail') {
        await failWithdrawal(id, value.reason, verify)
      } else {
        await reviewWithdrawal(
          id,
          { approve: props.action === 'approve', reason: value.reason },
          verify
        )
      }
    },
    props.onDone
  )
  let label = t('Approve withdrawal')
  if (props.action === 'reject') label = t('Reject withdrawal')
  if (props.action === 'pay') label = t('Register payment')
  if (props.action === 'fail') label = t('Mark payment failed')
  return (
    <div className='space-y-3 border-t pt-4'>
      <h3 className='font-medium'>{label}</h3>
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit(() => setConfirm(true))}
        >
          {props.action === 'pay' ? (
            <>
              <AgentInput
                control={form.control}
                name='bank_reference'
                label={t('Bank reference')}
                disabled={mutation.isPending}
                maxLength={200}
              />
              <AgentInput
                control={form.control}
                name='paid_at'
                label={t('Actual payment time')}
                type='datetime-local'
                step={1}
                disabled={mutation.isPending}
              />
              <p className='text-muted-foreground text-sm'>
                {t(
                  'Only register a payment after confirming the bank transfer succeeded.'
                )}
              </p>
            </>
          ) : (
            <AgentInput
              control={form.control}
              name='reason'
              label={t('Reason')}
              disabled={mutation.isPending}
              maxLength={500}
            />
          )}
          <div className='flex flex-wrap justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              onClick={props.onCancel}
              disabled={mutation.isPending}
            >
              {t('Cancel')}
            </Button>
            <Button type='submit' disabled={mutation.isPending}>
              {label}
            </Button>
          </div>
        </form>
      </Form>
      <ConfirmDialog
        open={confirm}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setConfirm(false)
        }}
        title={label}
        desc={t('Confirm this operation for withdrawal #{{id}} ({{amount}})?', {
          id: props.withdrawal.id,
          amount: fmt.money(props.withdrawal.amount_cents),
        })}
        destructive={props.action === 'reject' || props.action === 'fail'}
        isLoading={mutation.isPending}
        handleConfirm={() => {
          void form.handleSubmit((value) => mutation.mutate(value))()
        }}
      />
      <SecureVerificationDialog {...mutation.dialogProps} />
    </div>
  )
}
