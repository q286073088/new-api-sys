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

import { Button } from '@/components/ui/button'

import { getAgentCommissions } from '../api'
import { useAgentFormat } from '../lib/format'
import type { AgentCommission } from '../types'
import { AgentStatus } from './agent-status'
import { AgentTable } from './agent-table'
import { CommissionDetail } from './commission-detail'

export function CommissionTable(props: { admin?: boolean; userId?: number }) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const [selected, setSelected] = useState<AgentCommission | null>(null)
  const columns: ColumnDef<AgentCommission>[] = [
    { accessorKey: 'id', header: t('ID') },
    { accessorKey: 'trade_no', header: t('Trade number') },
    { accessorKey: 'user_id', header: t('Agent user ID') },
    { accessorKey: 'invitee_id', header: t('Paying user ID') },
    {
      id: 'paid',
      header: t('Paid amount'),
      cell: ({ row }) => fmt.money(row.original.paid_cents),
    },
    {
      id: 'rate',
      header: t('Commission rate'),
      cell: ({ row }) => fmt.rate(row.original.rate_bps),
    },
    {
      id: 'amount',
      header: t('Commission amount'),
      cell: ({ row }) => fmt.money(row.original.amount_cents),
    },
    {
      id: 'status',
      header: t('Status'),
      cell: ({ row }) => <AgentStatus status={row.original.status} />,
    },
    {
      id: 'available',
      header: t('Available At'),
      cell: ({ row }) => fmt.time(row.original.available_at),
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) => (
        <Button
          size='sm'
          variant='outline'
          onClick={() => setSelected(row.original)}
        >
          {t('Details')}
        </Button>
      ),
    },
  ]
  return (
    <>
      <AgentTable
        key={props.userId ?? 'all'}
        name={props.admin ? 'admin-commissions' : 'commissions'}
        columns={columns}
        fetchPage={(params) => getAgentCommissions(params, props.admin)}
        filters={{ user_id: props.userId }}
      />
      {selected && (
        <CommissionDetail
          commission={selected}
          onClose={() => setSelected(null)}
        />
      )}
    </>
  )
}
