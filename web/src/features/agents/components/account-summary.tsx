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

import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

import { useAgentFormat } from '../lib/format'
import type { AgentOverview } from '../types'

export function AccountSummary(props: { overview: AgentOverview }) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const overview = props.overview
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('Agent account')}</CardTitle>
      </CardHeader>
      <CardContent className='space-y-4'>
        <dl className='grid grid-cols-2 gap-3 lg:grid-cols-5'>
          {[
            [t('Available balance'), overview.account.available_cents],
            [t('Frozen balance'), overview.account.frozen_cents],
            [t('Outstanding debt'), overview.account.debt_cents],
            [t('Pending commission'), overview.pending_cents],
            [t('Withdrawn amount'), overview.account.withdrawn_cents],
          ].map(([label, value]) => (
            <div key={String(label)} className='bg-muted/40 rounded-lg p-3'>
              <dt className='text-muted-foreground text-sm'>{label}</dt>
              <dd className='mt-1 text-lg font-semibold break-words tabular-nums'>
                {fmt.money(Number(value))}
              </dd>
            </div>
          ))}
        </dl>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Agent cash is denominated in CNY and is separate from API credit.'
          )}
        </p>
        {overview.member ? (
          <p className='text-sm'>
            {t('Agent level')}: {overview.member.level_name} ·{' '}
            {fmt.rate(overview.member.rate_bps)} ·{' '}
            {(overview.member.effective_enabled ?? overview.member.enabled)
              ? t('Enabled')
              : t('Disabled')}
          </p>
        ) : (
          <p className='text-sm'>
            {t(
              'No active agent membership. Historical balances and records remain accessible.'
            )}
          </p>
        )}
        {!overview.settings.enabled && (
          <p className='text-muted-foreground text-sm'>
            {t(
              'The agent program is disabled. Historical records remain accessible.'
            )}
          </p>
        )}
        {overview.account.debt_cents > 0 && (
          <p role='status' className='text-destructive text-sm'>
            {t(
              'Withdrawals are unavailable while the account has outstanding debt.'
            )}
          </p>
        )}
      </CardContent>
    </Card>
  )
}
