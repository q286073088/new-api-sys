/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either not, version 3 of
the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranties of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQueryClient } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { Search } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import {
  DataTablePagination,
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useDebounce } from '@/hooks/use-debounce'
import { usePermission } from '@/hooks/use-permission'
import { toIntlLocale } from '@/i18n/languages'
import dayjs from '@/lib/dayjs'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

import {
  useTopupOrder,
  useTopupOrders,
  useTopupOrderSummary,
  type TopupOrder,
} from './api'
import { TopupOrdersExportButton } from './export-button'
import { formatPaidAmount } from './paid-amount'
import { PaidTotals } from './paid-totals'
import { UserRechargeHistory } from './recharge-history'

const orderStatuses: Record<
  TopupOrder['status'],
  { label: string; variant: StatusVariant }
> = {
  success: { label: 'Success', variant: 'success' },
  pending: { label: 'Pending', variant: 'warning' },
  failed: { label: 'Failed', variant: 'danger' },
  expired: { label: 'Expired', variant: 'neutral' },
}

function paymentChannel(order: TopupOrder) {
  return order.payment_provider || order.payment_method || '-'
}

function PaymentTransactionId(props: { value: string }) {
  const { t } = useTranslation()
  if (!props.value) return <span className='text-muted-foreground'>-</span>

  return (
    <div className='flex max-w-64 items-center gap-1'>
      <code className='min-w-0 font-mono text-xs break-all'>{props.value}</code>
      <CopyButton
        value={props.value}
        className='size-7'
        aria-label={t('Copy payment transaction ID')}
      />
    </div>
  )
}

function DetailField({
  label,
  children,
}: {
  label: string
  children: ReactNode
}) {
  return (
    <div className='space-y-1'>
      <p className='text-muted-foreground text-xs'>{label}</p>
      <div className='text-sm font-medium break-all'>{children || '-'}</div>
    </div>
  )
}

function OrderDetailDialog({
  orderId,
  onClose,
}: {
  orderId: number | null
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [showHistory, setShowHistory] = useState(false)
  const detail = useTopupOrder(orderId)
  const summary = useTopupOrderSummary(detail.data?.user_id ?? null)
  const order = detail.data
  const totals = summary.data
  return (
    <Dialog
      open={orderId !== null}
      onOpenChange={(open) => !open && onClose()}
      title={t('Order details')}
      description={t(
        'Order information and the user lifetime recharge summary.'
      )}
      contentClassName='max-h-[85vh] sm:max-w-3xl'
    >
      {detail.isError && <ErrorState onRetry={() => void detail.refetch()} />}
      {!detail.isError && !order && <LoadingState className='min-h-24' />}
      {!detail.isError && order && (
        <div className='space-y-5'>
          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
            <DetailField label={t('User')}>
              {order.username || `#${order.user_id}`}
            </DetailField>
            <DetailField label={t('User ID')}>{order.user_id}</DetailField>
            <DetailField label={t('Trade No.')}>{order.trade_no}</DetailField>
            <DetailField label={t('Payment transaction ID')}>
              <PaymentTransactionId value={order.platform_trade_no} />
            </DetailField>
            <DetailField label={t('Created at')}>
              {formatTimestampToDate(order.create_time)}
            </DetailField>
            <DetailField label={t('Completed at')}>
              {formatTimestampToDate(order.complete_time)}
            </DetailField>
            <DetailField label={t('Status')}>
              <StatusBadge
                label={t(orderStatuses[order.status].label)}
                variant={orderStatuses[order.status].variant}
                copyable={false}
              />
            </DetailField>
            <DetailField label={t('Payment channel')}>
              {paymentChannel(order)}
            </DetailField>
            <DetailField label={t('Payment method')}>
              {order.payment_method || '-'}
            </DetailField>
            <DetailField label={t('Payment amount')}>
              {formatPaidAmount(order.paid_amount, order.paid_currency, locale)}
            </DetailField>
            <DetailField label={t('Credited amount')}>
              {formatQuota(order.credited_quota)}
            </DetailField>
            <DetailField label={t('Gift')}>
              {order.is_gift ? t('Yes') : t('No')}
            </DetailField>
          </div>
          <div className='border-t pt-4'>
            <div className='mb-3 flex flex-wrap items-center justify-between gap-2'>
              <h4 className='text-sm font-semibold'>
                {t('Lifetime recharge summary')}
              </h4>
              <Button
                size='sm'
                variant='outline'
                aria-expanded={showHistory}
                aria-controls='topup-user-recharge-history'
                onClick={() => setShowHistory((current) => !current)}
              >
                {t('Recharge details')}
              </Button>
            </div>
            {summary.isError && (
              <ErrorState onRetry={() => void summary.refetch()} />
            )}
            {!summary.isError && !totals && (
              <LoadingState className='min-h-24' />
            )}
            {!summary.isError && totals && (
              <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
                <DetailField label={t('Paid recharge amount')}>
                  <PaidTotals
                    totals={totals.paid_totals ?? []}
                    unverifiedOrders={totals.unverified_paid_orders ?? 0}
                  />
                </DetailField>
                <DetailField label={t('Total credited amount')}>
                  {formatQuota(totals.total_credited_quota)}
                </DetailField>
                <DetailField label={t('Gift amount')}>
                  {formatQuota(totals.gift_quota)}
                </DetailField>
                <DetailField label={t('Successful orders')}>
                  {totals.success_count}
                </DetailField>
                <DetailField label={t('Gift orders')}>
                  {totals.gift_count}
                </DetailField>
              </div>
            )}
          </div>
          {showHistory && (
            <section
              id='topup-user-recharge-history'
              aria-label={t('Recharge details')}
              className='space-y-3 border-t pt-4'
            >
              <h4 className='text-sm font-semibold'>{t('Recharge details')}</h4>
              <UserRechargeHistory key={order.user_id} userId={order.user_id} />
            </section>
          )}
        </div>
      )}
    </Dialog>
  )
}

function defaultOrderDateRange() {
  const now = dayjs()
  return {
    from: now.subtract(6, 'day').startOf('day').format('YYYY-MM-DDTHH:mm'),
    to: now.format('YYYY-MM-DDTHH:mm'),
  }
}

export function TopupOrders() {
  const canExport = usePermission('order', 'export')
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const queryClient = useQueryClient()
  const [keyword, setKeyword] = useState('')
  const [userId, setUserId] = useState('')
  const [status, setStatus] = useState('')
  const [dateRange, setDateRange] = useState(defaultOrderDateRange)
  const { from, to } = dateRange
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 20 })
  const [orderId, setOrderId] = useState<number | null>(null)
  const debouncedKeyword = useDebounce(keyword.trim(), 300)
  const userIdValue = userId.trim()
  const parsedUserId = Number(userIdValue)
  const invalidUserId =
    userIdValue !== '' &&
    (!/^\d+$/.test(userIdValue) ||
      !Number.isSafeInteger(parsedUserId) ||
      parsedUserId <= 0)
  const filters = {
    user_id: userIdValue && !invalidUserId ? parsedUserId : undefined,
    keyword: debouncedKeyword || undefined,
    status: status || undefined,
    from: from ? Math.floor(new Date(from).getTime() / 1000) : undefined,
    // The picker has minute precision and the API end bound is exclusive,
    // so include every second of the selected end minute.
    to: to ? Math.floor(new Date(to).getTime() / 1000) + 60 : undefined,
  }
  const query = useTopupOrders(
    pagination.pageIndex + 1,
    pagination.pageSize,
    filters,
    !invalidUserId
  )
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
    { id: 'id', header: t('ID'), cell: (order) => order.id },
    {
      id: 'username',
      header: t('User'),
      cell: (order) => (
        <div className='max-w-44 truncate'>
          <div>{order.username || `#${order.user_id}`}</div>
          {order.display_name && (
            <div className='text-muted-foreground truncate text-xs'>
              {order.display_name}
            </div>
          )}
        </div>
      ),
    },
    {
      id: 'trade_no',
      header: t('Trade No.'),
      cell: (order) => (
        <code className='block max-w-56 truncate font-mono text-xs'>
          {order.trade_no}
        </code>
      ),
    },
    {
      id: 'platform_trade_no',
      header: t('Payment transaction ID'),
      cell: (order) => <PaymentTransactionId value={order.platform_trade_no} />,
    },
    {
      id: 'create_time',
      header: t('Created at'),
      cell: (order) => formatTimestampToDate(order.create_time),
    },
    {
      id: 'credited_quota',
      header: t('Credited amount'),
      cell: (order) => formatQuota(order.credited_quota),
    },
    {
      id: 'money',
      header: t('Payment amount'),
      cell: (order) =>
        formatPaidAmount(order.paid_amount, order.paid_currency, locale),
    },
    {
      id: 'payment_method',
      header: t('Payment channel'),
      cell: (order) => paymentChannel(order),
    },
    {
      id: 'status',
      header: t('Status'),
      cell: (order) => (
        <StatusBadge
          label={t(orderStatuses[order.status].label)}
          variant={orderStatuses[order.status].variant}
          copyable={false}
        />
      ),
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: (order) => (
        <Button size='sm' variant='ghost' onClick={() => setOrderId(order.id)}>
          {t('Details')}
        </Button>
      ),
    },
  ]

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('Order Details')}</SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='space-y-3'>
            <div className='flex flex-wrap items-end gap-3'>
              <div className='relative min-w-56 flex-1'>
                <Search className='text-muted-foreground absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2' />
                <Input
                  className='pl-9'
                  placeholder={t(
                    'Search user, order no. or payment transaction ID'
                  )}
                  value={keyword}
                  onChange={(event) => {
                    setKeyword(event.target.value)
                    setPagination((current) => ({ ...current, pageIndex: 0 }))
                  }}
                />
              </div>
              <div className='w-32 space-y-1'>
                <Label htmlFor='topup-order-user-id'>{t('User ID')}</Label>
                <Input
                  id='topup-order-user-id'
                  inputMode='numeric'
                  value={userId}
                  aria-invalid={invalidUserId}
                  aria-describedby={
                    invalidUserId ? 'topup-order-user-id-error' : undefined
                  }
                  onChange={(event) => {
                    setUserId(event.target.value)
                    setPagination((current) => ({ ...current, pageIndex: 0 }))
                  }}
                />
                {invalidUserId && (
                  <p
                    id='topup-order-user-id-error'
                    role='alert'
                    className='text-destructive text-xs'
                  >
                    {t('Invalid user ID')}
                  </p>
                )}
              </div>
              <div className='w-36 space-y-1'>
                <Label htmlFor='topup-order-status'>{t('Status')}</Label>
                <NativeSelect
                  id='topup-order-status'
                  value={status}
                  onChange={(event) => {
                    setStatus(event.target.value)
                    setPagination((current) => ({ ...current, pageIndex: 0 }))
                  }}
                >
                  <option value=''>{t('All')}</option>
                  {Object.entries(orderStatuses).map(([value, item]) => (
                    <option key={value} value={value}>
                      {t(item.label)}
                    </option>
                  ))}
                </NativeSelect>
              </div>
              <div className='w-44 space-y-1'>
                <Label htmlFor='topup-order-from'>{t('Start time')}</Label>
                <Input
                  id='topup-order-from'
                  type='datetime-local'
                  value={from}
                  onChange={(event) => {
                    setDateRange((current) => ({
                      ...current,
                      from: event.target.value,
                    }))
                    setPagination((current) => ({ ...current, pageIndex: 0 }))
                  }}
                />
              </div>
              <div className='w-44 space-y-1'>
                <Label htmlFor='topup-order-to'>{t('End time')}</Label>
                <Input
                  id='topup-order-to'
                  type='datetime-local'
                  value={to}
                  onChange={(event) => {
                    setDateRange((current) => ({
                      ...current,
                      to: event.target.value,
                    }))
                    setPagination((current) => ({ ...current, pageIndex: 0 }))
                  }}
                />
              </div>
              <Button
                variant='outline'
                onClick={() => {
                  setKeyword('')
                  setUserId('')
                  setStatus('')
                  setDateRange(defaultOrderDateRange())
                  setPagination({ pageIndex: 0, pageSize: pagination.pageSize })
                  void queryClient.invalidateQueries({
                    queryKey: ['topup-orders'],
                  })
                }}
              >
                {t('Reset')}
              </Button>
              {canExport && (
                <TopupOrdersExportButton
                  filters={filters}
                  disabled={
                    invalidUserId ||
                    query.isFetching ||
                    query.isError ||
                    !query.data?.total ||
                    keyword.trim() !== debouncedKeyword
                  }
                />
              )}
            </div>
            {invalidUserId && (
              <EmptyState className='min-h-24' title={t('Invalid user ID')} />
            )}
            {!invalidUserId && query.isError && (
              <ErrorState onRetry={() => void query.refetch()} />
            )}
            {!invalidUserId && !query.isError && (
              <>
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
                <div className='flex flex-wrap items-center justify-between gap-x-6 gap-y-3'>
                  {query.data && (
                    <div className='flex flex-wrap items-center gap-2 text-sm'>
                      <span>{t('Successful recharge total')}</span>
                      <PaidTotals
                        totals={query.data.paid_totals ?? []}
                        unverifiedOrders={
                          query.data.unverified_paid_orders ?? 0
                        }
                      />
                    </div>
                  )}
                  <div className='min-w-56 flex-1'>
                    <DataTablePagination table={table} compact />
                  </div>
                </div>
              </>
            )}
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>
      <OrderDetailDialog
        key={orderId ?? 'closed'}
        orderId={orderId}
        onClose={() => setOrderId(null)}
      />
    </>
  )
}
