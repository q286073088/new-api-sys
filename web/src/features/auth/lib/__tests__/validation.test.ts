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
import { describe, expect, it } from 'vitest'

import { getAccountEmailPolicyViolation } from '../validation'

describe('getAccountEmailPolicyViolation', () => {
  const allowedDomains = ['qq.com', 'gmail.com']

  it('accepts a whitelisted domain regardless of case and surrounding spaces', () => {
    expect(
      getAccountEmailPolicyViolation('  User@QQ.com ', { allowedDomains })
    ).toBeNull()
  })

  it('reports a domain violation when the domain is not whitelisted', () => {
    expect(
      getAccountEmailPolicyViolation('user@example.com', { allowedDomains })
    ).toBe('domain')
  })

  it('rejects every domain when the restriction is enabled with an empty whitelist', () => {
    expect(
      getAccountEmailPolicyViolation('user@qq.com', { allowedDomains: [] })
    ).toBe('domain')
  })

  it('accepts any domain when the domain restriction is disabled', () => {
    expect(getAccountEmailPolicyViolation('user@example.com', {})).toBeNull()
  })

  it('reports an alias violation for "+" or "." before "@" when aliases are restricted', () => {
    const policy = { allowedDomains, aliasRestricted: true }
    expect(getAccountEmailPolicyViolation('user+tag@qq.com', policy)).toBe(
      'alias'
    )
    expect(getAccountEmailPolicyViolation('first.last@qq.com', policy)).toBe(
      'alias'
    )
  })

  it('leaves malformed addresses to the regular email validation', () => {
    expect(
      getAccountEmailPolicyViolation('not-an-email', { allowedDomains })
    ).toBeNull()
  })
})
