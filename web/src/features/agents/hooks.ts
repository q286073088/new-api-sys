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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useSecureVerification } from '@/features/auth/secure-verification'
import { handleServerError } from '@/lib/handle-server-error'
import { AuthOperationError } from '@/lib/secure-verification'
import { useAuthStore } from '@/stores/auth-store'

import { getAgentOverview } from './api'
import type { FinanceVerification } from './lib/finance-mutation'

export function useAgentScope() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const sid = useAuthStore((state) => state.auth.session?.sid)
  return ['agents', userId, sid] as const
}

export function useAgentCenterVisible(): boolean {
  const scope = useAgentScope()
  const query = useQuery({
    queryKey: [...scope, 'overview'],
    queryFn: getAgentOverview,
    enabled: !!scope[1],
    meta: { errorToast: false },
  })
  return (
    !!scope[1] &&
    query.isSuccess &&
    query.data.settings.enabled === true &&
    query.data.member?.enabled === true &&
    query.data.member.effective_enabled === true
  )
}

export function useAgentMutation<T>(
  mutationFn: (variables: T, verify: FinanceVerification) => Promise<void>,
  onSuccess?: () => void
) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const scope = useAgentScope()
  const verification = useSecureVerification()
  const mutation = useMutation({
    mutationFn: (variables: T) =>
      mutationFn(variables, verification.requestVerification),
    retry: false,
    gcTime: 0,
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: scope })
      toast.success(t('Saved successfully'))
      onSuccess?.()
    },
    // A failed action may reflect a concurrent transition or a changed balance.
    onError: (error) => {
      if (
        error instanceof AuthOperationError &&
        error.code === 'AUTH_CANCELLED'
      ) {
        return
      }
      handleServerError(error)
      void client.invalidateQueries({ queryKey: scope })
    },
  })
  return { ...mutation, dialogProps: verification.dialogProps }
}
