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

import { StatusBadge, type StatusVariant } from '@/components/status-badge'

export function AgentStatus(props: { status: string }) {
  const { t } = useTranslation()
  let label = props.status
  let variant: StatusVariant = 'neutral'
  switch (props.status) {
    case 'pending':
      label = t('Pending settlement')
      variant = 'warning'
      break
    case 'settled':
      label = t('Settled')
      variant = 'success'
      break
    case 'reversed':
      label = t('Reversed')
      variant = 'danger'
      break
    case 'pending_review':
      label = t('Pending review')
      variant = 'warning'
      break
    case 'approved':
      label = t('Approved')
      variant = 'info'
      break
    case 'paid':
      label = t('Paid')
      variant = 'success'
      break
    case 'rejected':
      label = t('Rejected')
      variant = 'danger'
      break
    case 'cancelled':
      label = t('Cancelled')
      break
    case 'failed':
      label = t('Failed')
      variant = 'danger'
      break
  }
  return <StatusBadge label={label} variant={variant} copyable={false} />
}
