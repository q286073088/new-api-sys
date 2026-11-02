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
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'

import type { TopupPaidTotal } from './api'
import { formatPaidAmount } from './paid-amount'

export function PaidTotals(props: {
  totals: TopupPaidTotal[]
  unverifiedOrders: number
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const totals =
    props.totals.length > 0 ? props.totals : [{ currency: 'CNY', amount: 0 }]
  return (
    <span
      className='inline-flex flex-wrap items-center gap-x-3 gap-y-1'
      aria-live='polite'
    >
      {totals.map((total) => (
        <span key={total.currency} className='font-medium tabular-nums'>
          {formatPaidAmount(total.amount, total.currency, locale)}
        </span>
      ))}
      {props.unverifiedOrders > 0 && (
        <span className='text-muted-foreground text-xs'>
          {t('{{count}} orders without verified paid amounts are excluded.', {
            count: props.unverifiedOrders,
          })}
        </span>
      )}
    </span>
  )
}
