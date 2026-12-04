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
import dayjs from 'dayjs'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import { getAgentCommissions } from '../api'
import { useAgentFormat } from '../lib/format'
import type { AgentCommission } from '../types'
import { AgentStatus } from './agent-status'
import { AgentTable } from './agent-table'
import { CommissionDetail } from './commission-detail'

function defaultCommissionDateRange(admin?: boolean) {
  if (!admin) {
    return { from: '', to: '' }
  }
  const now = dayjs()
  return {
    from: now.subtract(1, 'month').startOf('day').format('YYYY-MM-DDTHH:mm'),
    to: now.format('YYYY-MM-DDTHH:mm'),
  }
}

function toUnixTimestamp(value: string): number | undefined {
  if (!value) return undefined
  const parsed = dayjs(value)
  if (!parsed.isValid()) return undefined
  return Math.floor(parsed.valueOf() / 1000)
}

function formatUserLabel(
  name: string | undefined,
  id: number,
  formatId: (v: number) => string
) {
  if (name) {
    return `${name} (#${formatId(id)})`
  }
  return formatId(id)
}

export function CommissionTable(props: { admin?: boolean; userId?: number }) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const baseId = useId()
  const [selected, setSelected] = useState<AgentCommission | null>(null)
  const [dateRange, setDateRange] = useState(() =>
    defaultCommissionDateRange(props.admin)
  )
  const columns: ColumnDef<AgentCommission>[] = [
    { accessorKey: 'id', header: t('ID') },
    { accessorKey: 'trade_no', header: t('Trade number') },
    {
      id: 'agent_user',
      header: t('Agent user ID'),
      cell: ({ row }) =>
        formatUserLabel(
          row.original.agent_name,
          row.original.user_id,
          fmt.number
        ),
    },
    {
      id: 'paying_user',
      header: t('Paying user ID'),
      cell: ({ row }) =>
        formatUserLabel(
          row.original.invitee_name,
          row.original.invitee_id,
          fmt.number
        ),
    },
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
  const toolbar = (
    <div className='flex flex-wrap items-end gap-3'>
      <div className='w-44 space-y-1'>
        <Label htmlFor={`${baseId}-from`}>{t('Start time')}</Label>
        <Input
          id={`${baseId}-from`}
          type='datetime-local'
          value={dateRange.from}
          onChange={(event) =>
            setDateRange((current) => ({
              ...current,
              from: event.target.value,
            }))
          }
        />
      </div>
      <div className='w-44 space-y-1'>
        <Label htmlFor={`${baseId}-to`}>{t('End time')}</Label>
        <Input
          id={`${baseId}-to`}
          type='datetime-local'
          value={dateRange.to}
          onChange={(event) =>
            setDateRange((current) => ({
              ...current,
              to: event.target.value,
            }))
          }
        />
      </div>
      <Button
        type='button'
        variant='outline'
        size='sm'
        onClick={() => setDateRange(defaultCommissionDateRange(props.admin))}
      >
        {t('Reset')}
      </Button>
    </div>
  )
  return (
    <>
      <AgentTable
        key={props.userId ?? 'all'}
        name={props.admin ? 'admin-commissions' : 'commissions'}
        columns={columns}
        fetchPage={(params) => getAgentCommissions(params, props.admin)}
        filters={{
          user_id: props.userId,
          start_timestamp: toUnixTimestamp(dateRange.from),
          end_timestamp: toUnixTimestamp(dateRange.to),
        }}
        toolbar={toolbar}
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
