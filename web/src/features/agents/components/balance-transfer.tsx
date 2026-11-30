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
import { getSelf } from '@/lib/api'
import { formatQuota } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { AuthOperationError } from '@/lib/secure-verification'
import { useAuthStore } from '@/stores/auth-store'

import { getBalanceTransferQuote, transferBalance } from '../api'
import { useAgentScope } from '../hooks'
import { useBalanceTransferRequests } from '../lib/balance-transfer-request'
import { isDefinitiveFinanceRejection } from '../lib/finance-mutation'
import { useAgentFormat } from '../lib/format'
import {
  decimalToUnits,
  moneyInput,
  netAvailableCents,
  unitsToDecimal,
} from '../lib/values'
import type {
  AgentBalanceTransferQuote,
  AgentOverview,
  BalanceTransferRequest,
} from '../types'
import { AgentInput } from './form-fields'

export function BalanceTransfer(props: {
  overview: AgentOverview
  onClose: () => void
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const client = useQueryClient()
  const scope = useAgentScope()
  const requestScope = JSON.stringify(scope)
  const attempt = useBalanceTransferRequests(
    (state) => state.attempts[requestScope]
  )
  const [quote, setQuote] = useState<AgentBalanceTransferQuote | null>(null)
  const available = netAvailableCents(props.overview.account)
  const schema = z.object({
    amount: moneyInput(
      t('Enter an amount within the available balance.'),
      1,
      available
    ),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: {
      amount: attempt ? unitsToDecimal(attempt.amount_cents) : '',
    },
  })
  const verification = useSecureVerification()
  const quotation = useMutation({
    mutationFn: getBalanceTransferQuote,
    retry: false,
    onSuccess: setQuote,
    onError: (error) => handleServerError(error),
  })
  const mutation = useMutation({
    mutationFn: (input: { request: BalanceTransferRequest; retry: boolean }) =>
      transferBalance(input.request, verification.requestVerification),
    retry: false,
    onSuccess: async () => {
      useBalanceTransferRequests.getState().clear(requestScope)
      toast.success(t('Transferred to API balance'))
      await Promise.allSettled([
        client.invalidateQueries({ queryKey: scope }),
        getSelf().then((response) => {
          const auth = useAuthStore.getState().auth
          if (
            auth.user &&
            auth.user.id === scope[1] &&
            auth.session?.sid === scope[2] &&
            response.success &&
            typeof response.data?.quota === 'number'
          ) {
            auth.setUser({ ...auth.user, quota: response.data.quota })
          }
        }),
      ])
      props.onClose()
    },
    onError: (error, input) => {
      if (error instanceof AuthOperationError) {
        if (!input.retry) {
          useBalanceTransferRequests.getState().clear(requestScope)
        }
        if (error.code !== 'AUTH_CANCELLED') handleServerError(error)
      } else {
        if (isDefinitiveFinanceRejection(error, 'AGENT_TRANSFER_REJECTED')) {
          useBalanceTransferRequests.getState().clear(requestScope)
        }
        handleServerError(error)
        void client.invalidateQueries({ queryKey: scope })
      }
      setQuote(null)
    },
  })
  const busy = mutation.isPending || quotation.isPending
  const blocked = props.overview.account.debt_cents > 0 || available <= 0
  const submit = () => {
    if (!quote) return
    const request = useBalanceTransferRequests
      .getState()
      .confirm(requestScope, quote)
    mutation.mutate({ request, retry: !!attempt })
  }
  return (
    <Dialog
      open
      title={t('Transfer to API balance')}
      showCloseButton={!busy}
      onOpenChange={(open) => {
        if (!open && !busy) props.onClose()
      }}
    >
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((value) => {
            const cents = decimalToUnits(value.amount)
            if (cents !== null) quotation.mutate(cents)
          })}
        >
          <AgentInput
            control={form.control}
            name='amount'
            label={t('Transfer amount (CNY)')}
            inputMode='decimal'
            disabled={!!attempt || busy}
          />
          <p className='text-muted-foreground text-sm'>
            {t('Available: {{amount}}', { amount: fmt.money(available) })}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Conversions use the base recharge rate without recharge discounts.'
            )}
          </p>
          {attempt && (
            <p role='status' className='text-sm'>
              {t(
                'The previous transfer has no confirmed result. Retry the same transfer to avoid a duplicate credit.'
              )}
            </p>
          )}
          <div className='flex justify-end gap-2'>
            <Button
              type='button'
              variant='outline'
              disabled={busy}
              onClick={props.onClose}
            >
              {t('Close')}
            </Button>
            {attempt ? (
              <Button
                type='button'
                disabled={busy}
                onClick={() => setQuote(attempt)}
              >
                {t('Retry same transfer')}
              </Button>
            ) : (
              <Button type='submit' disabled={blocked || busy}>
                {t('Continue')}
              </Button>
            )}
          </div>
        </form>
      </Form>
      <ConfirmDialog
        open={quote !== null}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setQuote(null)
        }}
        title={t('Confirm balance transfer')}
        desc={t(
          'Transfer {{amount}} to API balance ({{quota}}) using a {{rate}} conversion multiplier?',
          {
            amount: fmt.money(quote?.amount_cents ?? 0),
            quota: formatQuota(quote?.quota ?? 0),
            rate: fmt.rate(quote?.conversion_rate_bps ?? 10000),
          }
        )}
        handleConfirm={submit}
        isLoading={mutation.isPending}
      />
      <SecureVerificationDialog {...verification.dialogProps} />
    </Dialog>
  )
}
