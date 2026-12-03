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
import { skipToken, useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { usePermission } from '@/hooks/use-permission'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { getAgentAccount, getAgentLevels, getAgentMembers } from './api'
import { AccountSummary } from './components/account-summary'
import { AgentSettingsPanel } from './components/agent-settings'
import { AgentTable } from './components/agent-table'
import { CommissionBackfillPanel } from './components/commission-backfill-panel'
import { CommissionTable } from './components/commission-table'
import { LedgerTable } from './components/ledger-table'
import { LevelEditor } from './components/level-editor'
import { MemberEditor } from './components/member-editor'
import { ReversalPanel } from './components/reversal-panel'
import { UserFilter } from './components/user-filter'
import { useAgentScope } from './hooks'
import { useAgentFormat } from './lib/format'
import type { AgentLevel, AgentMember } from './types'

function AgentAccounts() {
  const { t } = useTranslation()
  const scope = useAgentScope()
  const [userId, setUserId] = useState<number>()
  const query = useQuery({
    queryKey: [...scope, 'account', userId],
    queryFn: userId === undefined ? skipToken : () => getAgentAccount(userId),
  })
  return (
    <div className='space-y-4'>
      <UserFilter onApply={setUserId} />
      {userId === undefined && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Enter a user ID to inspect the agent account. Leave blank to view all records.'
          )}
        </p>
      )}
      {userId !== undefined && query.isPending && <LoadingState />}
      {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
      {userId !== undefined && query.data && (
        <AccountSummary overview={query.data} />
      )}
      <h3 className='font-medium'>{t('Commissions')}</h3>
      <CommissionTable admin userId={userId} />
      <h3 className='font-medium'>{t('Account ledger')}</h3>
      <LedgerTable admin userId={userId} />
    </div>
  )
}

export function AgentAdmin() {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const canRead = usePermission('agent', 'read')
  const canWrite = usePermission('agent', 'write')
  const canReverse = usePermission('agent_reversal', 'write')
  const canBackfill = usePermission('commission_backfill', 'write')
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const [level, setLevel] = useState<AgentLevel | null | undefined>()
  const [member, setMember] = useState<AgentMember | null | undefined>()
  const levelColumns: ColumnDef<AgentLevel>[] = [
    { accessorKey: 'id', header: t('Level ID') },
    { accessorKey: 'name', header: t('Level name') },
    {
      id: 'rate',
      header: t('Commission rate'),
      cell: ({ row }) => fmt.rate(row.original.rate_bps),
    },
    {
      id: 'enabled',
      header: t('Status'),
      cell: ({ row }) => (row.original.enabled ? t('Enabled') : t('Disabled')),
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) =>
        canWrite && (
          <Button
            variant='outline'
            size='sm'
            onClick={() => setLevel(row.original)}
          >
            {t('Edit')}
          </Button>
        ),
    },
  ]
  const memberColumns: ColumnDef<AgentMember>[] = [
    { accessorKey: 'user_id', header: t('Agent user ID') },
    { accessorKey: 'level_id', header: t('Level ID') },
    { accessorKey: 'level_name', header: t('Level name') },
    {
      id: 'rate',
      header: t('Commission rate'),
      cell: ({ row }) =>
        row.original.rate_bps == null ? '—' : fmt.rate(row.original.rate_bps),
    },
    {
      id: 'override',
      header: t('Override rate'),
      cell: ({ row }) =>
        row.original.override_rate_bps === null
          ? t('Inherit level rate')
          : fmt.rate(row.original.override_rate_bps),
    },
    {
      id: 'enabled',
      header: t('Status'),
      cell: ({ row }) =>
        (row.original.effective_enabled ?? row.original.enabled)
          ? t('Enabled')
          : t('Disabled'),
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) =>
        canWrite && (
          <Button
            variant='outline'
            size='sm'
            onClick={() => setMember(row.original)}
          >
            {t('Edit')}
          </Button>
        ),
    },
  ]
  let initialTab = 'backfills'
  if (canReverse) initialTab = 'reversals'
  if (canRead || canWrite) initialTab = 'levels'
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Agent Management')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <Tabs defaultValue={initialTab}>
          <TabsList className='h-auto flex-wrap'>
            {(canRead || canWrite) && (
              <>
                <TabsTrigger value='levels'>{t('Agent levels')}</TabsTrigger>
                <TabsTrigger value='members'>{t('Agent members')}</TabsTrigger>
              </>
            )}
            {canRead && (
              <TabsTrigger value='accounts'>
                {t('Accounts and commissions')}
              </TabsTrigger>
            )}
            {canReverse && (
              <TabsTrigger value='reversals'>
                {t('Commission Reversals')}
              </TabsTrigger>
            )}
            {canBackfill && (
              <TabsTrigger value='backfills'>
                {t('Commission backfills')}
              </TabsTrigger>
            )}
            {isRoot && (
              <TabsTrigger value='settings'>{t('Agent settings')}</TabsTrigger>
            )}
          </TabsList>
          {(canRead || canWrite) && (
            <>
              <TabsContent value='levels'>
                <div className='space-y-3'>
                  {canWrite && (
                    <Button onClick={() => setLevel(null)}>
                      {t('Add agent level')}
                    </Button>
                  )}
                  {canRead && (
                    <AgentTable
                      name='levels'
                      columns={levelColumns}
                      fetchPage={getAgentLevels}
                    />
                  )}
                </div>
              </TabsContent>
              <TabsContent value='members'>
                <div className='space-y-3'>
                  {canWrite && (
                    <Button onClick={() => setMember(null)}>
                      {t('Assign agent membership')}
                    </Button>
                  )}
                  {canRead && (
                    <AgentTable
                      name='members'
                      columns={memberColumns}
                      fetchPage={getAgentMembers}
                    />
                  )}
                </div>
              </TabsContent>
            </>
          )}
          {canRead && (
            <TabsContent value='accounts'>
              <AgentAccounts />
            </TabsContent>
          )}
          {canReverse && (
            <TabsContent value='reversals'>
              <ReversalPanel />
            </TabsContent>
          )}
          {canBackfill && (
            <TabsContent value='backfills'>
              <CommissionBackfillPanel />
            </TabsContent>
          )}
          {isRoot && (
            <TabsContent value='settings'>
              <AgentSettingsPanel />
            </TabsContent>
          )}
        </Tabs>
        {level !== undefined && canWrite && (
          <LevelEditor level={level} onClose={() => setLevel(undefined)} />
        )}
        {member !== undefined && canWrite && (
          <MemberEditor member={member} onClose={() => setMember(undefined)} />
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
