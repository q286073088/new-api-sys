import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getCoreRowModel, useReactTable } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { CopyButton } from '@/components/copy-button'
import { DataTablePagination } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { InvoiceApplication } from '@/features/invoices/api'
import { formatInvoiceAmount } from '@/features/invoices/format'
import { InvoiceDownloadButton } from '@/features/invoices/invoice-download-button'
import { InvoiceOrdersDialog } from '@/features/invoices/order-dialog'
import { usePermission } from '@/hooks/use-permission'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { useAuthStore } from '@/stores/auth-store'

import { getAdminInvoices, reviewInvoice } from './api'
import { invoiceCompanyFields, invoiceStatuses } from './constants'
import { InvoiceReviewExportButton } from './export-button'

export function InvoiceReview() {
  const { t, i18n } = useTranslation()
  const canExport = usePermission('invoice', 'export')
  const canReview = usePermission('invoice', 'review')
  const userId = useAuthStore((state) => state.auth.user?.id)
  const queryClient = useQueryClient()
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 20 })
  const [status, setStatus] = useState('pending')
  const statusFilter = status === 'all' ? undefined : status
  const query = useQuery({
    queryKey: ['admin-invoices', userId, pagination, status],
    queryFn: () =>
      getAdminInvoices(
        pagination.pageIndex + 1,
        pagination.pageSize,
        statusFilter
      ),
  })
  const items = query.data?.items ?? []
  const table = useReactTable<InvoiceApplication>({
    columns: [],
    data: items,
    getCoreRowModel: getCoreRowModel(),
    manualPagination: true,
    rowCount: query.data?.total ?? 0,
    state: { pagination },
    onPaginationChange: setPagination,
  })
  const [files, setFiles] = useState<Record<number, File | undefined>>({})
  const [notes, setNotes] = useState<Record<number, string>>({})
  const [taxPaid, setTaxPaid] = useState<Record<number, boolean>>({})
  const [saving, setSaving] = useState<number | null>(null)
  const action = async (item: InvoiceApplication, decision: string) => {
    setSaving(item.id)
    try {
      await reviewInvoice(
        item.id,
        decision,
        notes[item.id] ?? '',
        taxPaid[item.id] ?? false,
        files[item.id]
      )
      toast.success(t('Invoice reviewed'))
      if (
        items.length === 1 &&
        pagination.pageIndex > 0 &&
        status === 'pending'
      ) {
        setPagination((current) => ({
          ...current,
          pageIndex: current.pageIndex - 1,
        }))
      }
      setFiles((current) => {
        const next = { ...current }
        delete next[item.id]
        return next
      })
      await queryClient.invalidateQueries({
        queryKey: ['admin-invoices', userId],
      })
    } catch (error) {
      handleServerError(error, t('Failed to review invoice'))
    } finally {
      setSaving(null)
    }
  }
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Invoice review')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='min-h-0 space-y-3'>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <Tabs
              value={status}
              onValueChange={(value) => {
                setStatus(value)
                setPagination((current) => ({ ...current, pageIndex: 0 }))
              }}
            >
              <TabsList aria-label={t('Invoice status')}>
                <TabsTrigger value='pending'>{t('Pending')}</TabsTrigger>
                <TabsTrigger value='approved'>{t('Approved')}</TabsTrigger>
                <TabsTrigger value='rejected'>{t('Rejected')}</TabsTrigger>
                <TabsTrigger value='all'>{t('All')}</TabsTrigger>
              </TabsList>
            </Tabs>
            {canExport && (
              <InvoiceReviewExportButton
                status={statusFilter}
                disabled={
                  query.isFetching ||
                  query.isError ||
                  !query.data?.total ||
                  saving !== null
                }
              />
            )}
          </div>
          {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
          {!query.isError && query.isLoading && (
            <div className='text-muted-foreground flex min-h-40 items-center justify-center text-sm'>
              {t('Loading...')}
            </div>
          )}
          {!query.isError && !query.isLoading && items.length === 0 && (
            <EmptyState
              title={t('No invoice applications')}
              description={t(
                'No invoice applications match the current filters.'
              )}
              bordered
            />
          )}
          {!query.isError &&
            !query.isLoading &&
            items.map((item) => (
              <Card key={item.id} size='sm'>
                <CardContent className='space-y-3'>
                  <div className='flex flex-wrap items-center justify-between gap-2'>
                    <div className='flex flex-wrap items-center gap-2 text-sm font-medium'>
                      <span>
                        #{item.id} · {t('User ID')} {item.user_id} ·
                      </span>
                      <InvoiceOrdersDialog invoice={item} />
                    </div>
                    <StatusBadge
                      label={t(invoiceStatuses[item.status].label)}
                      variant={invoiceStatuses[item.status].variant}
                      copyable={false}
                    />
                  </div>
                  <div className='text-muted-foreground grid gap-1 text-sm sm:grid-cols-2'>
                    <span>
                      {t('Invoice type')}:{' '}
                      {item.type === 'general'
                        ? t('General invoice (1% tax)')
                        : t('Special invoice (6% tax)')}
                    </span>
                    <span>
                      {t('Created at')}:{' '}
                      {formatTimestampToDate(item.created_at)}
                    </span>
                    {item.type === 'special' && (
                      <span>
                        {t('Additional tax (5%)')}:{' '}
                        {formatInvoiceAmount(
                          item.extra_tax_cents,
                          i18n.language
                        )}
                      </span>
                    )}
                  </div>
                  <div className='space-y-2'>
                    <CopyButton
                      size='sm'
                      variant='outline'
                      aria-label={t('Copy company information')}
                      value={invoiceCompanyFields
                        .filter((field) => item[field.key]?.trim())
                        .map((field) => `${t(field.label)}: ${item[field.key]}`)
                        .join('\n')}
                    >
                      {t('Copy company information')}
                    </CopyButton>
                    <div className='text-muted-foreground grid gap-1 text-sm break-all sm:grid-cols-2'>
                      {invoiceCompanyFields
                        .filter(
                          (field) =>
                            item.type === 'special' ||
                            field.key === 'title' ||
                            field.key === 'tax_number' ||
                            field.key === 'email' ||
                            item[field.key]
                        )
                        .map((field) => (
                          <span key={field.key}>
                            {t(field.label)}: {item[field.key] || '-'}
                          </span>
                        ))}
                    </div>
                  </div>
                  {item.admin_note && (
                    <p className='text-muted-foreground text-sm'>
                      {t('Review note')}: {item.admin_note}
                    </p>
                  )}
                  {canReview && item.status === 'pending' && (
                    <div className='space-y-3 border-t pt-3'>
                      <Input
                        type='file'
                        aria-label={t('Invoice file')}
                        accept='.pdf,.png,.jpg,.jpeg'
                        onChange={(event) => {
                          const file = event.target.files?.[0]
                          setFiles((current) => ({
                            ...current,
                            [item.id]: file,
                          }))
                        }}
                      />
                      <Input
                        placeholder={t('Review note')}
                        aria-label={t('Review note')}
                        value={notes[item.id] ?? ''}
                        onChange={(event) => {
                          const note = event.target.value
                          setNotes((current) => ({
                            ...current,
                            [item.id]: note,
                          }))
                        }}
                      />
                      {item.type === 'special' && (
                        <div className='flex items-start gap-2'>
                          <Checkbox
                            id={`invoice-tax-paid-${item.id}`}
                            checked={taxPaid[item.id] ?? false}
                            onCheckedChange={(value) =>
                              setTaxPaid((current) => ({
                                ...current,
                                [item.id]: value === true,
                              }))
                            }
                            className='mt-0.5'
                          />
                          <Label
                            htmlFor={`invoice-tax-paid-${item.id}`}
                            className='text-muted-foreground font-normal'
                          >
                            {t(
                              'I have confirmed offline collection of the additional 5% tax.'
                            )}
                          </Label>
                        </div>
                      )}
                      <div className='flex gap-2'>
                        <Button
                          size='sm'
                          disabled={
                            saving !== null ||
                            !files[item.id] ||
                            (item.type === 'special' && !taxPaid[item.id])
                          }
                          onClick={() => void action(item, 'approved')}
                        >
                          {t('Approve')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={saving !== null}
                          onClick={() => void action(item, 'rejected')}
                        >
                          {t('Reject')}
                        </Button>
                      </div>
                    </div>
                  )}
                  {item.status === 'approved' && (
                    <InvoiceDownloadButton invoice={item} />
                  )}
                </CardContent>
              </Card>
            ))}
          <DataTablePagination table={table} compact />
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
