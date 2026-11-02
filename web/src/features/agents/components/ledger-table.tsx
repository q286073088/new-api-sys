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

import { getAgentLedger } from '../api'
import { useAgentFormat } from '../lib/format'
import type { AgentLedger } from '../types'
import { AgentEventKind } from './agent-event-kind'
import { AgentTable } from './agent-table'

export function LedgerTable(props: { admin?: boolean; userId?: number }) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const columns: ColumnDef<AgentLedger>[] = [
    { accessorKey: 'id', header: t('ID') },
    { accessorKey: 'user_id', header: t('User ID') },
    {
      accessorKey: 'kind',
      header: t('Event type'),
      cell: ({ row }) => <AgentEventKind kind={row.original.kind} />,
    },
    { accessorKey: 'event_key', header: t('Event key') },
    {
      id: 'availableDelta',
      header: t('Available change'),
      cell: ({ row }) => fmt.money(row.original.available_delta),
    },
    {
      id: 'frozenDelta',
      header: t('Frozen change'),
      cell: ({ row }) => fmt.money(row.original.frozen_delta),
    },
    {
      id: 'debtDelta',
      header: t('Debt change'),
      cell: ({ row }) => fmt.money(row.original.debt_delta),
    },
    {
      id: 'available',
      header: t('Available balance'),
      cell: ({ row }) => fmt.money(row.original.available_cents),
    },
    {
      id: 'frozen',
      header: t('Frozen balance'),
      cell: ({ row }) => fmt.money(row.original.frozen_cents),
    },
    {
      id: 'debt',
      header: t('Outstanding debt'),
      cell: ({ row }) => fmt.money(row.original.debt_cents),
    },
    { accessorKey: 'reference_id', header: t('Reference ID') },
    { accessorKey: 'actor_id', header: t('Actor ID') },
    {
      id: 'created',
      header: t('Created At'),
      cell: ({ row }) => fmt.time(row.original.created_at),
    },
  ]
  return (
    <AgentTable
      key={props.userId ?? 'all'}
      name={props.admin ? 'admin-ledger' : 'ledger'}
      columns={columns}
      fetchPage={(params) => getAgentLedger(params, props.admin)}
      filters={{ user_id: props.userId }}
    />
  )
}
