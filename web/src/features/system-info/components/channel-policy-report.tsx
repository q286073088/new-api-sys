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

import { Badge } from '@/components/ui/badge'

import {
  channelPolicySyncState,
  reportedChannelPolicy,
} from '../channel-policy'
import type { SystemInstance } from '../types'

type Props = {
  instance?: SystemInstance
  expected?: { ids: number[] | undefined; heartbeatBeforeSave?: number }
  unavailable?: boolean
}

export function ChannelPolicyReport(props: Props) {
  const { t } = useTranslation()
  const policy = reportedChannelPolicy(props.instance)
  let status = t(
    'Policy not reported; deploy a supported version to verify application.'
  )
  if (props.unavailable) {
    status = t('Unable to verify synchronization')
  } else if (props.expected) {
    const state = channelPolicySyncState(
      props.instance,
      props.expected.ids,
      props.expected.heartbeatBeforeSave
    )
    if (state === 'offline') {
      status = t('Node offline; last report is not proof of application')
    }
    if (state === 'pending') status = t('Waiting for node synchronization')
    if (state === 'matched') {
      status = t('Reported policy matches saved settings')
    }
  } else if (policy) {
    status = t('Last reported policy')
  }
  return (
    <div className='space-y-1 text-xs' aria-live='polite'>
      {policy && (
        <div className='flex flex-wrap items-center gap-1'>
          <Badge variant='outline'>
            {policy.source === 'admin'
              ? t('Admin override')
              : t('Environment fallback')}
          </Badge>
          <span>
            {t('Reported exclusions')}:{' '}
            {policy.excluded_channel_ids.length
              ? policy.excluded_channel_ids.map((id) => `#${id}`).join(', ')
              : t('No channels excluded')}
          </span>
        </div>
      )}
      <p className='text-muted-foreground'>{status}</p>
    </div>
  )
}
