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
import { api } from '@/lib/api'

import type { CacheStats } from './types'

export async function getCacheStats(): Promise<{
  success: boolean
  message?: string
  data?: CacheStats
}> {
  const res = await api.get('/api/option/channel_affinity_cache', {
    disableDuplicate: true,
  } as Record<string, unknown>)
  return res.data
}

export async function clearAllCache(): Promise<{
  success: boolean
  message?: string
}> {
  const res = await api.delete('/api/option/channel_affinity_cache', {
    params: { all: true },
  })
  return res.data
}

export async function clearRuleCache(
  ruleName: string
): Promise<{ success: boolean; message?: string }> {
  const res = await api.delete('/api/option/channel_affinity_cache', {
    params: { rule_name: ruleName },
  })
  return res.data
}

export interface AffinityRequestFilter {
  kind:
    | 'request_path'
    | 'non_streaming'
    | 'responses_websocket'
    | 'task_plugin_identity'
    | 'node_channel_excluded'
  request_path?: string
  task_plugin_key?: string
  task_plugin_keys?: string[]
  task_plugin_channel_types?: number[]
}

export interface AffinityBindingChannel {
  id: number
  name: string
  status: number
}

export interface AffinityBinding {
  channel_id: number
  channel_name: string
  channel_status: number
  revision: number
  manual: boolean
  channels: AffinityBindingChannel[]
}

export async function getAffinityBinding(params: {
  cache_key_fp: string
  model?: string
  group?: string
  request_path?: string
  rule_name: string
  request_filters?: AffinityRequestFilter[]
}): Promise<{
  success: boolean
  message?: string
  data?: AffinityBinding | null
}> {
  const res = await api.get('/api/option/channel_affinity_cache/binding', {
    params: {
      ...params,
      request_filters: JSON.stringify(params.request_filters),
    },
    disableDuplicate: true,
  } as Record<string, unknown>)
  return res.data
}

export async function updateAffinityBinding(params: {
  cache_key_fp: string
  channel_id: number
  expected_revision: number
  model: string
  group: string
  request_path?: string
  rule_name: string
  request_filters: AffinityRequestFilter[]
}): Promise<{
  success: boolean
  message?: string
  data?: { channel_id: number }
}> {
  const res = await api.patch(
    '/api/option/channel_affinity_cache/binding',
    params
  )
  return res.data
}

export async function clearAffinityBinding(
  cacheKeyFingerprint: string
): Promise<{
  success: boolean
  message?: string
  data?: { deleted: boolean }
}> {
  const res = await api.delete('/api/option/channel_affinity_cache', {
    params: { cache_key_fp: cacheKeyFingerprint },
  })
  return res.data
}

export async function getAffinityUsageCache(params: {
  rule_name: string
  using_group: string
  key_hint: string
  key_fp: string
}): Promise<{ success: boolean; message?: string; data?: unknown }> {
  const res = await api.get('/api/log/channel_affinity_usage_cache', {
    params,
    disableDuplicate: true,
  } as Record<string, unknown>)
  return res.data
}
