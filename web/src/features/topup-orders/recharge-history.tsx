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
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

import { useTopupOrders, type TopupOrder } from './api'
import { formatPaidAmount } from './paid-amount'
import { PaidTotals } from './paid-totals'

export function UserRechargeHistory(props: { userId: number }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 10 })
  const query = useTopupOrders(pagination.pageIndex + 1, pagination.pageSize, {
    user_id: props.userId,
    status: 'success',
  })
  const orders = query.data?.items ?? []
  const table = useReactTable({
    data: orders,
    columns: [],
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: query.data?.total ?? 0,
    state: { pagination },
    onPaginationChange: setPagination,
  })
  const columns: StaticDataTableColumn<TopupOrder>[] = [
    {
      id: 'trade_no',
      header: t('Trade No.'),
      cell: (order) => (
        <code className='font-mono text-xs break-all'>{order.trade_no}</code>
      ),
    },
    {
      id: 'complete_time',
      header: t('Completed at'),
      cell: (order) => formatTimestampToDate(order.complete_time),
    },
    {
      id: 'paid_amount',
      header: t('Payment amount'),
      cell: (order) =>
        formatPaidAmount(order.paid_amount, order.paid_currency, locale),
    },
    {
      id: 'credited_quota',
      header: t('Credited amount'),
      cell: (order) => formatQuota(order.credited_quota),
    },
    {
      id: 'payment_method',
      header: t('Payment channel'),
      cell: (order) => order.payment_provider || order.payment_method || '-',
    },
    {
      id: 'is_gift',
      header: t('Gift'),
      cell: (order) => (order.is_gift ? t('Yes') : t('No')),
    },
  ]
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  return (
    <div className='space-y-3'>
      {query.isLoading && <LoadingState className='min-h-24' />}
      {!query.isLoading && orders.length === 0 && (
        <EmptyState
          className='min-h-24'
          title={t('No recharge orders match the current filters.')}
        />
      )}
      {!query.isLoading && orders.length > 0 && (
        <StaticDataTable
          data={orders}
          getRowKey={(order) => order.id}
          columns={columns}
        />
      )}
      {query.data && (
        <p className='flex flex-wrap items-center gap-2 text-sm'>
          <span>{t('Successful recharge total')}</span>
          <PaidTotals
            totals={query.data.paid_totals ?? []}
            unverifiedOrders={query.data.unverified_paid_orders ?? 0}
          />
        </p>
      )}
      <DataTablePagination table={table} compact />
    </div>
  )
}
