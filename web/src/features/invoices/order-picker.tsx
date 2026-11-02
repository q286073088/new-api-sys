/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePagination } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'

import { getEligibleInvoiceOrders, type InvoiceOrder } from './api'
import { InvoiceOrderTable } from './order-table'

export function InvoiceOrderPicker(props: {
  userId: number | undefined
  selected: Record<number, InvoiceOrder>
  disabled: boolean
  onToggle: (order: InvoiceOrder, checked: boolean) => void
}) {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 10 })
  const query = useQuery({
    queryKey: ['invoice-eligible-orders', props.userId, pagination],
    queryFn: ({ signal }) =>
      getEligibleInvoiceOrders(
        pagination.pageIndex + 1,
        pagination.pageSize,
        signal
      ),
  })
  const items = query.data?.items ?? []
  const table = useReactTable({
    columns: [],
    data: items,
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: query.data?.total ?? 0,
    state: { pagination },
    onPaginationChange: setPagination,
  })
  return (
    <section
      className='min-w-0 space-y-3'
      aria-label={t('Eligible top-up orders')}
    >
      <div className='space-y-1'>
        <h3 className='text-sm font-medium'>{t('Eligible top-up orders')}</h3>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Select up to {{count}} paid orders. The invoice amount is calculated automatically.',
            { count: 100 }
          )}
        </p>
      </div>
      {query.isPending && <LoadingState />}
      {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
      {query.data && (
        <>
          {items.length === 0 ? (
            <EmptyState title={t('No eligible top-up orders')} bordered />
          ) : (
            <div className='max-h-72 min-h-0 overflow-y-auto overscroll-contain'>
              <InvoiceOrderTable
                orders={items}
                selected={props.selected}
                disabled={props.disabled || query.isFetching}
                onToggle={props.onToggle}
              />
            </div>
          )}
          <DataTablePagination table={table} compact />
        </>
      )}
    </section>
  )
}
