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
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { StaticDataTable } from '@/components/data-table'
import { Checkbox } from '@/components/ui/checkbox'
import { formatTimestampToDate } from '@/lib/format'

import type { InvoiceOrder } from './api'
import { formatInvoiceAmount } from './format'

export function InvoiceOrderTable(props: {
  orders: InvoiceOrder[]
  selected?: Record<number, InvoiceOrder>
  disabled?: boolean
  onToggle?: (order: InvoiceOrder, checked: boolean) => void
}) {
  const { t, i18n } = useTranslation()
  const selectionCount = Object.keys(props.selected ?? {}).length
  return (
    <StaticDataTable
      data={props.orders}
      getRowKey={(order) => order.topup_id}
      columns={[
        ...(props.onToggle
          ? [
              {
                id: 'select',
                header: t('Select'),
                cell: (order: InvoiceOrder) => (
                  <Checkbox
                    aria-label={t('Select order {{tradeNo}}', {
                      tradeNo: order.trade_no,
                    })}
                    checked={!!props.selected?.[order.topup_id]}
                    disabled={
                      props.disabled ||
                      (!props.selected?.[order.topup_id] &&
                        selectionCount >= 100)
                    }
                    onCheckedChange={(checked) =>
                      props.onToggle?.(order, checked === true)
                    }
                  />
                ),
              },
            ]
          : []),
        {
          id: 'trade',
          header: t('Order number'),
          cell: (order) => (
            <div className='flex min-w-0 items-center gap-1'>
              <span className='break-all'>{order.trade_no}</span>
              <CopyButton value={order.trade_no} size='icon' />
            </div>
          ),
        },
        {
          id: 'amount',
          header: t('Amount (CNY)'),
          cell: (order) => (
            <span className='whitespace-nowrap tabular-nums'>
              {formatInvoiceAmount(order.amount_cents, i18n.language)}
            </span>
          ),
        },
        {
          id: 'method',
          header: t('Payment method'),
          cell: (order) =>
            order.payment_method || order.payment_provider || '-',
        },
        {
          id: 'completed',
          header: t('Completed at'),
          cell: (order) => formatTimestampToDate(order.completed_at),
        },
      ]}
    />
  )
}
