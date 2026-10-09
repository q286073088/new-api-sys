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
import dayjs from '@/lib/dayjs'
import type { TimeGranularity } from '@/lib/time'

import type { TokenUsagePoint } from '../types'

// Aggregate counts before computing rates. Averaging request/hour percentages
// would give low-volume requests the same weight as high-volume requests.
export function aggregateTokenUsage(
  points: TokenUsagePoint[],
  granularity: TimeGranularity
) {
  const buckets = new Map<number, TokenUsagePoint>()
  for (const point of points) {
    let date = dayjs.unix(point.created_at).startOf(granularity)
    if (granularity === 'week') {
      // Calendar weeks start on Monday, independent of the UI language.
      const day = dayjs.unix(point.created_at).startOf('day')
      date = day.subtract((day.day() + 6) % 7, 'day')
    }
    const timestamp = date.unix()
    const bucket = buckets.get(timestamp)
    if (!bucket) {
      buckets.set(timestamp, { ...point, created_at: timestamp })
      continue
    }
    bucket.input_uncached_tokens += point.input_uncached_tokens
    bucket.output_tokens += point.output_tokens
    bucket.cache_write_tokens += point.cache_write_tokens
    bucket.cache_read_tokens += point.cache_read_tokens
    bucket.input_total_tokens += point.input_total_tokens
    bucket.requests += point.requests
    bucket.included_requests += point.included_requests
  }
  return [...buckets.values()].map((point) => {
    const unknown = point.requests > 0 && point.included_requests === 0
    // Idle buckets sit on the baseline; missing usage from real requests
    // remains unknown and is excluded from the rate.
    let cacheHitRate = point.requests === 0 ? 0 : null
    if (point.input_total_tokens > 0) {
      cacheHitRate = (point.cache_read_tokens / point.input_total_tokens) * 100
    }
    return {
      ...point,
      input_uncached_tokens: unknown ? null : point.input_uncached_tokens,
      output_tokens: unknown ? null : point.output_tokens,
      cache_write_tokens: unknown ? null : point.cache_write_tokens,
      cache_read_tokens: unknown ? null : point.cache_read_tokens,
      cache_hit_rate: cacheHitRate,
    }
  })
}
