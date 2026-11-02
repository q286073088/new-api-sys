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

import { useAgentFormat } from '../lib/format'
import type { CommissionReversal } from '../types'
import { CommissionPath } from './commission-path'

const exclusionLabels: Record<string, string> = {
  gift: 'Gift top-up',
  balance_transfer: 'Balance transfer',
  payment_compliance_disabled: 'Payment compliance is not confirmed',
  agent_commission_disabled: 'Agent commissions were disabled',
  unverified_or_non_cny_currency: 'Unverified or non-CNY payment currency',
  unverified_paid_amount: 'Unverified paid amount',
}

export function ReversalSnapshot(props: {
  snapshot: CommissionReversal['order_snapshot']
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const row = props.snapshot
  if (!row) {
    return (
      <p role='status' className='text-muted-foreground text-sm'>
        {t('No commission snapshot is recorded for this order.')}
      </p>
    )
  }
  return (
    <div className='space-y-3'>
      <dl className='grid gap-3 text-sm sm:grid-cols-2'>
        <div>
          <dt className='text-muted-foreground'>
            {t('Commission eligibility')}
          </dt>
          <dd>{row.eligible ? t('Eligible') : t('Not eligible')}</dd>
        </div>
        <div>
          <dt className='text-muted-foreground'>{t('Payment currency')}</dt>
          <dd>{row.currency || '—'}</dd>
        </div>
        <div>
          <dt className='text-muted-foreground'>{t('Paid amount')}</dt>
          <dd>
            {row.currency === 'CNY'
              ? fmt.money(row.paid_cents)
              : fmt.number(row.paid_cents / 100)}
          </dd>
        </div>
        <div>
          <dt className='text-muted-foreground'>{t('Created At')}</dt>
          <dd>{fmt.time(row.created_at)}</dd>
        </div>
        {!row.eligible && (
          <div>
            <dt className='text-muted-foreground'>{t('Exclusion reason')}</dt>
            <dd className='break-all'>
              {exclusionLabels[row.reason]
                ? t(exclusionLabels[row.reason])
                : row.reason || '—'}
            </dd>
          </div>
        )}
      </dl>
      <CommissionPath snapshot={row.path_snapshot} />
    </div>
  )
}
