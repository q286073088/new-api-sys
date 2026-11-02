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
import { create } from 'zustand'

export interface WithdrawalRequest {
  amount_cents: number
  request_key: string
}
interface WithdrawalRequests {
  attempts: Record<string, WithdrawalRequest>
  confirm: (scope: string, cents: number) => WithdrawalRequest
  clear: (scope: string) => void
}

// Memory only, scoped to the authenticated session. Survives closing/reopening
// the form or navigating away after a lost response; no bank data is stored.
export const useWithdrawalRequests = create<WithdrawalRequests>((set, get) => ({
  attempts: {},
  confirm: (scope, cents) => {
    const existing = get().attempts[scope]
    if (existing) return existing
    const attempt = { amount_cents: cents, request_key: crypto.randomUUID() }
    set((state) => ({ attempts: { ...state.attempts, [scope]: attempt } }))
    return attempt
  },
  clear: (scope) =>
    set((state) => {
      const attempts = { ...state.attempts }
      delete attempts[scope]
      return { attempts }
    }),
}))
