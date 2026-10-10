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
import { lazy, Suspense } from 'react'

import { LoadingState } from '@/components/loading-state'
import { useStatus } from '@/hooks/use-status'
import { hasPermission } from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import type { DashboardFilters, QuotaDataItem } from '../../types'

const LazyTokenUsageTrend = lazy(() =>
  import('./token-usage-trend').then((module) => ({
    default: module.TokenUsageTrend,
  }))
)

export function TokenUsageSection(props: {
  filters: DashboardFilters
  models: QuotaDataItem[]
}) {
  const user = useAuthStore((state) => state.auth.user)
  const { status } = useStatus()
  const canViewStatistics = hasPermission(user, 'statistics', 'read')
  if (
    !user ||
    (!canViewStatistics && status?.token_usage_user_enabled !== true)
  ) {
    return null
  }

  return (
    <Suspense fallback={<LoadingState />}>
      <LazyTokenUsageTrend
        key={`${user.id}:${canViewStatistics}`}
        filters={props.filters}
        models={props.models}
        userId={user.id}
        isAdmin={canViewStatistics}
      />
    </Suspense>
  )
}
