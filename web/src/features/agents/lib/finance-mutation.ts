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
import type {
  RequestVerificationOptions,
  SecurityProof,
} from '@/features/auth/secure-verification/types'
import { api } from '@/lib/api'
import { AuthOperationError } from '@/lib/secure-verification'
import { requireServerSuccess } from '@/lib/server-error-message'

export type FinanceVerification = (
  operation: RequestVerificationOptions
) => Promise<SecurityProof | null>

/** The proof and the request bind to the very same UTF-8 JSON bytes. */
export async function financeMutation(
  method: 'POST' | 'PUT',
  path: string,
  payload: object,
  requestVerification: FinanceVerification
): Promise<void> {
  const body = JSON.stringify(payload)
  const hash = await crypto.subtle.digest(
    'SHA-256',
    new TextEncoder().encode(body)
  )
  const body_hash = Array.from(new Uint8Array(hash), (byte) =>
    byte.toString(16).padStart(2, '0')
  ).join('')
  const proof = await requestVerification({
    scope: 'agent.finance',
    context: { method, path, body_hash },
  })
  if (!proof) {
    throw new AuthOperationError('Verification cancelled.', 'AUTH_CANCELLED')
  }
  if (proof.scope !== 'agent.finance' || proof.method === 'session') {
    throw new AuthOperationError(
      'No verification method is available for this action.',
      'AUTH_METHOD_UNAVAILABLE'
    )
  }
  requireServerSuccess(
    (
      await api.request({
        method,
        url: path,
        data: body,
        singleUseAuthorization: true,
        headers: {
          'Content-Type': 'application/json',
          'X-Security-Proof': proof.proof_token,
        },
      })
    ).data
  )
}
