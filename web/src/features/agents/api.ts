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
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  financeMutation,
  type FinanceVerification,
} from './lib/finance-mutation'
import type {
  AgentBalanceTransfer,
  AgentBalanceTransferQuote,
  BalanceTransferRequest,
  AgentCommission,
  AgentLedger,
  AgentLevel,
  AgentListParams,
  AgentMember,
  AgentOverview,
  AgentPage,
  AgentWithdrawal,
  BankCard,
  CommissionReversal,
  CommissionBackfillPreview,
  CommissionBackfillRequest,
  BackfillRecord,
  WithdrawalDetail,
} from './types'

type Response<T> = { success: boolean; data: T; message?: string }

async function get<T>(
  url: string,
  params?: object,
  signal?: AbortSignal
): Promise<T> {
  const response = await api.get<Response<T>>(url, { params, signal })
  return requireServerSuccess(response.data).data
}

async function post(url: string, payload: object): Promise<void> {
  const response = await api.post(url, payload)
  requireServerSuccess(response.data)
}

export const getAgentOverview = () =>
  get<AgentOverview>('/api/user/agent/overview')
export const getAgentCommissions = (params: AgentListParams, admin = false) =>
  get<AgentPage<AgentCommission>>(
    admin ? '/api/agent/admin/commissions' : '/api/user/agent/commissions',
    params
  )
export const getAgentLedger = (params: AgentListParams, admin = false) =>
  get<AgentPage<AgentLedger>>(
    admin ? '/api/agent/admin/ledger' : '/api/user/agent/ledger',
    params
  )
export const getAgentWithdrawals = (params: AgentListParams, admin = false) =>
  get<AgentPage<AgentWithdrawal>>(
    admin ? '/api/withdrawal/admin/' : '/api/user/agent/withdrawals',
    params
  )
export const getBankCard = (signal?: AbortSignal) =>
  get<BankCard | null>('/api/user/agent/bank-card', undefined, signal)
export const saveBankCard = (card: BankCard, verify: FinanceVerification) =>
  financeMutation('PUT', '/api/user/agent/bank-card', card, verify)
export const applyWithdrawal = (
  payload: { amount_cents: number; request_key: string },
  verify: FinanceVerification
) => financeMutation('POST', '/api/user/agent/withdrawals', payload, verify)
export const cancelWithdrawal = (id: number) =>
  post(`/api/user/agent/withdrawals/${id}/cancel`, {})
export const getWithdrawalDetail = (id: number, signal?: AbortSignal) =>
  get<WithdrawalDetail>(`/api/withdrawal/admin/${id}`, undefined, signal)
export const reviewWithdrawal = (
  id: number,
  payload: { approve: boolean; reason: string },
  verify: FinanceVerification
) =>
  financeMutation('POST', `/api/withdrawal/admin/${id}/review`, payload, verify)
export const payWithdrawal = (
  id: number,
  payload: { bank_reference: string; paid_at: number },
  verify: FinanceVerification
) => financeMutation('POST', `/api/withdrawal/admin/${id}/pay`, payload, verify)
export const failWithdrawal = (
  id: number,
  reason: string,
  verify: FinanceVerification
) =>
  financeMutation(
    'POST',
    `/api/withdrawal/admin/${id}/fail`,
    { reason },
    verify
  )
export const getAgentLevels = (params: AgentListParams) =>
  get<AgentPage<AgentLevel>>('/api/agent/admin/levels', params)
export const createAgentLevel = (
  payload: Omit<AgentLevel, 'id'>,
  verify: FinanceVerification
) => financeMutation('POST', '/api/agent/admin/levels', payload, verify)
export const updateAgentLevel = (
  id: number,
  payload: Omit<AgentLevel, 'id'>,
  verify: FinanceVerification
) => financeMutation('PUT', `/api/agent/admin/levels/${id}`, payload, verify)
export const getAgentMembers = (params: AgentListParams) =>
  get<AgentPage<AgentMember>>('/api/agent/admin/members', params)
export const updateAgentMember = (
  id: number,
  payload: Pick<AgentMember, 'level_id' | 'enabled' | 'override_rate_bps'>,
  verify: FinanceVerification
) => financeMutation('PUT', `/api/agent/admin/members/${id}`, payload, verify)
export const getAgentAccount = (id: number) =>
  get<AgentOverview>(`/api/agent/admin/accounts/${id}`)
export const previewCommissionReversal = (trade_no: string) =>
  get<CommissionReversal>('/api/agent/admin/commission-reversals', { trade_no })
export const reverseCommissions = (
  payload: { trade_no: string; reason: string; external_reference: string },
  verify: FinanceVerification
) =>
  financeMutation(
    'POST',
    '/api/agent/admin/commission-reversals',
    payload,
    verify
  )

// Member editing must include levels beyond the first page, including disabled levels.
export async function getAgentLevelOptions(): Promise<AgentLevel[]> {
  const levels: AgentLevel[] = []
  for (let page = 1; ; page++) {
    const result = await getAgentLevels({ page, page_size: 100 })
    levels.push(...result.items)
    if (levels.length >= result.total || result.items.length === 0) {
      return levels
    }
  }
}

export const saveAgentSettings = (value: string, verify: FinanceVerification) =>
  financeMutation('PUT', '/api/option/', { key: 'AgentSetting', value }, verify)

export const getBalanceTransferQuote = (amount_cents: number) =>
  get<AgentBalanceTransferQuote>('/api/user/agent/balance-transfer-quote', {
    amount_cents,
  })
export const getBalanceTransfers = (params: AgentListParams) =>
  get<AgentPage<AgentBalanceTransfer>>(
    '/api/user/agent/balance-transfers',
    params
  )
export const transferBalance = (
  payload: BalanceTransferRequest,
  verify: FinanceVerification
) =>
  financeMutation('POST', '/api/user/agent/balance-transfers', payload, verify)

export const previewCommissionBackfill = (trade_no: string) =>
  get<CommissionBackfillPreview>('/api/agent/admin/commission-backfills', {
    trade_no,
  })
export const getCommissionBackfillHistory = (params: AgentListParams) =>
  get<AgentPage<BackfillRecord>>(
    '/api/agent/admin/commission-backfills/history',
    params
  )
export const backfillCommissions = (
  payload: CommissionBackfillRequest,
  verify: FinanceVerification
) =>
  financeMutation(
    'POST',
    '/api/agent/admin/commission-backfills',
    payload,
    verify
  )
