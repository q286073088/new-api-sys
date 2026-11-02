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
import { z } from 'zod'

import type { AgentOverview, AgentPathNode } from '../types'

export function netAvailableCents(
  account: Pick<AgentOverview['account'], 'available_cents' | 'debt_cents'>
): number {
  return account.available_cents - account.debt_cents
}

// These are cash amounts in fixed CNY, never gateway quota or configurable USD.
export const MAX_AGENT_CENTS = 9_000_000_000_000_000
export function decimalToUnits(input: string): number | null {
  const value = input.trim()
  if (!/^\d+(?:\.\d{1,2})?$/.test(value)) return null
  const [whole, fraction = ''] = value.split('.')
  const units = BigInt(whole) * 100n + BigInt(fraction.padEnd(2, '0'))
  if (units > BigInt(MAX_AGENT_CENTS)) return null
  return Number(units)
}

export function unitsToDecimal(units: number): string {
  const value = BigInt(units)
  return `${value / 100n}.${String(value % 100n).padStart(2, '0')}`
}

export function moneyInput(
  message: string,
  minimum = 1,
  maximum = MAX_AGENT_CENTS
) {
  return z.string().refine((value) => {
    const units = decimalToUnits(value)
    return units !== null && units >= minimum && units <= maximum
  }, message)
}

export function rateInput(message: string, maximum = 10000) {
  return moneyInput(message, 0, maximum)
}

export function parseAgentPath(snapshot: string): AgentPathNode[] | null {
  try {
    const parsed: unknown = JSON.parse(snapshot)
    const result = z
      .array(
        z.object({
          user_id: z.number().int().positive(),
          level_id: z.number().int().nonnegative(),
          rate_bps: z.number().int().min(0).max(10000),
          active: z.boolean(),
        })
      )
      .safeParse(parsed)
    return result.success ? result.data : null
  } catch {
    return null
  }
}

export function maskBankCard(value: string): string {
  const digits = value.replaceAll(/\s/g, '')
  return digits.length > 4 ? `•••• ${digits.slice(-4)}` : '••••'
}
