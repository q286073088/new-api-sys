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
import type { AgentOverview, AgentWithdrawal } from '../types'

export const overview: AgentOverview = {
  member: {
    user_id: 42,
    level_id: 1,
    enabled: true,
    effective_enabled: false,
    override_rate_bps: null,
    rate_bps: 100,
    level_name: 'Partner',
  },
  account: {
    available_cents: 50000,
    frozen_cents: 10000,
    debt_cents: 0,
    withdrawn_cents: 20000,
  },
  pending_cents: 100,
  invite_code: 'invite',
  settings: {
    enabled: true,
    delay_days: 3,
    minimum_withdrawal_cents: 10000,
    withdrawal_fee_bps: 100,
    balance_transfer_rate_bps: 10000,
  },
}
export const withdrawal: AgentWithdrawal = {
  id: 5,
  user_id: 42,
  amount_cents: 10000,
  fee_bps: 100,
  fee_cents: 100,
  net_cents: 9900,
  status: 'approved',
  account_name: 'Holder',
  bank_name: 'Example Bank',
  branch: 'Main',
  card_number: '****7890',
  created_at: 1700000000,
  reviewed_at: 1700000010,
  reviewer_id: 10,
  paid_at: 0,
  payer_id: 0,
  bank_reference: '',
  reason: '',
}
