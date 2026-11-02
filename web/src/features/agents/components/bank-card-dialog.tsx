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
import { Form } from '@/components/ui/form'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'

import { getBankCard, saveBankCard } from '../api'
import { useAgentMutation, useAgentScope } from '../hooks'
import type { BankCard } from '../types'
import { AgentInput } from './form-fields'

function BankCardForm(props: { card: BankCard | null; onClose: () => void }) {
  const { t } = useTranslation()
  const required = t('This field is required')
  const schema = z.object({
    account_name: z
      .string()
      .trim()
      .min(1, required)
      .max(100, t('Use at most {{count}} characters.', { count: 100 })),
    bank_name: z
      .string()
      .trim()
      .min(1, required)
      .max(100, t('Use at most {{count}} characters.', { count: 100 })),
    branch: z
      .string()
      .trim()
      .min(1, required)
      .max(200, t('Use at most {{count}} characters.', { count: 200 })),
    card_number: z
      .string()
      .trim()
      .regex(
        /^\d{12,32}$/,
        t('Enter a bank card number with 12 to 32 digits.')
      ),
  })
  const form = useForm<BankCard>({
    resolver: zodResolver(schema),
    defaultValues: props.card ?? {
      account_name: '',
      bank_name: '',
      branch: '',
      card_number: '',
    },
  })
  const mutation = useAgentMutation(saveBankCard, props.onClose)
  return (
    <>
      <SecureVerificationDialog {...mutation.dialogProps} />
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((value) => mutation.mutate(value))}
          autoComplete='off'
        >
          <AgentInput
            control={form.control}
            name='account_name'
            label={t('Account holder')}
            disabled={mutation.isPending}
            maxLength={100}
          />
          <AgentInput
            control={form.control}
            name='bank_name'
            label={t('Bank name')}
            disabled={mutation.isPending}
            maxLength={100}
          />
          <AgentInput
            control={form.control}
            name='branch'
            label={t('Bank branch')}
            disabled={mutation.isPending}
            maxLength={200}
          />
          <AgentInput
            control={form.control}
            name='card_number'
            label={t('Bank card number')}
            disabled={mutation.isPending}
            inputMode='numeric'
            maxLength={32}
          />
          <p className='text-muted-foreground text-sm'>
            {t(
              'Future withdrawals use these bank details. Existing applications keep their original bank details.'
            )}
          </p>
          <div className='flex justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              disabled={mutation.isPending}
              onClick={props.onClose}
            >
              {t('Cancel')}
            </Button>
            <Button type='submit' disabled={mutation.isPending}>
              {t('Save')}
            </Button>
          </div>
        </form>
      </Form>
    </>
  )
}

/** Mounted only while open: full card details never outlive this dialog. */
export function BankCardDialog(props: { onClose: () => void }) {
  const { t } = useTranslation()
  const scope = useAgentScope()
  const query = useQuery({
    queryKey: [...scope, 'bank-card'],
    queryFn: ({ signal }) => getBankCard(signal),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Bank card')}
    >
      {query.isPending && <LoadingState />}
      {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
      {query.isSuccess && (
        <BankCardForm card={query.data} onClose={props.onClose} />
      )}
    </Dialog>
  )
}
