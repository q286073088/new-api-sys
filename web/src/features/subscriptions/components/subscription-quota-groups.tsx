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
import { useTranslation } from 'react-i18next'

import { GroupBadge } from '@/components/group-badge'

export function SubscriptionQuotaGroups(props: {
  groups?: string[]
  compact?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='flex min-w-0 items-start gap-1 text-xs'>
      {!props.compact && (
        <span className='text-muted-foreground shrink-0 leading-5'>
          {t('Plan quota groups')}:
        </span>
      )}
      <div className='flex min-w-0 flex-1 flex-wrap gap-1 leading-5'>
        {props.groups?.length ? (
          props.groups.map((group) => (
            <GroupBadge
              key={group}
              group={group}
              className='max-w-full text-xs'
            />
          ))
        ) : (
          <span>{t('All accessible groups')}</span>
        )}
      </div>
    </div>
  )
}
