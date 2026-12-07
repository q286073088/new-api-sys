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

import { StaticDataTable } from '@/components/data-table'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency } from '@/lib/currency'

import { useAgentFormat } from '../lib/format'
import type { CommissionBackfillPreview } from '../types'

export function CommissionBackfillSnapshot(props: {
  snapshot: CommissionBackfillPreview
}) {
  const { t, i18n } = useTranslation()
  const fmt = useAgentFormat()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const row = props.snapshot
  let orderStatus = t('Unknown')
  switch (row.order_status) {
    case 'success':
      orderStatus = t('Success')
      break
    case 'pending':
      orderStatus = t('Pending')
      break
    case 'failed':
      orderStatus = t('Failed')
      break
    case 'expired':
      orderStatus = t('Expired')
      break
  }
  const blockedReasons = {
    order_not_success: t('Order is not successful'),
    gift: t('Gift top-up'),
    balance_transfer: t('Balance transfer'),
    subscription: t('Subscription order'),
    missing_topup_snapshot: t('Subscription payment snapshot is missing'),
    order_mismatch: t('Order owner does not match'),
    unsupported_order: t('Unsupported order type'),
    already_rewarded: t('Rewards already exist'),
    already_reversed: t('Commissions were reversed'),
    payment_compliance_disabled: t('Payment compliance is not confirmed'),
    unverified_cny_payment: t('Payment could not be verified as CNY'),
    invalid_base: t('The reward base is invalid'),
    no_rewards: t('No rewards to backfill'),
    already_backfilled: t('Already backfilled'),
  }
  const paidSources = {
    verified_payment: t('Verified payment'),
    legacy_epay: t('Legacy Epay payment'),
    manual_receipt: t('Manual payment receipt'),
    subscription_receipt: t('Verified subscription payment receipt'),
  }
  const baseSources = {
    order_snapshot: t('Order snapshot'),
    current_base_price: t(
      'Recalculated at current base price (without top-up discounts)'
    ),
  }
  let verifiedPaidAmount = '—'
  if (row.paid_cents > 0) {
    if (row.currency === 'CNY') {
      verifiedPaidAmount = fmt.money(row.paid_cents)
    } else {
      verifiedPaidAmount = [
        fmt.number(row.paid_cents / 100),
        row.currency,
      ].join(' ')
    }
  }
  return (
    <section aria-label={t('Commission preview')} className='space-y-4'>
      <p role='status' className='text-sm font-medium'>
        {row.blocked_reason
          ? blockedReasons[row.blocked_reason]
          : t('Eligible for backfill')}
      </p>
      {row.backfill && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Frozen backfill snapshot: calculation data is preserved from execution.'
          )}
        </p>
      )}
      <dl className='grid gap-3 text-sm sm:grid-cols-2 lg:grid-cols-3'>
        {[
          [t('Trade number'), row.trade_no],
          [
            t('Order type'),
            row.order_type === 'subscription'
              ? t('Subscription order')
              : t('Top-up'),
          ],
          [t('Top-up ID'), fmt.number(row.top_up_id)],
          [t('Paying user'), row.username],
          [t('Paying user ID'), fmt.number(row.user_id)],
          [t('Order completed'), fmt.time(row.complete_time)],
          [t('Order status'), orderStatus],
          [t('Verified paid amount'), verifiedPaidAmount],
          [
            t('Payment source'),
            row.paid_source ? paidSources[row.paid_source] : '—',
          ],
          ...(row.order_type === 'subscription'
            ? []
            : [
                [t('Reward base (quota)'), fmt.number(row.base_quota)],
                [
                  t('Reward base source'),
                  row.base_source ? baseSources[row.base_source] : '—',
                ],
                [t('Base price'), row.base_price || '—'],
                [t('Quota per unit'), row.quota_per_unit || '—'],
                [
                  t('Referral rewards'),
                  row.referral_enabled ? t('Enabled') : t('Disabled'),
                ],
                [
                  t('Referral reward delay'),
                  t('{{count}} days', { count: row.referral_delay_days }),
                ],
              ]),
          [
            t('Agent cash commissions'),
            row.agent_enabled ? t('Enabled') : t('Disabled'),
          ],
          [
            t('Agent commission delay'),
            t('{{count}} days', { count: row.agent_delay_days }),
          ],
        ].map(([label, value]) => (
          <div key={label} className='min-w-0'>
            <dt className='text-muted-foreground'>{label}</dt>
            <dd className='break-all'>{value}</dd>
          </div>
        ))}
      </dl>
      <div className='space-y-2'>
        <h3 className='font-medium'>
          {row.backfill
            ? t('Invitation path at backfill')
            : t('Current invitation path')}
        </h3>
        <StaticDataTable
          data={row.path}
          getRowKey={(node) => node.user_id}
          columns={[
            {
              id: 'user',
              header: t('User ID'),
              cell: (node) => fmt.number(node.user_id),
            },
            {
              id: 'level',
              header: t('Level ID'),
              cell: (node) => fmt.number(node.level_id),
            },
            {
              id: 'rate',
              header: t('Commission rate'),
              cell: (node) => fmt.rate(node.rate_bps),
            },
            {
              id: 'active',
              header: t('Status'),
              cell: (node) => (node.active ? t('Enabled') : t('Disabled')),
            },
          ]}
          emptyContent={t('No invitation path')}
        />
      </div>
      {row.order_type !== 'subscription' && (
        <div className='space-y-2'>
          <h3 className='font-medium'>
            {t('Referral rewards (API invitation balance)')}
          </h3>
          <StaticDataTable
            data={row.referral_rewards}
            getRowKey={(reward) => reward.level}
            columns={[
              {
                id: 'user',
                header: t('User ID'),
                cell: (reward) => fmt.number(reward.user_id),
              },
              {
                id: 'level',
                header: t('Reward level'),
                cell: (reward) => fmt.number(reward.level),
              },
              {
                id: 'rate',
                header: t('Reward rate'),
                cell: (reward) => fmt.rate(reward.rate * 100),
              },
              {
                id: 'base',
                header: t('Reward base (quota)'),
                cell: (reward) => fmt.number(reward.base_quota),
              },
              {
                id: 'quota',
                header: t('Reward amount'),
                cell: (reward) =>
                  formatQuotaWithCurrency(reward.quota, {
                    digitsLarge: 2,
                    digitsSmall: 4,
                    abbreviate: true,
                    locale,
                  }),
              },
            ]}
            emptyContent={t('No referral rewards')}
          />
        </div>
      )}
      <div className='space-y-2'>
        <h3 className='font-medium'>{t('Agent cash commissions')}</h3>
        <StaticDataTable
          data={row.agent_commissions}
          getRowKey={(commission) => commission.user_id}
          columns={[
            {
              id: 'user',
              header: t('Agent user ID'),
              cell: (commission) => fmt.number(commission.user_id),
            },
            {
              id: 'rate',
              header: t('Commission rate'),
              cell: (commission) => fmt.rate(commission.rate_bps),
            },
            {
              id: 'covered',
              header: t('Covered rate'),
              cell: (commission) => fmt.rate(commission.covered_rate_bps),
            },
            ...(row.agent_commissions.some(
              (commission) => commission.referral_deduction_cents > 0
            )
              ? [
                  {
                    id: 'deduction',
                    header: t('Historical referral deduction'),
                    cell: (
                      commission: (typeof row.agent_commissions)[number]
                    ) => fmt.money(commission.referral_deduction_cents),
                  },
                ]
              : []),
            {
              id: 'amount',
              header: t('Commission amount'),
              cell: (commission) => fmt.money(commission.amount_cents),
            },
          ]}
          emptyContent={t('No agent commissions')}
        />
      </div>
      {row.backfill && (
        <dl className='grid gap-3 text-sm sm:grid-cols-3'>
          {[
            [
              t('Executed by'),
              row.backfill.actor_username
                ? `${row.backfill.actor_username} (#${row.backfill.actor_id})`
                : fmt.number(row.backfill.actor_id),
            ],
            [t('Created At'), fmt.time(row.backfill.created_at)],
            [t('Backfill reason'), row.backfill.reason],
          ].map(([label, value]) => (
            <div key={label}>
              <dt className='text-muted-foreground'>{label}</dt>
              <dd className='break-all whitespace-pre-wrap'>{value}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  )
}
