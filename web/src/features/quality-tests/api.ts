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
import { useIsMutating, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'

import { api } from '@/lib/api'
import {
  createServerError,
  getServerErrorSources,
  requireServerSuccess,
} from '@/lib/server-error-message'

export type QualityTarget = {
  token_id: number
  model: string
  group: string
  endpoint: 'chat' | 'responses'
}
export type QualityJudge = QualityTarget & { instructions: string }
export type QualityTest = QualityTarget & {
  id: number
  name: string
  prompt: string
  expected_answer: string
  judge_model?: string
  judge_instructions?: string
  interval_minutes: number
  enabled: boolean
  public: boolean
  latest_status: QualityStatus | ''
  latest_at: number
  next_run_at: number
  requested_at: number
}
export type QualityStatus =
  | 'passed'
  | 'rejected'
  | 'pending'
  | 'failed'
  | 'running'
export type QualityResult = {
  id: number
  test_id: number
  name: string
  model: string
  group: string
  prompt: string
  expected_answer: string
  answer: string
  status: QualityStatus
  verdict: string
  reason: string
  failure_stage: string
  error?: string
  started_at: number
  finished_at: number
  duration_ms: number
  request_id?: string
  judge_request_id?: string
  // Set when an administrator overrode status; holds the automatic outcome.
  auto_status: QualityStatus | ''
  review_note?: string
  reviewed_by?: number
  reviewed_at: number
}
export type QualityTokenOption = {
  id: number
  name: string
  key: string
  groups: { name: string; models: string[] }[]
}
export type QualitySlot = {
  start: number
  status: QualityStatus | ''
  count: number
}
export type QualitySummary = {
  counts: Record<QualityStatus, number>
  next_run_at: number
  timeline: Record<string, QualitySlot[]>
  timeline_start: number
  server_time: number
}
export type QualityFilters = {
  test_id?: string
  model?: string
  status?: string
  from?: number
  to?: number
}
export type QualityHistory = {
  items: QualityResult[]
  total: number
  page: number
  page_size: number
}
export type QualitySource = {
  remote_url: string
  share_enabled: boolean
}
export type QualitySourceInfo = QualitySource | { source_id: string }
export type QualityRemoteStatus = {
  remote_url?: string
  source_id?: string
  last_success_at: number
  stale: boolean
  error: string
}
export type QualityRead<T> = {
  data: T
  source?: QualityRemoteStatus
}

export function qualitySourceKey(source?: {
  remote_url?: string
  source_id?: string
}) {
  return source?.source_id ?? source?.remote_url
}

export function qualityBase(admin: boolean) {
  return admin ? '/api/quality-tests' : '/api/quality-test-results'
}
export async function qualityGet<T>(path: string, params?: object): Promise<T> {
  return (await qualityRead<T>(path, params)).data
}
export async function qualityRead<T>(
  path: string,
  params?: object,
  signal?: AbortSignal
): Promise<QualityRead<T>> {
  const response = await api.get<{
    success: boolean
    message: string
    data: T
    source?: QualityRemoteStatus
  }>(path, { params, signal })
  requireServerSuccess(response.data)
  return { data: response.data.data, source: response.data.source }
}
export function qualityRemoteStatus(error: unknown) {
  for (const payload of getServerErrorSources(error)) {
    const source = payload.source as QualityRemoteStatus | undefined
    if (
      source &&
      typeof qualitySourceKey(source) === 'string' &&
      typeof source.last_success_at === 'number' &&
      typeof source.stale === 'boolean' &&
      typeof source.error === 'string'
    ) {
      return source
    }
  }
}
export async function qualityWrite<T = void>(
  path: string,
  method: 'post' | 'put' | 'delete' | 'patch',
  data?: unknown
): Promise<T> {
  const response = await api[method]<{
    success: boolean
    message: string
    data: T
  }>(path, data)
  requireServerSuccess(response.data)
  return response.data.data
}
export function useQualitySource(
  admin: boolean,
  enabled = true,
  interval: number | false = false
) {
  const savingSource =
    useIsMutating({ mutationKey: ['quality-test-source'] }) > 0
  return useQuery({
    queryKey: ['quality-test-source', admin],
    queryFn: ({ signal }) =>
      qualityRead<QualitySourceInfo>(
        `${qualityBase(admin)}/source`,
        undefined,
        signal
      ),
    select: (response) => response.data,
    enabled: enabled && !savingSource,
    refetchInterval: interval,
    placeholderData: () => undefined,
  })
}
export function useQualityRead<T>(
  admin: boolean,
  sourceKey: string | undefined,
  resource: 'tasks' | 'summary' | 'results',
  params: object | undefined,
  interval: number | false,
  enabled = true
) {
  const queryClient = useQueryClient()
  const savingSource =
    useIsMutating({ mutationKey: ['quality-test-source'] }) > 0
  const currentSource = queryClient.getQueryData<
    QualityRead<QualitySourceInfo>
  >(['quality-test-source', admin])
  const immediate = useRef(false)
  const queryKey = ['quality-tests', admin, sourceKey, resource, params]
  const path = qualityBase(admin) + (resource === 'tasks' ? '' : `/${resource}`)
  const query = useQuery({
    queryKey,
    queryFn: async ({ signal }) => {
      const response = await qualityRead<T>(
        path,
        { ...params, ...(immediate.current ? { refresh: 1 } : {}) },
        signal
      )
      if ((qualitySourceKey(response.source) ?? '') !== sourceKey) {
        void queryClient.invalidateQueries({
          queryKey: ['quality-test-source'],
        })
        throw createServerError({
          message: 'Invalid quality data source',
          source: response.source,
        })
      }
      return response
    },
    enabled:
      enabled &&
      sourceKey !== undefined &&
      qualitySourceKey(currentSource?.data) === sourceKey &&
      !savingSource,
    refetchInterval: interval,
    placeholderData: () => undefined,
    meta: { errorToast: !sourceKey },
  })
  return {
    ...query,
    async readImmediately() {
      await queryClient.cancelQueries({ queryKey, exact: true })
      immediate.current = true
      try {
        return await query.refetch()
      } finally {
        immediate.current = false
      }
    },
  }
}
// Also used by sidebar visibility; keep its array-shaped data contract.
export function useQualityTests(
  admin: boolean,
  enabled = true,
  sourceKey?: string,
  interval: number | false = false
) {
  const source = useQualitySource(admin, enabled && sourceKey === undefined)
  const query = useQualityRead<QualityTest[]>(
    admin,
    sourceKey ?? qualitySourceKey(source.data),
    'tasks',
    undefined,
    interval,
    enabled
  )
  return { ...query, data: query.data?.data, source: query.data?.source }
}
