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
import type { ColumnDef, PaginationState, Row } from '@tanstack/react-table'
import { ChevronDown, ChevronRight, Search } from 'lucide-react'
import { Fragment, useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePage,
  DataTableRow,
  DataTableView,
  useDataTable,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatNumber, formatQuota } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { getAdminSubscriptionUsage, getUserSubscriptions } from '../api'
import { formatTimestamp } from '../lib'
import type {
  AdminSubscriptionUsage,
  SubscriptionPlanUsage,
  SubscriptionUserUsage,
} from '../types'
import { SubscriptionStatusBadge } from './subscription-status-badge'

const EMPTY_USAGE: AdminSubscriptionUsage = {
  summary: {
    subscription_count: 0,
    user_count: 0,
    amount_used: 0,
    total_amount_used: 0,
    limited_amount_total: 0,
    limited_amount_used: 0,
    limited_amount_remaining: 0,
    unlimited_subscription_count: 0,
  },
  plans: [],
  users: [],
  total_users: 0,
  page: 1,
  page_size: 20,
}

function formatQuotaAmount(value: number): string {
  return formatQuota(Number(value || 0))
}

function usePlanUsageColumns(): ColumnDef<SubscriptionPlanUsage>[] {
  const { t } = useTranslation()
  return useMemo(
    () => [
      {
        accessorKey: 'title',
        header: t('Plan'),
        cell: ({ row }) => (
          <div className='max-w-64 min-w-24 truncate font-medium'>
            {row.original.title || `#${row.original.plan_id}`}
          </div>
        ),
      },
      {
        accessorKey: 'subscription_count',
        header: t('Subscriptions'),
        cell: ({ row }) => formatNumber(row.original.subscription_count),
      },
      {
        accessorKey: 'user_count',
        header: t('Users'),
        cell: ({ row }) => formatNumber(row.original.user_count),
      },
      {
        accessorKey: 'amount_used',
        header: t('Latest period used'),
        cell: ({ row }) => formatQuotaAmount(row.original.amount_used),
      },
      {
        accessorKey: 'total_amount_used',
        header: t('All-time used'),
        cell: ({ row }) => formatQuotaAmount(row.original.total_amount_used),
      },
      {
        accessorKey: 'limited_amount_total',
        header: t('Active limited quota total'),
        cell: ({ row }) => formatQuotaAmount(row.original.limited_amount_total),
      },
      {
        accessorKey: 'limited_amount_used',
        header: t('Active limited quota used'),
        cell: ({ row }) => formatQuotaAmount(row.original.limited_amount_used),
      },
      {
        accessorKey: 'limited_amount_remaining',
        header: t('Active limited quota remaining'),
        cell: ({ row }) =>
          formatQuotaAmount(row.original.limited_amount_remaining),
      },
      {
        accessorKey: 'unlimited_subscription_count',
        header: t('Active unlimited subscriptions'),
        cell: ({ row }) =>
          formatNumber(row.original.unlimited_subscription_count),
      },
    ],
    [t]
  )
}

function useUserUsageColumns(
  expandedUsers: Set<number>,
  toggleExpanded: (userId: number) => void
): ColumnDef<SubscriptionUserUsage>[] {
  const { t } = useTranslation()
  return useMemo(
    () => [
      {
        id: 'expand',
        header: '',
        size: 42,
        enableSorting: false,
        cell: ({ row }) => {
          const user = row.original
          const expanded = expandedUsers.has(user.user_id)
          return (
            <Button
              type='button'
              variant='ghost'
              size='icon-sm'
              aria-label={
                expanded
                  ? t('Collapse subscriptions for {{username}}', {
                      username: user.username || `#${user.user_id}`,
                    })
                  : t('Expand subscriptions for {{username}}', {
                      username: user.username || `#${user.user_id}`,
                    })
              }
              aria-expanded={expanded}
              onClick={() => toggleExpanded(user.user_id)}
            >
              {expanded ? <ChevronDown /> : <ChevronRight />}
            </Button>
          )
        },
      },
      {
        accessorKey: 'username',
        header: t('User'),
        cell: ({ row }) => (
          <div className='min-w-32'>
            <div className='font-medium'>
              {row.original.username || `#${row.original.user_id}`}
            </div>
            <div className='text-muted-foreground text-xs'>
              {t('ID')}: {row.original.user_id}
            </div>
          </div>
        ),
      },
      {
        accessorKey: 'subscription_count',
        header: t('Subscriptions'),
        cell: ({ row }) => formatNumber(row.original.subscription_count),
      },
      {
        accessorKey: 'amount_used',
        header: t('Latest period used'),
        cell: ({ row }) => formatQuotaAmount(row.original.amount_used),
      },
      {
        accessorKey: 'total_amount_used',
        header: t('All-time used'),
        cell: ({ row }) => formatQuotaAmount(row.original.total_amount_used),
      },
      {
        accessorKey: 'limited_amount_total',
        header: t('Active limited quota total'),
        cell: ({ row }) => formatQuotaAmount(row.original.limited_amount_total),
      },
      {
        accessorKey: 'limited_amount_used',
        header: t('Active limited quota used'),
        cell: ({ row }) => formatQuotaAmount(row.original.limited_amount_used),
      },
      {
        accessorKey: 'limited_amount_remaining',
        header: t('Active limited quota remaining'),
        cell: ({ row }) =>
          formatQuotaAmount(row.original.limited_amount_remaining),
      },
      {
        accessorKey: 'unlimited_subscription_count',
        header: t('Active unlimited subscriptions'),
        cell: ({ row }) =>
          formatNumber(row.original.unlimited_subscription_count),
      },
    ],
    [expandedUsers, t, toggleExpanded]
  )
}

function SubscriptionUsageDetails({
  userId,
  planTitles,
}: {
  userId: number
  planTitles: Map<number, string>
}) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['admin-user-subscriptions', userId],
    queryFn: async () => {
      const response = requireServerSuccess(await getUserSubscriptions(userId))
      return response.data || []
    },
    staleTime: 30_000,
  })

  if (query.isError) {
    return <ErrorState onRetry={() => void query.refetch()} />
  }
  if (query.isLoading) {
    return <div className='text-muted-foreground py-3'>{t('Loading...')}</div>
  }
  if (query.data?.length === 0) {
    return (
      <div className='text-muted-foreground py-3'>{t('No subscriptions')}</div>
    )
  }

  return (
    <div role='region' aria-label={t('Subscription details')}>
      <Table withContainer={false} className='min-w-[1000px]'>
        <TableHeader>
          <TableRow>
            <TableHead>{t('Plan')}</TableHead>
            <TableHead>{t('Status')}</TableHead>
            <TableHead>{t('Validity')}</TableHead>
            <TableHead>{t('Next quota reset')}</TableHead>
            <TableHead>{t('Latest period used')}</TableHead>
            <TableHead>{t('All-time used')}</TableHead>
            <TableHead>{t('Remaining')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {query.data?.map(({ subscription }) => {
            // eslint-disable-next-line react-hooks/purity
            const isActive =
              subscription.status === 'active' &&
              subscription.end_time > Date.now() / 1000
            const unlimited = subscription.amount_total <= 0
            const remaining = Math.max(
              subscription.amount_total - subscription.amount_used,
              0
            )
            let remainingDisplay = '—'
            if (isActive) {
              remainingDisplay = unlimited
                ? t('Unlimited')
                : formatQuotaAmount(remaining)
            }
            return (
              <TableRow key={subscription.id}>
                <TableCell className='font-medium'>
                  {planTitles.get(subscription.plan_id) ||
                    `#${subscription.plan_id}`}
                </TableCell>
                <TableCell>
                  <SubscriptionStatusBadge subscription={subscription} />
                </TableCell>
                <TableCell>
                  <div>{formatTimestamp(subscription.start_time)}</div>
                  <div className='text-muted-foreground text-xs'>
                    {t('End')}: {formatTimestamp(subscription.end_time)}
                  </div>
                </TableCell>
                <TableCell>
                  {formatTimestamp(subscription.next_reset_time || 0)}
                </TableCell>
                <TableCell>
                  {formatQuotaAmount(subscription.amount_used)}
                </TableCell>
                <TableCell>
                  {formatQuotaAmount(
                    subscription.amount_used_total ?? subscription.amount_used
                  )}
                </TableCell>
                <TableCell>{remainingDisplay}</TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}

export function SubscriptionUsageAnalysis() {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const [planId, setPlanId] = useState('all')
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [expandedUsers, setExpandedUsers] = useState<Set<number>>(
    () => new Set()
  )
  const toggleExpanded = useCallback((userId: number) => {
    setExpandedUsers((current) => {
      const next = new Set(current)
      if (next.has(userId)) next.delete(userId)
      else next.add(userId)
      return next
    })
  }, [])

  const query = useQuery({
    queryKey: [
      'admin-subscription-usage',
      search.trim(),
      planId,
      pagination.pageIndex,
      pagination.pageSize,
    ],
    queryFn: async () => {
      const response = requireServerSuccess(
        await getAdminSubscriptionUsage({
          search: search.trim() || undefined,
          plan_id: planId === 'all' ? undefined : Number(planId),
          page: pagination.pageIndex + 1,
          page_size: pagination.pageSize,
        })
      )
      return response.data || EMPTY_USAGE
    },
    placeholderData: (previous) => previous,
  })
  const usage = query.data || EMPTY_USAGE
  const planColumns = usePlanUsageColumns()
  const userColumns = useUserUsageColumns(expandedUsers, toggleExpanded)
  const planTable = useDataTable({
    data: usage.plans,
    columns: planColumns,
    getRowId: (row) => String(row.plan_id),
    withFilteredRowModel: false,
    withFacetedRowModel: false,
  }).table
  const userTable = useDataTable({
    data: usage.users,
    columns: userColumns,
    getRowId: (row) => String(row.user_id),
    manualFiltering: true,
    manualPagination: true,
    manualSorting: true,
    pagination,
    onPaginationChange: setPagination,
    totalCount: usage.total_users,
    enableSorting: false,
    withFilteredRowModel: false,
    withPaginationRowModel: false,
    withSortedRowModel: false,
    withFacetedRowModel: false,
  }).table
  const planTitles = useMemo(
    () => new Map(usage.plans.map((plan) => [plan.plan_id, plan.title])),
    [usage.plans]
  )

  const summaryItems = [
    [t('Subscriptions'), formatNumber(usage.summary.subscription_count)],
    [t('Subscribed users'), formatNumber(usage.summary.user_count)],
    [t('Latest period used'), formatQuotaAmount(usage.summary.amount_used)],
    [t('All-time used'), formatQuotaAmount(usage.summary.total_amount_used)],
    [
      t('Active limited quota total'),
      formatQuotaAmount(usage.summary.limited_amount_total),
    ],
    [
      t('Active limited quota used'),
      formatQuotaAmount(usage.summary.limited_amount_used),
    ],
    [
      t('Active limited quota remaining'),
      formatQuotaAmount(usage.summary.limited_amount_remaining),
    ],
    [
      t('Active unlimited subscriptions'),
      formatNumber(usage.summary.unlimited_subscription_count),
    ],
  ]

  if (query.isError) {
    return <ErrorState onRetry={() => void query.refetch()} />
  }

  return (
    <div className='flex h-full min-h-0 flex-col gap-4'>
      <dl className='grid shrink-0 grid-cols-2 gap-2 md:grid-cols-4 2xl:grid-cols-8'>
        {summaryItems.map(([label, value]) => (
          <div key={label} className='min-w-0 rounded-md border px-3 py-2'>
            <dt className='text-muted-foreground truncate text-xs'>{label}</dt>
            <dd className='mt-1 truncate text-sm font-semibold tabular-nums'>
              {value}
            </dd>
          </div>
        ))}
      </dl>
      <p className='text-muted-foreground -mt-2 text-xs'>
        {t(
          'Historical cycles reset before this feature was enabled are not included.'
        )}
      </p>

      <section className='shrink-0 space-y-2'>
        <h2 className='text-sm font-medium'>{t('Usage by plan')}</h2>
        <DataTableView
          table={planTable}
          isLoading={query.isLoading}
          emptyTitle={t('No subscriptions')}
          tableContainerClassName='overflow-x-auto'
          tableClassName='min-w-[760px]'
        />
      </section>

      <section className='flex min-h-0 flex-1 flex-col gap-2'>
        <h2 className='shrink-0 text-sm font-medium'>{t('Usage by user')}</h2>
        <DataTablePage
          table={userTable}
          columns={userColumns}
          isLoading={query.isLoading}
          isFetching={query.isFetching}
          emptyTitle={t('No matching users')}
          toolbar={
            <div className='flex flex-wrap items-center gap-2'>
              <div className='relative min-w-48 flex-1 sm:max-w-80'>
                <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2' />
                <Input
                  aria-label={t('Search by username or user ID...')}
                  placeholder={t('Search by username or user ID...')}
                  value={search}
                  onChange={(event) => {
                    setSearch(event.target.value)
                    setPagination((current) => ({ ...current, pageIndex: 0 }))
                    setExpandedUsers(new Set())
                  }}
                  className='pl-8'
                />
              </div>
              <Select
                value={planId}
                onValueChange={(value) => {
                  if (value === null) return
                  setPlanId(value)
                  setPagination((current) => ({ ...current, pageIndex: 0 }))
                  setExpandedUsers(new Set())
                }}
              >
                <SelectTrigger
                  aria-label={t('Filter by plan')}
                  className='w-full min-w-40 sm:w-56'
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='all'>{t('All plans')}</SelectItem>
                  {usage.plans.map((plan) => (
                    <SelectItem key={plan.plan_id} value={String(plan.plan_id)}>
                      {plan.title || `#${plan.plan_id}`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          }
          renderRow={(row: Row<SubscriptionUserUsage>, helpers) => {
            const user = row.original
            return (
              <Fragment key={row.id}>
                <DataTableRow
                  row={row}
                  getColumnClassName={helpers.getCellClassName}
                  cellRenderColumns={userColumns}
                />
                {expandedUsers.has(user.user_id) ? (
                  <TableRow key={`expanded-${user.user_id}`}>
                    <TableCell
                      colSpan={row.getVisibleCells().length}
                      className='bg-muted/20 p-3'
                    >
                      <SubscriptionUsageDetails
                        userId={user.user_id}
                        planTitles={planTitles}
                      />
                    </TableCell>
                  </TableRow>
                ) : null}
              </Fragment>
            )
          }}
          hideMobile
          fixedHeight
          paginationInFooter={false}
          compactPagination
          tableClassName='overflow-x-auto'
          skeletonKeyPrefix='subscription-usage-users'
        />
      </section>
    </div>
  )
}
