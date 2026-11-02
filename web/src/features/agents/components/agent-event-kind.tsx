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

export function AgentEventKind(props: { kind: string }) {
  const { t } = useTranslation()
  switch (props.kind) {
    case 'balance_transfer':
      return t('Transferred to API balance')
    case 'commission':
      return t('Commission settled')
    case 'commission_reversal':
      return t('Commission reversed')
    case 'withdrawal_freeze':
      return t('Withdrawal funds frozen')
    case 'withdrawal_applied':
      return t('Withdrawal submitted')
    case 'withdrawal_approved':
      return t('Withdrawal approved')
    case 'withdrawal_rejected':
      return t('Withdrawal rejected')
    case 'withdrawal_cancelled':
      return t('Withdrawal cancelled')
    case 'withdrawal_failed':
      return t('Withdrawal payment failed')
    case 'withdrawal_paid':
      return t('Withdrawal paid')
    default:
      return props.kind
  }
}
