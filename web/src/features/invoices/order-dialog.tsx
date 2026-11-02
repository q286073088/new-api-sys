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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { useAuthStore } from '@/stores/auth-store'

import { getInvoiceOrders, type InvoiceApplication } from './api'
import { formatInvoiceAmount } from './format'
import { InvoiceOrderTable } from './order-table'

export function InvoiceOrdersDialog(props: { invoice: InvoiceApplication }) {
  const { t, i18n } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const [open, setOpen] = useState(false)
  const query = useQuery({
    queryKey: ['invoice-orders', userId, props.invoice.id],
    queryFn: ({ signal }) => getInvoiceOrders(props.invoice.id, signal),
    enabled: open,
  })
  return (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      title={t('Associated orders')}
      description={props.invoice.title}
      contentHeight='min(60dvh, 36rem)'
      contentClassName='min-h-0 sm:max-w-4xl'
      bodyClassName='min-h-0 space-y-3'
      trigger={
        <Button
          variant='link'
          className='h-auto p-0 font-medium tabular-nums'
          aria-label={t('View orders for invoice #{{id}}', {
            id: props.invoice.id,
          })}
        >
          {formatInvoiceAmount(props.invoice.amount_cents, i18n.language)}
        </Button>
      }
    >
      <p className='text-sm font-medium'>
        {t('Amount (CNY)')}:{' '}
        {formatInvoiceAmount(props.invoice.amount_cents, i18n.language)}
      </p>
      {query.isPending && <LoadingState />}
      {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
      {query.data?.legacy && (
        <EmptyState
          title={t('Historical invoice')}
          description={t(
            'Historical invoices have no linked orders. Their amounts still count toward the invoice limit.'
          )}
          bordered
        />
      )}
      {query.data && !query.data.legacy && (
        <InvoiceOrderTable orders={query.data.orders} />
      )}
    </Dialog>
  )
}
