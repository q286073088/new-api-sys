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
import { Activity, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  StaticDataTable,
  useDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { listSystemTasks } from '@/features/system-settings/api'
import type { SystemTask } from '@/features/system-settings/types'
import { toIntlLocale } from '@/i18n/languages'
import {
  formatNumber,
  formatTimestampRelative,
  formatTimestampToDate,
} from '@/lib/format'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import type { ChannelLatencyChannel, ChannelLatencyRunResult } from '../types'

type RunRow = SystemTask<
  Record<string, unknown>,
  Record<string, unknown>,
  ChannelLatencyRunResult
>

const EMPTY_RUNS: RunRow[] = []

type BadgeVariant = 'default' | 'destructive' | 'outline' | 'secondary'

function notificationState(
  t: (key: string) => string,
  status?: string
): { label: string; variant: BadgeVariant } {
  if (status === 'sent') {
    return { label: t('Alert sent'), variant: 'default' }
  }
  if (status === 'failed') {
    return { label: t('Alert failed'), variant: 'destructive' }
  }
  if (status === 'skipped') {
    return { label: t('No robot configured'), variant: 'outline' }
  }
  return { label: t('No alert'), variant: 'outline' }
}

function channelState(
  t: (key: string) => string,
  channel: ChannelLatencyChannel
): { label: string; variant: BadgeVariant } {
  if (channel.alerted) {
    return { label: t('Alerted'), variant: 'destructive' }
  }
  if (channel.cooldown) {
    return { label: t('Cooling down'), variant: 'outline' }
  }
  return { label: t('Normal'), variant: 'secondary' }
}

export function ChannelLatencyPanel() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.language)
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 20 })
  const runsQuery = useQuery({
    queryKey: ['system-info', 'channel-latency-runs', pagination],
    queryFn: async () => {
      const res = await listSystemTasks(pagination.pageSize, {
        scope: 'history',
        type: 'channel_latency_alert',
        offset: pagination.pageIndex * pagination.pageSize,
      })
      if (!res.success || !Array.isArray(res.data)) {
        throw createServerError(
          res,
          t('We could not load channel first-byte checks.')
        )
      }
      return { runs: res.data as RunRow[], total: res.total }
    },
    retry: false,
    refetchInterval: 60 * 1000,
  })

  const runs = runsQuery.data?.runs ?? EMPTY_RUNS
  const { table } = useDataTable({
    data: runs,
    columns: [],
    totalCount: runsQuery.data?.total ?? 0,
    manualPagination: true,
    columnFilters: [],
    pagination,
    onPaginationChange: setPagination,
    columnVisibilityStorageKey: false,
    columnSizingStorageKey: false,
    ensurePageInRange: (pageCount) => {
      if (
        runsQuery.isSuccess &&
        !runsQuery.isFetching &&
        pagination.pageIndex >= Math.max(1, pageCount)
      ) {
        setPagination((previous) => ({
          ...previous,
          pageIndex: Math.max(0, pageCount - 1),
        }))
      }
    },
  })
  const loading = runsQuery.isLoading
  const refreshing = runsQuery.isFetching && !loading

  return (
    <section className='bg-card overflow-hidden rounded-lg border shadow-xs'>
      <div className='flex flex-col gap-3 border-b px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5'>
        <div className='flex min-w-0 items-center gap-2'>
          <span className='bg-muted text-muted-foreground inline-flex size-7 items-center justify-center rounded-md'>
            <Activity className='size-4' aria-hidden='true' />
          </span>
          <div className='min-w-0'>
            <h3 className='text-sm font-semibold'>
              {t('Channel first-byte alerts')}
            </h3>
            <p className='text-muted-foreground mt-0.5 text-xs'>
              {t(
                'Each run inspects at least the last 10 minutes of streamed requests. Only channels with requests are listed.'
              )}
            </p>
          </div>
        </div>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={() => void runsQuery.refetch()}
          disabled={runsQuery.isFetching}
          aria-label={t('Refresh')}
        >
          <RefreshCw
            data-icon='inline-start'
            className={cn('size-3.5', refreshing && 'animate-spin')}
            aria-hidden='true'
          />
          {refreshing ? t('Refreshing...') : t('Refresh')}
        </Button>
      </div>

      <div aria-busy={runsQuery.isFetching}>
        {loading && (
          <div className='space-y-2 p-4 sm:p-5'>
            <Skeleton className='h-16 w-full rounded-md' />
            <Skeleton className='h-16 w-full rounded-md' />
          </div>
        )}
        {!loading && runsQuery.isError && (
          <ErrorState
            className='min-h-[220px]'
            title={t('We could not load channel first-byte checks.')}
            description={
              runsQuery.error instanceof Error
                ? runsQuery.error.message
                : undefined
            }
            onRetry={() => void runsQuery.refetch()}
          />
        )}
        {!loading && !runsQuery.isError && runs.length === 0 && (
          <EmptyState
            className='min-h-[220px]'
            icon={Activity}
            title={t('No first-byte checks yet')}
            description={t(
              'Enable channel first-byte alerts in channel health settings to start recording results.'
            )}
          />
        )}
        {!loading && !runsQuery.isError && runs.length > 0 && (
          <div className='divide-y'>
            {runs.map((run) => {
              const result = run.result
              const channels = result?.channels ?? []
              const notification = notificationState(t, result?.notification)
              return (
                <div key={run.task_id} className='space-y-2 px-4 py-3 sm:px-5'>
                  <div className='flex flex-wrap items-center gap-x-3 gap-y-1 text-xs'>
                    <span className='font-medium'>
                      {formatTimestampToDate(run.updated_at)}
                    </span>
                    <span className='text-muted-foreground'>
                      {formatTimestampRelative(
                        run.updated_at,
                        'seconds',
                        locale
                      )}
                    </span>
                    {result && (
                      <span className='text-muted-foreground'>
                        {t('Window: {{minutes}} min', {
                          minutes: result.window_minutes,
                        })}
                        {' | '}
                        {t('Threshold: {{seconds}}s', {
                          seconds: result.threshold_seconds,
                        })}
                        {' | '}
                        {t('Consecutive: {{count}}', {
                          count: result.consecutive_threshold,
                        })}
                      </span>
                    )}
                    <Badge variant={notification.variant} className='ml-auto'>
                      {notification.label}
                    </Badge>
                  </div>
                  {run.error && (
                    <p className='text-destructive text-xs'>{run.error}</p>
                  )}
                  {result?.notification_error && (
                    <p className='text-destructive text-xs'>
                      {result.notification_error}
                    </p>
                  )}
                  <ChannelRows channels={channels} locale={locale} />
                </div>
              )
            })}
          </div>
        )}
        {!loading && !runsQuery.isError && (
          <div className='border-t px-4 py-3 sm:px-5'>
            <DataTablePagination table={table} compact />
          </div>
        )}
      </div>
    </section>
  )
}

function ChannelRows(props: {
  channels: ChannelLatencyChannel[]
  locale?: string
}) {
  const { t } = useTranslation()
  if (props.channels.length === 0) {
    return (
      <p className='text-muted-foreground text-xs'>
        {t('No streamed requests in the window.')}
      </p>
    )
  }
  const columns: StaticDataTableColumn<ChannelLatencyChannel>[] = [
    {
      id: 'channel',
      header: t('Channel'),
      cell: (channel) => (
        <span className='font-mono text-xs'>
          #{channel.channel_id}
          {channel.channel_name ? ` ${channel.channel_name}` : ''}
        </span>
      ),
    },
    {
      id: 'requests',
      header: t('Requests'),
      cell: (channel) => formatNumber(channel.requests, props.locale),
    },
    {
      id: 'slow',
      header: t('Slow first byte'),
      cell: (channel) => formatNumber(channel.slow, props.locale),
    },
    {
      id: 'consecutive',
      header: t('Consecutive'),
      cell: (channel) => formatNumber(channel.consecutive_slow, props.locale),
    },
    {
      id: 'avg',
      header: t('Avg first byte'),
      cell: (channel) =>
        channel.avg_ttft_ms > 0
          ? `${formatNumber(channel.avg_ttft_ms / 1000, props.locale)}s`
          : '-',
    },
    {
      id: 'state',
      header: t('State'),
      cell: (channel) => {
        const state = channelState(t, channel)
        return <Badge variant={state.variant}>{state.label}</Badge>
      },
    },
  ]
  return (
    <StaticDataTable
      data={props.channels}
      columns={columns}
      getRowKey={(channel) => channel.channel_id}
      tableClassName='min-w-[640px]'
    />
  )
}
