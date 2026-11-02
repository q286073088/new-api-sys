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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { usePermission } from '@/hooks/use-permission'

import { getWithdrawalDetail } from '../api'
import { useAgentScope } from '../hooks'
import { useAgentFormat } from '../lib/format'
import type { AgentWithdrawal } from '../types'
import { AgentEventKind } from './agent-event-kind'
import { AgentStatus } from './agent-status'
import {
  WithdrawalAction,
  type WithdrawalActionKind,
} from './withdrawal-action'

export function WithdrawalDetailDialog(props: {
  withdrawal: AgentWithdrawal
  onClose: () => void
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const scope = useAgentScope()
  const canRead = usePermission('withdrawal', 'read')
  const canReview = usePermission('withdrawal', 'review')
  const canPay = usePermission('withdrawal', 'pay')
  const [action, setAction] = useState<WithdrawalActionKind>()
  const query = useQuery({
    queryKey: [
      ...scope,
      'withdrawal-detail',
      props.withdrawal.id,
      canRead,
      canPay,
    ],
    queryFn: ({ signal }) => getWithdrawalDetail(props.withdrawal.id, signal),
    enabled: canRead,
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const row = query.data?.withdrawal ?? props.withdrawal
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !action) props.onClose()
      }}
      showCloseButton={!action}
      title={t('Withdrawal details')}
      contentClassName='sm:max-w-4xl'
    >
      <div className='space-y-4'>
        <AgentStatus status={row.status} />
        <dl className='grid grid-cols-1 gap-3 text-sm sm:grid-cols-2'>
          {[
            [t('ID'), row.id],
            [t('User ID'), row.user_id],
            [t('Withdrawal amount'), fmt.money(row.amount_cents)],
            [t('Withdrawal fee'), fmt.money(row.fee_cents)],
            [t('Fee rate'), fmt.rate(row.fee_bps)],
            [t('Net amount'), fmt.money(row.net_cents)],
            [t('Account holder'), row.account_name],
            [t('Bank name'), row.bank_name],
            [t('Bank branch'), row.branch],
            [t('Bank card number'), row.card_number],
            [t('Created At'), fmt.time(row.created_at)],
            [t('Reviewed At'), fmt.time(row.reviewed_at)],
            [t('Reviewer ID'), row.reviewer_id || '—'],
            [t('Paid At'), fmt.time(row.paid_at)],
            [t('Payer ID'), row.payer_id || '—'],
            [t('Bank reference'), row.bank_reference || '—'],
            [t('Reason'), row.reason || '—'],
          ].map(([label, value]) => (
            <div key={String(label)}>
              <dt className='text-muted-foreground'>{label}</dt>
              <dd className='break-all whitespace-pre-wrap'>{value}</dd>
            </div>
          ))}
        </dl>
        {canRead && query.isPending && <LoadingState />}
        {canRead && query.isError && (
          <ErrorState onRetry={() => void query.refetch()} />
        )}
        {canRead && query.data && (
          <>
            <h3 className='font-medium'>{t('Operation history')}</h3>
            <StaticDataTable
              data={query.data.operations}
              getRowKey={(_, i) => i}
              columns={[
                {
                  id: 'kind',
                  header: t('Event type'),
                  cell: (operation) => <AgentEventKind kind={operation.kind} />,
                },
                {
                  id: 'actor',
                  header: t('Actor ID'),
                  cell: (operation) => operation.actor_id,
                },
                {
                  id: 'reference',
                  header: t('Reference ID'),
                  cell: (operation) => operation.reference_id,
                },
                {
                  id: 'detail',
                  header: t('Details'),
                  cell: (operation) => (
                    <span className='break-all whitespace-pre-wrap'>
                      {operation.detail}
                    </span>
                  ),
                },
                {
                  id: 'time',
                  header: t('Created At'),
                  cell: (operation) => fmt.time(operation.created_at),
                },
              ]}
            />
          </>
        )}
        {!action && (
          <div className='flex flex-wrap gap-2'>
            {query.isSuccess &&
              row.status === 'pending_review' &&
              canReview && (
                <>
                  <Button onClick={() => setAction('approve')}>
                    {t('Approve withdrawal')}
                  </Button>
                  <Button
                    variant='destructive'
                    onClick={() => setAction('reject')}
                  >
                    {t('Reject withdrawal')}
                  </Button>
                </>
              )}
            {row.status === 'approved' && canPay && query.isSuccess && (
              <>
                <Button onClick={() => setAction('pay')}>
                  {t('Register payment')}
                </Button>
                <Button variant='destructive' onClick={() => setAction('fail')}>
                  {t('Mark payment failed')}
                </Button>
              </>
            )}
          </div>
        )}
        {action &&
          ((canReview && (action === 'approve' || action === 'reject')) ||
            (canPay && (action === 'pay' || action === 'fail'))) && (
            <WithdrawalAction
              key={action}
              withdrawal={row}
              action={action}
              onDone={props.onClose}
              onCancel={() => setAction(undefined)}
            />
          )}
        {!action && (
          <div className='flex justify-end'>
            <Button variant='outline' onClick={props.onClose}>
              {t('Close')}
            </Button>
          </div>
        )}
      </div>
    </Dialog>
  )
}
