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
import { toIntlLocale } from '@/i18n/languages'
import type { CsvColumn } from '@/lib/csv-export'
import {
  formatLocalCurrencyAmount,
  formatQuotaWithCurrency,
} from '@/lib/currency'
import { formatTimestampToDate } from '@/lib/format'

import {
  getTopupOrdersExport,
  type TopupOrder,
  type TopupOrderFilters,
} from './api'

export function TopupOrdersExportButton(props: {
  filters: TopupOrderFilters
  disabled: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const statuses = {
    success: t('Success'),
    pending: t('Pending'),
    failed: t('Failed'),
    expired: t('Expired'),
  }
  const columns: CsvColumn<TopupOrder>[] = [
    { header: t('ID'), value: (order) => order.id },
    { header: t('User ID'), value: (order) => order.user_id },
    { header: t('Username'), value: (order) => order.username },
    { header: t('Display Name'), value: (order) => order.display_name },
    {
      header: t('Trade No.'),
      value: (order) => order.trade_no,
      preserveText: true,
    },
    {
      header: t('Payment transaction ID'),
      value: (order) => order.platform_trade_no,
      preserveText: true,
    },
    {
      header: t('Created at'),
      value: (order) => formatTimestampToDate(order.create_time),
    },
    {
      header: t('Completed at'),
      value: (order) => formatTimestampToDate(order.complete_time),
    },
    {
      header: t('Payment amount'),
      value: (order) =>
        formatLocalCurrencyAmount(order.money, {
          digitsLarge: 2,
          digitsSmall: 2,
          abbreviate: false,
          locale,
        }),
    },
    {
      header: t('Credited amount'),
      value: (order) =>
        formatQuotaWithCurrency(order.credited_quota, {
          digitsLarge: 2,
          digitsSmall: 4,
          abbreviate: false,
          locale,
        }),
    },
    {
      header: t('Payment channel'),
      value: (order) => order.payment_provider || order.payment_method,
    },
    { header: t('Payment method'), value: (order) => order.payment_method },
    { header: t('Status'), value: (order) => statuses[order.status] },
    {
      header: t('Gift'),
      value: (order) => (order.is_gift ? t('Yes') : t('No')),
    },
  ]

  return (
    <CsvExportButton
      filename='topup-orders'
      columns={columns}
      disabled={props.disabled}
      fetchRecords={(signal) => getTopupOrdersExport(props.filters, signal)}
    />
  )
}
