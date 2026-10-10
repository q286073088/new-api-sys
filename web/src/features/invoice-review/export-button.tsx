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

import { CsvExportButton } from '@/components/csv-export-button'
import type { InvoiceApplication } from '@/features/invoices/api'
import type { CsvColumn } from '@/lib/csv-export'
import { formatTimestampToDate } from '@/lib/format'

import { getAdminInvoicesExport } from './api'
import { invoiceCompanyFields, invoiceStatuses } from './constants'

export function InvoiceReviewExportButton(props: {
  status?: string
  disabled: boolean
}) {
  const { t } = useTranslation()
  const columns: CsvColumn<InvoiceApplication>[] = [
    { header: t('ID'), value: (invoice) => invoice.id },
    { header: t('User ID'), value: (invoice) => invoice.user_id },
    {
      header: t('Invoice type'),
      value: (invoice) =>
        invoice.type === 'general'
          ? t('General invoice (1% tax)')
          : t('Special invoice (6% tax)'),
    },
    {
      header: t('Amount (CNY)'),
      value: (invoice) => invoice.amount_cents / 100,
    },
    {
      header: t('Additional tax (CNY)'),
      value: (invoice) => invoice.extra_tax_cents / 100,
    },
    {
      header: t('Status'),
      value: (invoice) => t(invoiceStatuses[invoice.status].label),
    },
    ...invoiceCompanyFields.map((field) => ({
      header: t(field.label),
      value: (invoice: InvoiceApplication) => invoice[field.key],
      preserveText: true,
    })),
    { header: t('Review note'), value: (invoice) => invoice.admin_note },
    { header: t('Invoice file'), value: (invoice) => invoice.file_name },
    {
      header: t('Created at'),
      value: (invoice) => formatTimestampToDate(invoice.created_at),
    },
    {
      header: t('Reviewed at'),
      value: (invoice) =>
        invoice.reviewed_at ? formatTimestampToDate(invoice.reviewed_at) : '',
    },
  ]

  return (
    <CsvExportButton
      filename='invoice-review'
      columns={columns}
      disabled={props.disabled}
      fetchRecords={(signal) => getAdminInvoicesExport(props.status, signal)}
    />
  )
}
