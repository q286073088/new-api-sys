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
import { webcrypto, createHash } from 'node:crypto'

import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import type { SecurityProof } from '@/features/auth/secure-verification/types'
import { api } from '@/lib/api'

import {
  applyWithdrawal,
  cancelWithdrawal,
  createAgentLevel,
  failWithdrawal,
  payWithdrawal,
  reverseCommissions,
  reviewWithdrawal,
  saveAgentSettings,
  saveBankCard,
  updateAgentLevel,
  updateAgentMember,
} from '../api'
import { financeMutation } from '../lib/finance-mutation'

const proof: SecurityProof = {
  scope: 'agent.finance',
  method: 'password',
  proof_token: 'single-use-proof',
  expires_at: 4_000_000_000,
}
beforeEach(() => {
  vi.stubGlobal('crypto', webcrypto)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

it('binds UTF-8 JSON bytes to the proof without disclosing bank data in context', async () => {
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true } })
  const verify = vi.fn().mockResolvedValue(proof)
  const payload = {
    account_name: '收款人',
    bank_name: '示例银行',
    branch: '分行',
    card_number: '6222021234567890123',
  }
  const body = JSON.stringify(payload)
  await financeMutation('PUT', '/api/user/agent/bank-card', payload, verify)
  expect(verify).toHaveBeenCalledExactlyOnceWith({
    scope: 'agent.finance',
    context: {
      method: 'PUT',
      path: '/api/user/agent/bank-card',
      body_hash: createHash('sha256').update(body, 'utf8').digest('hex'),
    },
  })
  expect(JSON.stringify(verify.mock.calls)).not.toContain(payload.card_number)
  expect(JSON.stringify(verify.mock.calls)).not.toContain(payload.account_name)
  expect(request).toHaveBeenCalledExactlyOnceWith({
    method: 'PUT',
    url: '/api/user/agent/bank-card',
    data: body,
    singleUseAuthorization: true,
    headers: {
      'Content-Type': 'application/json',
      'X-Security-Proof': proof.proof_token,
    },
  })
})

it.each([
  null,
  { ...proof, method: 'session' },
  { ...proof, scope: 'passkey.register' },
])(
  'does not mutate after cancelled or incompatible verification: %s',
  async (returnedProof) => {
    const request = vi.spyOn(api, 'request')
    await expect(
      financeMutation(
        'POST',
        '/api/user/agent/withdrawals',
        { amount_cents: 10000, request_key: 'uuid' },
        vi.fn().mockResolvedValue(returnedProof)
      )
    ).rejects.toThrow()
    expect(request).not.toHaveBeenCalled()
  }
)

it('propagates a business rejection instead of treating it as success', async () => {
  vi.spyOn(api, 'request').mockResolvedValue({
    data: { success: false, message: 'Insufficient balance' },
  })
  await expect(
    financeMutation(
      'POST',
      '/api/user/agent/withdrawals',
      { amount_cents: 10000, request_key: 'uuid' },
      vi.fn().mockResolvedValue(proof)
    )
  ).rejects.toThrow('Insufficient balance')
})

it('protects every financial write while keeping owner cancellation exempt', async () => {
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true } })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  const verify = vi.fn().mockResolvedValue(proof)
  await saveBankCard(
    { account_name: 'A', bank_name: 'B', branch: 'C', card_number: '12345678' },
    verify
  )
  await applyWithdrawal({ amount_cents: 10000, request_key: 'uuid' }, verify)
  await createAgentLevel({ name: 'Level', rate_bps: 0, enabled: true }, verify)
  await updateAgentLevel(
    4,
    { name: 'Level', rate_bps: 100, enabled: false },
    verify
  )
  await updateAgentMember(
    7,
    { level_id: 4, enabled: true, override_rate_bps: null },
    verify
  )
  await reviewWithdrawal(5, { approve: false, reason: 'Invalid' }, verify)
  await payWithdrawal(5, { bank_reference: 'ref', paid_at: 10 }, verify)
  await failWithdrawal(5, 'Failed', verify)
  await reverseCommissions(
    { trade_no: 'trade', reason: 'Refund', external_reference: 'refund' },
    verify
  )
  await saveAgentSettings(
    JSON.stringify({
      enabled: false,
      delay_days: 3,
      minimum_withdrawal_cents: 10000,
      withdrawal_fee_bps: 0,
    }),
    verify
  )
  expect(
    request.mock.calls.map(([config]) => [config?.method, config?.url])
  ).toEqual([
    ['PUT', '/api/user/agent/bank-card'],
    ['POST', '/api/user/agent/withdrawals'],
    ['POST', '/api/agent/admin/levels'],
    ['PUT', '/api/agent/admin/levels/4'],
    ['PUT', '/api/agent/admin/members/7'],
    ['POST', '/api/withdrawal/admin/5/review'],
    ['POST', '/api/withdrawal/admin/5/pay'],
    ['POST', '/api/withdrawal/admin/5/fail'],
    ['POST', '/api/agent/admin/commission-reversals'],
    ['PUT', '/api/option/'],
  ])
  expect(verify).toHaveBeenCalledTimes(10)
  await cancelWithdrawal(5)
  expect(post).toHaveBeenCalledExactlyOnceWith(
    '/api/user/agent/withdrawals/5/cancel',
    {}
  )
  expect(verify).toHaveBeenCalledTimes(10)
})
