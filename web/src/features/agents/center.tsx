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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ReferralShareLink } from '@/features/wallet/components/referral-share-card'

import { getAgentOverview } from './api'
import { AccountSummary } from './components/account-summary'
import { BalanceTransfer } from './components/balance-transfer'
import { BalanceTransferTable } from './components/balance-transfer-table'
import { BankCardDialog } from './components/bank-card-dialog'
import { CommissionTable } from './components/commission-table'
import { LedgerTable } from './components/ledger-table'
import { WithdrawalApply } from './components/withdrawal-apply'
import { WithdrawalTable } from './components/withdrawal-table'
import { useAgentScope } from './hooks'
import { useBalanceTransferRequests } from './lib/balance-transfer-request'
import { netAvailableCents } from './lib/values'
import { useWithdrawalRequests } from './lib/withdrawal-request'

export function AgentCenter() {
  const { t } = useTranslation()
  const scope = useAgentScope()
  const query = useQuery({
    queryKey: [...scope, 'overview'],
    queryFn: getAgentOverview,
  })
  const [bankOpen, setBankOpen] = useState(false)
  const [applyOpen, setApplyOpen] = useState(false)
  const [transferOpen, setTransferOpen] = useState(false)
  const transferAttempt = useBalanceTransferRequests(
    (state) => state.attempts[JSON.stringify(scope)]
  )
  const attempt = useWithdrawalRequests(
    (state) => state.attempts[JSON.stringify(scope)]
  )
  const overview = query.data
  const canApply =
    !!overview &&
    overview.settings.enabled &&
    overview.account.debt_cents === 0 &&
    netAvailableCents(overview.account) >=
      overview.settings.minimum_withdrawal_cents
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Agent center')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button
          variant='outline'
          disabled={
            !transferAttempt &&
            (!overview || netAvailableCents(overview.account) <= 0)
          }
          onClick={() => setTransferOpen(true)}
        >
          {transferAttempt
            ? t('Retry same transfer')
            : t('Transfer to API balance')}
        </Button>
        <Button variant='outline' onClick={() => setBankOpen(true)}>
          {t('Bank card')}
        </Button>
        <Button
          disabled={!canApply && !attempt}
          onClick={() => setApplyOpen(true)}
        >
          {attempt ? t('Retry same withdrawal') : t('Apply for withdrawal')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='space-y-5'>
          {query.isPending && <LoadingState />}
          {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
          {overview && (
            <>
              <AccountSummary overview={overview} />
              {overview.member &&
                (overview.member.effective_enabled ??
                  overview.member.enabled) &&
                overview.settings.enabled &&
                overview.invite_code && (
                  <Card>
                    <CardHeader>
                      <CardTitle>{t('Agent invitation')}</CardTitle>
                    </CardHeader>
                    <CardContent>
                      <ReferralShareLink affiliateCode={overview.invite_code} />
                      <p className='text-muted-foreground mt-3 text-sm'>
                        {t(
                          'Commissions become available after {{days}} days.',
                          { days: overview.settings.delay_days }
                        )}
                      </p>
                    </CardContent>
                  </Card>
                )}
            </>
          )}
          <Tabs defaultValue='commissions'>
            <TabsList className='flex-wrap'>
              <TabsTrigger value='commissions'>{t('Commissions')}</TabsTrigger>
              <TabsTrigger value='ledger'>{t('Account ledger')}</TabsTrigger>
              <TabsTrigger value='withdrawals'>{t('Withdrawals')}</TabsTrigger>
              <TabsTrigger value='transfers'>
                {t('Balance transfers')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value='commissions'>
              <CommissionTable />
            </TabsContent>
            <TabsContent value='ledger'>
              <LedgerTable />
            </TabsContent>
            <TabsContent value='transfers'>
              <BalanceTransferTable />
            </TabsContent>
            <TabsContent value='withdrawals'>
              <WithdrawalTable />
            </TabsContent>
          </Tabs>
          {transferOpen && overview && (
            <BalanceTransfer
              overview={overview}
              onClose={() => setTransferOpen(false)}
            />
          )}
          {bankOpen && <BankCardDialog onClose={() => setBankOpen(false)} />}
          {applyOpen && overview && (
            <WithdrawalApply
              overview={overview}
              onClose={() => setApplyOpen(false)}
            />
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
