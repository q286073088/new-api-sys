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
import { formatNumber, formatTimestamp } from '@/lib/format'

export function useAgentFormat() {
  const { i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // Shared currency utilities apply the site's quota/display currency. Agent cash
  // has a fixed CNY contract and must not change when those settings change.
  const currency = new Intl.NumberFormat(locale, {
    style: 'currency',
    currency: 'CNY',
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })
  const percent = new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: 2,
  })
  return {
    money: (cents: number) => {
      // Dividing large integer cents by 100 as a Number can lose a cent.
      const value = BigInt(cents)
      const absolute = value < 0n ? -value : value
      const fraction = String(absolute % 100n).padStart(2, '0')
      const whole = value < 0n && value > -100n ? -0 : value / 100n
      return currency
        .formatToParts(whole)
        .map((part) => (part.type === 'fraction' ? fraction : part.value))
        .join('')
    },
    rate: (bps: number) => percent.format(bps / 10000),
    number: (value: number) => formatNumber(value, locale),
    time: (seconds: number) => (seconds > 0 ? formatTimestamp(seconds) : '—'),
  }
}
