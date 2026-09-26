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
import type { NodeChannelPolicy, SystemInstance } from './types'

export type NodeChannelPolicies = Record<string, number[]>

export function isChannelIdList(value: unknown): value is number[] {
  return (
    Array.isArray(value) &&
    value.every((id) => Number.isSafeInteger(id) && id > 0)
  )
}

export function isValidNodeName(node: string): boolean {
  // Match the server's Unicode character count and whitespace/control rules.
  return (
    node.length > 0 &&
    [...node].length <= 128 &&
    !/^\p{White_Space}|\p{White_Space}$/u.test(node) &&
    !/\p{Cc}/u.test(node)
  )
}

export function parseNodeChannelPolicies(
  raw: string
): NodeChannelPolicies | null {
  try {
    const value: unknown = JSON.parse(raw)
    if (!value || typeof value !== 'object' || Array.isArray(value)) return null
    if (
      !Object.entries(value).every(
        ([node, ids]) => isValidNodeName(node) && isChannelIdList(ids)
      )
    ) {
      return null
    }
    return value as NodeChannelPolicies
  } catch {
    return null
  }
}

export function reportedChannelPolicy(
  instance?: SystemInstance
): NodeChannelPolicy | null {
  const policy = instance?.info?.channel_policy
  if (
    !policy ||
    (policy.source !== 'environment' && policy.source !== 'admin') ||
    !isChannelIdList(policy.excluded_channel_ids)
  ) {
    return null
  }
  return policy
}

export function channelPolicySyncState(
  instance: SystemInstance | undefined,
  desired: number[] | undefined,
  heartbeatBeforeSave?: number
): 'unreported' | 'offline' | 'pending' | 'matched' {
  const policy = reportedChannelPolicy(instance)
  if (!policy || !instance) return 'unreported'
  const expired =
    Date.now() / 1000 - instance.last_seen_at > instance.stale_after_seconds
  if (instance.status !== 'online' || expired) return 'offline'
  if (
    heartbeatBeforeSave !== undefined &&
    instance.last_seen_at <= heartbeatBeforeSave
  ) {
    return 'pending'
  }
  if (desired === undefined) {
    return policy.source === 'environment' ? 'matched' : 'pending'
  }
  const reported = new Set(policy.excluded_channel_ids)
  const expected = new Set(desired)
  return policy.source === 'admin' &&
    reported.size === expected.size &&
    [...expected].every((id) => reported.has(id))
    ? 'matched'
    : 'pending'
}
