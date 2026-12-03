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
import { useTranslation } from 'react-i18next'

import { formatQuota } from '@/lib/format'

import { getBalanceTransfers } from '../api'
import { useAgentFormat } from '../lib/format'
import type { AgentBalanceTransfer } from '../types'
import { AgentTable } from './agent-table'

export function BalanceTransferTable() {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const columns: ColumnDef<AgentBalanceTransfer>[] = [
    { accessorKey: 'id', header: t('ID') },
    {
      accessorKey: 'amount_cents',
      header: t('Transfer amount (CNY)'),
      cell: ({ row }) => fmt.money(row.original.amount_cents),
    },
    {
      accessorKey: 'quota',
      header: t('API balance credited'),
      cell: ({ row }) => formatQuota(row.original.quota),
    },
    {
      accessorKey: 'conversion_rate_bps',
      header: t('Conversion multiplier'),
      cell: ({ row }) => fmt.rate(row.original.conversion_rate_bps || 10000),
    },
    { accessorKey: 'base_price', header: t('Base recharge price (CNY)') },
    { accessorKey: 'quota_per_unit', header: t('Quota per recharge unit') },
    {
      accessorKey: 'created_at',
      header: t('Created At'),
      cell: ({ row }) => fmt.time(row.original.created_at),
    },
  ]
  return (
    <AgentTable
      name='balance-transfers'
      columns={columns}
      fetchPage={getBalanceTransfers}
    />
  )
}
