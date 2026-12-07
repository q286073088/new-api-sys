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
export interface AgentSettings {
  enabled: boolean
  delay_days: number
  minimum_withdrawal_cents: number
  withdrawal_fee_bps: number
  balance_transfer_rate_bps: number
}

export interface AgentLevel {
  id: number
  name: string
  rate_bps: number
  enabled: boolean
}
export interface AgentMember {
  user_id: number
  level_id: number
  enabled: boolean
  effective_enabled: boolean
  override_rate_bps: number | null
  rate_bps?: number
  level_name?: string
}
export interface AgentOverview {
  member: (AgentMember & { rate_bps: number; level_name: string }) | null
  account: {
    available_cents: number
    frozen_cents: number
    debt_cents: number
    withdrawn_cents: number
  }
  pending_cents: number
  invite_code: string
  settings: AgentSettings
}
export interface AgentCommission {
  id: number
  top_up_id: number
  trade_no: string
  user_id: number
  agent_name?: string
  invitee_id: number
  invitee_name?: string
  paid_cents: number
  rate_bps: number
  covered_rate_bps: number
  referral_deduction_cents: number
  amount_cents: number
  status: 'pending' | 'settled' | 'reversed'
  created_at: number
  available_at: number
  settled_at: number
  path_snapshot: string
}
export interface AgentLedger {
  id: number
  user_id: number
  event_key: string
  kind: string
  available_delta: number
  frozen_delta: number
  debt_delta: number
  available_cents: number
  frozen_cents: number
  debt_cents: number
  created_at: number
  reference_id: number
  actor_id: number
}
export interface BankCard {
  account_name: string
  bank_name: string
  branch: string
  card_number: string
}
export type WithdrawalStatus =
  | 'pending_review'
  | 'approved'
  | 'paid'
  | 'rejected'
  | 'cancelled'
  | 'failed'
export interface AgentWithdrawal extends BankCard {
  id: number
  user_id: number
  amount_cents: number
  fee_bps: number
  fee_cents: number
  net_cents: number
  status: WithdrawalStatus
  created_at: number
  reviewed_at: number
  reviewer_id: number
  paid_at: number
  payer_id: number
  bank_reference: string
  reason: string
}
export interface WithdrawalDetail {
  withdrawal: AgentWithdrawal
  operations: {
    kind: string
    reference_id: number
    actor_id: number
    detail: string
    created_at: number
  }[]
}
export interface CommissionReversal {
  top_up_id: number
  trade_no: string
  already_reversed: boolean
  commissions: AgentCommission[]
  order_snapshot: {
    top_up_id: number
    eligible: boolean
    reason: string
    currency: string
    paid_cents: number
    path_snapshot: string
    created_at: number
  } | null
}
export interface AgentPage<T> {
  items: T[]
  total: number
}
export interface AgentListParams {
  page: number
  page_size: number
  user_id?: number
  status?: WithdrawalStatus
  start_timestamp?: number
  end_timestamp?: number
}
export interface AgentPathNode {
  user_id: number
  level_id: number
  rate_bps: number
  active: boolean
}

export interface AgentBalanceTransferQuote {
  amount_cents: number
  quota: number
  conversion_rate_bps: number
  base_price: string
  quota_per_unit: string
}
export interface AgentBalanceTransfer extends AgentBalanceTransferQuote {
  id: number
  user_id: number
  created_at: number
}
export interface BalanceTransferRequest extends AgentBalanceTransferQuote {
  request_key: string
}

export interface BackfillRecord {
  id: number
  top_up_id: number
  trade_no: string
  actor_id: number
  actor_username?: string
  reason: string
  created_at: number
}
export interface CommissionBackfillPreview {
  order_type: 'topup' | 'subscription'
  top_up_id: number
  trade_no: string
  user_id: number
  username: string
  order_status: string
  complete_time: number
  paid_cents: number
  currency: string
  paid_source:
    | 'verified_payment'
    | 'legacy_epay'
    | 'manual_receipt'
    | 'subscription_receipt'
    | ''
  base_quota: number
  base_source: 'order_snapshot' | 'current_base_price' | ''
  base_price: string
  quota_per_unit: string
  referral_enabled: boolean
  agent_enabled: boolean
  referral_delay_days: number
  agent_delay_days: number
  path: AgentPathNode[]
  referral_rewards: {
    user_id: number
    level: number
    rate: number
    base_quota: number
    quota: number
  }[]
  agent_commissions: AgentCommission[]
  eligible: boolean
  blocked_reason:
    | ''
    | 'order_not_success'
    | 'gift'
    | 'balance_transfer'
    | 'subscription'
    | 'missing_topup_snapshot'
    | 'order_mismatch'
    | 'unsupported_order'
    | 'already_rewarded'
    | 'already_reversed'
    | 'payment_compliance_disabled'
    | 'unverified_cny_payment'
    | 'invalid_base'
    | 'no_rewards'
    | 'already_backfilled'
  preview_hash: string
  backfill: BackfillRecord | null
}
export interface CommissionBackfillRequest {
  trade_no: string
  preview_hash: string
  reason: string
}
