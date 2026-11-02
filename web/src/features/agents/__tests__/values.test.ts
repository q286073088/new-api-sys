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
import { expect, it } from 'vitest'

import {
  decimalToUnits,
  moneyInput,
  rateInput,
  unitsToDecimal,
  parseAgentPath,
  maskBankCard,
} from '../lib/values'

it('converts exact decimal CNY and percentages without floating-point rounding', () => {
  expect(decimalToUnits('0.29')).toBe(29)
  expect(decimalToUnits(' 100.01 ')).toBe(10001)
  expect(decimalToUnits('0')).toBe(0)
  expect(unitsToDecimal(10001)).toBe('100.01')
  expect(rateInput('invalid').safeParse('0').success).toBe(true)
  expect(rateInput('invalid').safeParse('100.01').success).toBe(false)
  expect(moneyInput('invalid', 10000, 20000).safeParse('100.00').success).toBe(
    true
  )
  expect(moneyInput('invalid', 10000, 20000).safeParse('99.99').success).toBe(
    false
  )
})
it.each(['1.001', '-1', '1e3', 'NaN', '', '90000000000000.01'])(
  'rejects invalid/overflow cash input %s',
  (value) => {
    expect(decimalToUnits(value)).toBeNull()
  }
)
it('preserves near-to-far node ordering and validates malformed paths', () => {
  const nodes = [
    { user_id: 2, level_id: 1, rate_bps: 0, active: false },
    { user_id: 3, level_id: 2, rate_bps: 100, active: true },
  ]
  expect(parseAgentPath(JSON.stringify(nodes))).toEqual(nodes)
  expect(parseAgentPath('[]')).toEqual([])
  expect(parseAgentPath('{')).toBeNull()
  expect(parseAgentPath('[{"user_id":1}]')).toBeNull()
})
it('only exposes the final four digits in list bank-card displays', () => {
  expect(maskBankCard('6222 0212 3456 7890')).toBe('•••• 7890')
  expect(maskBankCard('****7890')).toBe('•••• 7890')
  expect(maskBankCard('')).toBe('••••')
})
