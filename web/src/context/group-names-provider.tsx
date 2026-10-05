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
import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'

import { getUserGroups } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { GroupNamesContext } from './group-names'

const emptyNames: Record<string, string> = {}

export function GroupNamesProvider(props: { children: ReactNode }) {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const groups = useQuery({
    queryKey: ['user-groups'],
    queryFn: async () => requireServerSuccess(await getUserGroups()),
    enabled: !!userId,
    staleTime: 30_000,
  })
  return (
    <GroupNamesContext
      value={userId ? (groups.data?.group_names ?? emptyNames) : emptyNames}
    >
      {props.children}
    </GroupNamesContext>
  )
}
