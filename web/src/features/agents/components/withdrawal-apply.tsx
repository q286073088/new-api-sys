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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import axios from 'axios'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { handleServerError } from '@/lib/handle-server-error'
import { AuthOperationError } from '@/lib/secure-verification'

import { applyWithdrawal } from '../api'
import { useAgentScope } from '../hooks'
import { useAgentFormat } from '../lib/format'
import {
  decimalToUnits,
  moneyInput,
  netAvailableCents,
  unitsToDecimal,
} from '../lib/values'
import {
  useWithdrawalRequests,
  type WithdrawalRequest,
} from '../lib/withdrawal-request'
import type { AgentOverview } from '../types'
import { AgentInput } from './form-fields'

export function WithdrawalApply(props: {
  overview: AgentOverview
  onClose: () => void
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const client = useQueryClient()
  const scope = useAgentScope()
  const requestScope = JSON.stringify(scope)
  const attempt = useWithdrawalRequests((state) => state.attempts[requestScope])
  const [confirmAmount, setConfirmAmount] = useState<number | null>(null)
  const overview = props.overview
  const availableCents = netAvailableCents(overview.account)
  const schema = z.object({
    amount: moneyInput(
      t('Enter an amount within the withdrawal limits.'),
      overview.settings.minimum_withdrawal_cents,
      availableCents
    ),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: {
      amount: attempt ? unitsToDecimal(attempt.amount_cents) : '',
    },
  })
  const verification = useSecureVerification()
  const mutation = useMutation({
    mutationFn: (input: { request: WithdrawalRequest; retry: boolean }) =>
      applyWithdrawal(input.request, verification.requestVerification),
    retry: false,
    onSuccess: () => {
      useWithdrawalRequests.getState().clear(requestScope)
      toast.success(t('Withdrawal submitted'))
      void client.invalidateQueries({ queryKey: scope })
      props.onClose()
    },
    onError: (error, input) => {
      if (error instanceof AuthOperationError) {
        if (!input.retry) useWithdrawalRequests.getState().clear(requestScope)
        setConfirmAmount(null)
        if (error.code !== 'AUTH_CANCELLED') handleServerError(error)
        return
      }
      // A definitive business rejection is safe to edit. Every other failure is
      // ambiguous (including proxy/server errors): preserve the UUID + amount.
      if (
        !input.retry &&
        ((error instanceof Error &&
          error.cause &&
          typeof error.cause === 'object' &&
          'success' in error.cause &&
          error.cause.success === false) ||
          (axios.isAxiosError(error) &&
            error.response &&
            error.response.status >= 400 &&
            error.response.status < 500 &&
            error.response.data?.success === false))
      ) {
        useWithdrawalRequests.getState().clear(requestScope)
      }
      handleServerError(error)
      setConfirmAmount(null)
      void client.invalidateQueries({ queryKey: scope })
    },
  })
  const blocked =
    overview.account.debt_cents > 0 ||
    availableCents <= 0 ||
    !overview.settings.enabled
  const submit = () => {
    if (confirmAmount === null) return
    const payload = useWithdrawalRequests
      .getState()
      .confirm(requestScope, confirmAmount)
    mutation.mutate({ request: payload, retry: !!attempt })
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title={t('Apply for withdrawal')}
      showCloseButton={!mutation.isPending}
    >
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((value) =>
            setConfirmAmount(decimalToUnits(value.amount))
          )}
        >
          <AgentInput
            control={form.control}
            name='amount'
            label={t('Withdrawal amount (CNY)')}
            inputMode='decimal'
            disabled={!!attempt || mutation.isPending}
          />
          <p className='text-muted-foreground text-sm'>
            {t(
              'Available: {{amount}}; minimum: {{minimum}}; fee rate: {{rate}}.',
              {
                amount: fmt.money(availableCents),
                minimum: fmt.money(overview.settings.minimum_withdrawal_cents),
                rate: fmt.rate(overview.settings.withdrawal_fee_bps),
              }
            )}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'The server confirms the final fee and net amount. Ensure your bank details are correct before applying.'
            )}
          </p>
          {attempt && (
            <p role='status' className='text-sm'>
              {t(
                'The previous request has no confirmed result. Retry the same withdrawal to avoid a duplicate application.'
              )}
            </p>
          )}
          {blocked && (
            <p role='alert' className='text-destructive text-sm'>
              {t('New withdrawals are currently unavailable.')}
            </p>
          )}
          <div className='flex justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              disabled={mutation.isPending}
              onClick={props.onClose}
            >
              {t('Close')}
            </Button>
            {attempt ? (
              <Button
                type='button'
                disabled={mutation.isPending}
                onClick={() => setConfirmAmount(attempt.amount_cents)}
              >
                {t('Retry same withdrawal')}
              </Button>
            ) : (
              <Button type='submit' disabled={blocked || mutation.isPending}>
                {t('Continue')}
              </Button>
            )}
          </div>
        </form>
      </Form>
      <ConfirmDialog
        open={confirmAmount !== null}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setConfirmAmount(null)
        }}
        title={t('Confirm withdrawal')}
        desc={t('Submit a withdrawal of {{amount}} to your saved bank card?', {
          amount: fmt.money(confirmAmount ?? 0),
        })}
        handleConfirm={submit}
        isLoading={mutation.isPending}
      />
      <SecureVerificationDialog {...verification.dialogProps} />
    </Dialog>
  )
}
