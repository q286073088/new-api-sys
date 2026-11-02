import { useQuery } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePagination } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatTimestampToDate } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import { invoiceStatuses } from '../invoice-review/constants'
import { getInvoiceSummary, getInvoices, type InvoiceApplication } from './api'
import { InvoiceApplicationForm } from './application-form'
import { formatInvoiceAmount } from './format'
import { InvoiceDownloadButton } from './invoice-download-button'
import { InvoiceOrdersDialog } from './order-dialog'

export function Invoices() {
  const { t, i18n } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 20 })
  const summaryQuery = useQuery({
    queryKey: ['invoice-summary', userId],
    queryFn: getInvoiceSummary,
  })
  const summary = summaryQuery.data?.summary
  const allowed = summaryQuery.data?.settings.allowed ?? false
  const invoicesQuery = useQuery({
    queryKey: ['invoices', userId, pagination],
    queryFn: () => getInvoices(pagination.pageIndex + 1, pagination.pageSize),
    enabled: allowed,
  })
  const items = invoicesQuery.data?.items ?? []
  const table = useReactTable<InvoiceApplication>({
    columns: [],
    data: items,
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: invoicesQuery.data?.total ?? 0,
    state: { pagination },
    onPaginationChange: setPagination,
  })
  const summaryCards = summary
    ? ([
        [t('Total top-up amount'), summary.topup_amount_cents],
        [t('Invoiced amount'), summary.invoiced_amount_cents],
        [t('Pending invoice amount'), summary.pending_amount_cents],
        [t('Available invoice amount'), summary.available_amount_cents],
      ] as const)
    : []
  let content
  if (summaryQuery.isError) {
    content = <ErrorState onRetry={() => void summaryQuery.refetch()} />
  } else if (!summary) {
    content = <LoadingState />
  } else if (!allowed) {
    content = (
      <p className='text-muted-foreground text-sm'>
        {t('Invoice service is not enabled for this account.')}
      </p>
    )
  } else {
    content = (
      <>
        <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4'>
          {summaryCards.map(([label, value]) => (
            <Card key={label} data-card-hover='false'>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-sm font-medium'>
                  {label}
                </CardTitle>
              </CardHeader>
              <CardContent className='text-xl font-semibold tabular-nums'>
                {formatInvoiceAmount(value, i18n.language)}
              </CardContent>
            </Card>
          ))}
        </div>
        {summary.unverified_orders > 0 && (
          <p className='text-muted-foreground bg-muted/40 rounded-lg px-3 py-2 text-sm'>
            {t(
              'Some historical orders have no verified CNY payment amount and cannot be invoiced.'
            )}
          </p>
        )}
        <InvoiceApplicationForm
          key={userId}
          userId={userId}
          availableAmountCents={summary.available_amount_cents}
          onSubmitted={() =>
            setPagination((current) => ({ ...current, pageIndex: 0 }))
          }
        />
        <Card data-card-hover='false'>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>{t('Invoice history')}</CardTitle>
          </CardHeader>
          <CardContent className='space-y-3'>
            {invoicesQuery.isError && (
              <ErrorState onRetry={() => void invoicesQuery.refetch()} />
            )}
            {invoicesQuery.isPending && <LoadingState />}
            {!invoicesQuery.isError &&
              !invoicesQuery.isPending &&
              items.length === 0 && (
                <EmptyState title={t('No invoice applications')} />
              )}
            {items.map((item) => (
              <div
                key={item.id}
                className='flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3'
              >
                <div className='min-w-0 space-y-1'>
                  <div className='flex flex-wrap items-center gap-2 text-sm font-medium'>
                    <InvoiceOrdersDialog invoice={item} />
                    <span>
                      ·{' '}
                      {item.type === 'general'
                        ? t('General invoice (1% tax)')
                        : t('Special invoice (6% tax)')}{' '}
                      · {formatTimestampToDate(item.created_at)}
                    </span>
                  </div>
                  {item.admin_note && (
                    <p className='text-muted-foreground text-xs'>
                      {item.admin_note}
                    </p>
                  )}
                </div>
                <div className='flex items-center gap-3'>
                  <StatusBadge
                    label={t(invoiceStatuses[item.status].label)}
                    variant={invoiceStatuses[item.status].variant}
                    copyable={false}
                  />
                  {item.status === 'approved' && (
                    <InvoiceDownloadButton invoice={item} />
                  )}
                </div>
              </div>
            ))}
            <DataTablePagination table={table} compact />
          </CardContent>
        </Card>
      </>
    )
  }
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Invoice center')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto flex min-h-0 w-full max-w-7xl flex-col gap-4 sm:gap-5'>
          {content}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
