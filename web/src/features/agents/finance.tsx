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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { usePermission } from '@/hooks/use-permission'

import { UserFilter } from './components/user-filter'
import { WithdrawalDetailDialog } from './components/withdrawal-detail'
import { WithdrawalTable } from './components/withdrawal-table'
import type { AgentWithdrawal } from './types'

export function WithdrawalFinance() {
  const { t } = useTranslation()
  const canRead = usePermission('withdrawal', 'read')
  const [userId, setUserId] = useState<number>()
  const [selected, setSelected] = useState<AgentWithdrawal | null>(null)
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Withdrawal Finance')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        {canRead && (
          <div className='space-y-4'>
            <UserFilter onApply={setUserId} />
            <WithdrawalTable admin userId={userId} onDetails={setSelected} />
            {selected && (
              <WithdrawalDetailDialog
                key={selected.id}
                withdrawal={selected}
                onClose={() => setSelected(null)}
              />
            )}
          </div>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
