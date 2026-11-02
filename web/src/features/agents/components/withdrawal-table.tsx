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
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'

import { cancelWithdrawal, getAgentWithdrawals } from '../api'
import { useAgentMutation } from '../hooks'
import { useAgentFormat } from '../lib/format'
import { maskBankCard } from '../lib/values'
import type { AgentWithdrawal, WithdrawalStatus } from '../types'
import { AgentStatus } from './agent-status'
import { AgentTable } from './agent-table'

export function WithdrawalTable(props: {
  admin?: boolean
  userId?: number
  onDetails?: (withdrawal: AgentWithdrawal) => void
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const [status, setStatus] = useState<WithdrawalStatus | ''>('')
  const [cancel, setCancel] = useState<AgentWithdrawal | null>(null)
  const mutation = useAgentMutation(cancelWithdrawal, () => setCancel(null))
  const columns: ColumnDef<AgentWithdrawal>[] = [
    { accessorKey: 'id', header: t('ID') },
    { accessorKey: 'user_id', header: t('User ID') },
    {
      id: 'amount',
      header: t('Withdrawal amount'),
      cell: ({ row }) => fmt.money(row.original.amount_cents),
    },
    {
      id: 'fee',
      header: t('Withdrawal fee'),
      cell: ({ row }) => fmt.money(row.original.fee_cents),
    },
    {
      id: 'net',
      header: t('Net amount'),
      cell: ({ row }) => fmt.money(row.original.net_cents),
    },
    {
      id: 'status',
      header: t('Status'),
      cell: ({ row }) => <AgentStatus status={row.original.status} />,
    },
    { accessorKey: 'bank_name', header: t('Bank name') },
    {
      id: 'card',
      header: t('Bank card number'),
      cell: ({ row }) => maskBankCard(row.original.card_number),
    },
    {
      id: 'created',
      header: t('Created At'),
      cell: ({ row }) => fmt.time(row.original.created_at),
    },
    {
      id: 'paid',
      header: t('Paid At'),
      cell: ({ row }) => fmt.time(row.original.paid_at),
    },
    { accessorKey: 'bank_reference', header: t('Bank reference') },
    { accessorKey: 'reason', header: t('Reason') },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) => (
        <div className='flex gap-2'>
          {props.admin && (
            <Button
              size='sm'
              variant='outline'
              onClick={() => props.onDetails?.(row.original)}
            >
              {t('Details')}
            </Button>
          )}
          {!props.admin && row.original.status === 'pending_review' && (
            <Button
              size='sm'
              variant='outline'
              onClick={() => setCancel(row.original)}
            >
              {t('Cancel withdrawal')}
            </Button>
          )}
        </div>
      ),
    },
  ]
  return (
    <div className='space-y-3'>
      <NativeSelect
        aria-label={t('Withdrawal status')}
        value={status}
        onChange={(e) => setStatus(e.target.value as WithdrawalStatus | '')}
      >
        <NativeSelectOption value=''>{t('All statuses')}</NativeSelectOption>
        <NativeSelectOption value='pending_review'>
          {t('Pending review')}
        </NativeSelectOption>
        <NativeSelectOption value='approved'>
          {t('Approved')}
        </NativeSelectOption>
        <NativeSelectOption value='paid'>{t('Paid')}</NativeSelectOption>
        <NativeSelectOption value='rejected'>
          {t('Rejected')}
        </NativeSelectOption>
        <NativeSelectOption value='cancelled'>
          {t('Cancelled')}
        </NativeSelectOption>
        <NativeSelectOption value='failed'>{t('Failed')}</NativeSelectOption>
      </NativeSelect>
      <AgentTable
        key={String(props.userId) + status}
        name={props.admin ? 'admin-withdrawals' : 'withdrawals'}
        columns={columns}
        fetchPage={(params) => getAgentWithdrawals(params, props.admin)}
        filters={{ user_id: props.userId, status: status || undefined }}
      />
      <ConfirmDialog
        open={!!cancel}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setCancel(null)
        }}
        title={t('Cancel withdrawal')}
        desc={t('Cancel this pending withdrawal and release the frozen funds?')}
        handleConfirm={() => {
          if (cancel) mutation.mutate(cancel.id)
        }}
        isLoading={mutation.isPending}
      />
    </div>
  )
}
