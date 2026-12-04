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

import { Dialog } from '@/components/dialog'

import { useAgentFormat } from '../lib/format'
import type { AgentCommission } from '../types'
import { AgentStatus } from './agent-status'
import { CommissionPath } from './commission-path'

export function CommissionDetail(props: {
  commission: AgentCommission
  onClose: () => void
}) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const row = props.commission
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Commission details')}
      contentClassName='sm:max-w-4xl'
    >
      <dl className='grid grid-cols-1 gap-3 text-sm sm:grid-cols-2'>
        {[
          [t('Trade number'), row.trade_no],
          [t('Top-up ID'), row.top_up_id],
          [
            t('Agent user ID'),
            row.agent_name
              ? `${row.agent_name} (#${row.user_id})`
              : row.user_id,
          ],
          [
            t('Paying user ID'),
            row.invitee_name
              ? `${row.invitee_name} (#${row.invitee_id})`
              : row.invitee_id,
          ],
          [t('Paid amount'), fmt.money(row.paid_cents)],
          [t('Commission amount'), fmt.money(row.amount_cents)],
          [t('Commission rate'), fmt.rate(row.rate_bps)],
          [t('Covered rate'), fmt.rate(row.covered_rate_bps)],
          ...(row.referral_deduction_cents > 0
            ? [
                [
                  t('Historical referral deduction'),
                  fmt.money(row.referral_deduction_cents),
                ],
              ]
            : []),
          [t('Created At'), fmt.time(row.created_at)],
          [t('Available At'), fmt.time(row.available_at)],
          [t('Settled At'), fmt.time(row.settled_at)],
        ].map(([label, value]) => (
          <div key={String(label)}>
            <dt className='text-muted-foreground'>{label}</dt>
            <dd className='break-all'>{value}</dd>
          </div>
        ))}
      </dl>
      <div className='my-4'>
        <AgentStatus status={row.status} />
      </div>
      <CommissionPath snapshot={row.path_snapshot} />
    </Dialog>
  )
}
