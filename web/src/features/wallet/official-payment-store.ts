/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { create } from 'zustand'
import { createJSONStorage, persist } from 'zustand/middleware'

import type {
  OfficialPaymentRequest,
  OfficialQuote,
} from './official-payment-api'

export interface OfficialPaymentAttempt {
  userID: number
  request: OfficialPaymentRequest
  quote: OfficialQuote
  requestID: string
  tradeNo?: string
}

// Persist before checkout so a lost response can be retried with the original
// request ID, including after a reload or a mobile provider round trip.
export const useOfficialPaymentStore = create<{
  attempt: OfficialPaymentAttempt | null
  save: (attempt: OfficialPaymentAttempt | null) => void
}>()(
  persist((set) => ({ attempt: null, save: (attempt) => set({ attempt }) }), {
    name: 'official-payment',
    storage: createJSONStorage(() => sessionStorage),
    partialize: (state) => ({ attempt: state.attempt }),
  })
)
