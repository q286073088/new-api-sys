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
import { normalizeInviteSource } from '@/features/auth/lib/storage'

// ============================================================================
// Affiliate Functions
// ============================================================================

/**
 * Generate affiliate registration link
 */
export function generateAffiliateLink(
  affCode: string,
  inviteSource = ''
): string {
  if (typeof window === 'undefined' || !affCode) return ''
  const source = normalizeInviteSource(inviteSource)
  if (source === null) return ''
  const url = new URL('/sign-up', window.location.origin)
  url.searchParams.set('aff', affCode)
  if (source) url.searchParams.set('source', source)
  return url.toString()
}
