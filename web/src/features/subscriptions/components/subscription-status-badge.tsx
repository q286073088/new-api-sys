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
*/
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'

import type { UserSubscription } from '../types'

export function SubscriptionStatusBadge({
  subscription,
}: {
  subscription: UserSubscription
}) {
  const { t } = useTranslation()
  // eslint-disable-next-line react-hooks/purity
  const isExpired =
    subscription.end_time > 0 && subscription.end_time < Date.now() / 1000
  const isActive = subscription.status === 'active' && !isExpired
  const isExhausted =
    isActive &&
    subscription.amount_total > 0 &&
    subscription.amount_used >= subscription.amount_total

  if (isExhausted) {
    return (
      <StatusBadge label={t('Exhausted')} variant='warning' copyable={false} />
    )
  }

  if (isActive) {
    return (
      <StatusBadge label={t('Active')} variant='success' copyable={false} />
    )
  }

  return (
    <StatusBadge
      label={t(subscription.status === 'cancelled' ? 'Invalidated' : 'Expired')}
      variant='neutral'
      copyable={false}
    />
  )
}
