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
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { ErrorState } from '@/components/error-state'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { normalizeInviteSource } from '@/features/auth/lib/storage'

import { useAffiliate } from '../hooks/use-affiliate'
import { generateAffiliateLink } from '../lib/affiliate'

/** Shared channel editor, link preview and copy action for referrals and wallet. */
export function ReferralShareLink(props: {
  affiliateCode: string
  loading?: boolean
}) {
  const { t } = useTranslation()
  const id = useId()
  const [channel, setChannel] = useState('')
  const source = normalizeInviteSource(channel)
  const link = generateAffiliateLink(props.affiliateCode, channel)

  if (props.loading) return <Skeleton className='h-24 w-full rounded-lg' />

  return (
    <div className='min-w-0 space-y-2'>
      <div className='space-y-1.5'>
        <Label htmlFor={id}>{t('Invite channel (optional)')}</Label>
        <Input
          id={id}
          value={channel}
          onChange={(event) => setChannel(event.target.value)}
          aria-invalid={source === null}
          aria-describedby={`${id}-help`}
          className='bg-background/70'
        />
        <p
          id={`${id}-help`}
          role={source === null ? 'alert' : undefined}
          className={
            source === null
              ? 'text-destructive text-xs'
              : 'text-muted-foreground text-xs'
          }
        >
          {source === null
            ? t('Use at most 64 characters and no control characters.')
            : t('Leave blank to use an untagged referral link.')}
        </p>
      </div>
      <div className='flex min-w-0 items-center gap-2'>
        <Input
          value={link}
          readOnly
          aria-label={t('Referral link')}
          className='border-muted bg-background/70 h-9 min-w-0 flex-1 font-mono text-xs'
        />
        {link && (
          <CopyButton
            value={link}
            variant='outline'
            className='bg-background size-9 shrink-0'
            iconClassName='size-4'
            tooltip={t('Copy referral link')}
            aria-label={t('Copy referral link')}
          />
        )}
      </div>
    </div>
  )
}

export function ReferralShareCard() {
  const { t } = useTranslation()
  const affiliate = useAffiliate()
  return (
    <Card data-card-hover='false'>
      <CardHeader className='pb-3'>
        <CardTitle className='text-base'>
          {t('Share your link and earn rewards')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        {affiliate.isError ? (
          <ErrorState onRetry={() => void affiliate.refetch()} />
        ) : (
          <ReferralShareLink
            key={affiliate.affiliateCode}
            affiliateCode={affiliate.affiliateCode}
            loading={affiliate.loading}
          />
        )}
      </CardContent>
    </Card>
  )
}
