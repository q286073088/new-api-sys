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
/** Pending registration metadata; never used as an authentication credential. */
export interface ReferralAttribution {
  aff_code: string
  invite_source: string
}

const ATTRIBUTION_KEY = 'pending_referral_attribution'
const LEGACY_AFFILIATE_KEY = 'aff'

/** Match the server's control-character and Unicode code-point limits. */
export function normalizeInviteSource(value: string): string | null {
  if (/[\p{Cc}\p{Cs}]/u.test(value)) return null
  const source = value.trim()
  return [...source].length <= 64 ? source : null
}

export function getReferralAttribution(): ReferralAttribution {
  const empty = { aff_code: '', invite_source: '' }
  if (typeof window === 'undefined') return empty
  try {
    const stored = window.localStorage.getItem(ATTRIBUTION_KEY)
    if (stored !== null) {
      const pair: unknown = JSON.parse(stored)
      if (
        !pair ||
        typeof pair !== 'object' ||
        !('aff_code' in pair) ||
        typeof pair.aff_code !== 'string'
      ) {
        return empty
      }
      const code = pair.aff_code.trim()
      const source =
        'invite_source' in pair && typeof pair.invite_source === 'string'
          ? normalizeInviteSource(pair.invite_source)
          : ''
      return code ? { aff_code: code, invite_source: source ?? '' } : empty
    }
    // Old clients stored only the code. Never attach an independently stored source.
    return {
      aff_code: window.localStorage.getItem(LEGACY_AFFILIATE_KEY)?.trim() ?? '',
      invite_source: '',
    }
  } catch {
    return empty
  }
}

export function clearReferralAttribution(): void {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.removeItem(ATTRIBUTION_KEY)
    window.localStorage.removeItem(LEGACY_AFFILIATE_KEY)
  } catch {
    // Storage may be unavailable in privacy-restricted browsers.
  }
}

export function getAffiliateCode(): string {
  return getReferralAttribution().aff_code
}

export function saveAffiliateCode(code: string, source = ''): void {
  if (typeof window === 'undefined') return
  const aff = code.trim()
  if (!aff) {
    clearReferralAttribution()
    return
  }
  try {
    // One atomic record prevents mixing the code from one link with another source.
    window.localStorage.setItem(
      ATTRIBUTION_KEY,
      JSON.stringify({
        aff_code: aff,
        invite_source: normalizeInviteSource(source) ?? '',
      })
    )
    window.localStorage.removeItem(LEGACY_AFFILIATE_KEY)
  } catch {
    // Registration must still work when browser storage is unavailable.
  }
}

export function captureReferralAttribution(search: string): void {
  const params = new URLSearchParams(search)
  if (!params.has('aff') && !params.has('a')) return
  const code = params.has('aff')
    ? (params.get('aff') ?? '')
    : (params.get('a') ?? '')
  const source = params.has('source')
    ? (params.get('source') ?? '')
    : (params.get('s') ?? '')
  saveAffiliateCode(code, source)
}
