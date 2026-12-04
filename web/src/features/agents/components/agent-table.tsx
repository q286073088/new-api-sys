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
import {
  getCoreRowModel,
  useReactTable,
  type ColumnDef,
} from '@tanstack/react-table'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePagination, DataTableView } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'

import { useAgentScope } from '../hooks'
import type { AgentListParams, AgentPage } from '../types'

const EMPTY: never[] = []

/** One-based server pagination; filters create a fresh table via the caller's key. */
export function AgentTable<T extends { id?: number; user_id?: number }>(props: {
  name: string
  columns: ColumnDef<T>[]
  fetchPage: (params: AgentListParams) => Promise<AgentPage<T>>
  filters?: Pick<
    AgentListParams,
    'user_id' | 'status' | 'start_timestamp' | 'end_timestamp'
  >
  toolbar?: ReactNode
}) {
  const { t } = useTranslation()
  const scope = useAgentScope()
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 20 })
  const filtersKey = JSON.stringify(props.filters ?? null)
  useEffect(() => {
    setPagination((current) =>
      current.pageIndex === 0 ? current : { ...current, pageIndex: 0 }
    )
  }, [filtersKey])
  const query = useQuery({
    queryKey: [...scope, props.name, props.filters, pagination],
    queryFn: () =>
      props.fetchPage({
        page: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        ...props.filters,
      }),
  })
  const table = useReactTable({
    data: query.data?.items ?? EMPTY,
    columns: props.columns,
    getCoreRowModel: getCoreRowModel(),
    getRowId: (row) => String(row.id ?? row.user_id),
    manualPagination: true,
    rowCount: query.data?.total ?? 0,
    state: { pagination },
    onPaginationChange: setPagination,
    enableSorting: false,
  })
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  return (
    <div className='min-w-0 space-y-3'>
      <div className='flex flex-wrap items-end justify-between gap-3'>
        <div className='min-w-0 flex-1'>{props.toolbar}</div>
        <Button
          variant='outline'
          size='sm'
          onClick={() => void query.refetch()}
          disabled={query.isFetching}
        >
          {t('Refresh')}
        </Button>
      </div>
      <DataTableView
        table={table}
        isLoading={query.isLoading}
        emptyTitle={t('No Data')}
        tableContainerClassName='overflow-x-auto'
        tableClassName='min-w-[840px]'
      />
      <DataTablePagination table={table} compact />
    </div>
  )
}
