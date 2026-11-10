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
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { listSystemTasks } from '@/features/system-settings/api'
import type { SystemTask } from '@/features/system-settings/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatLocalCurrencyAmount } from '@/lib/currency'
import {
  formatNumber,
  formatTimestampRelative,
  formatTimestampToDate,
} from '@/lib/format'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { CHANNEL_ALERT_SPEND_USER_DISPLAY_LIMIT } from '../constants'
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

function channelAlertReasonText(
  t: (key: string) => string,
  reason: string
): string {
  switch (reason) {
    case 'channel_names_unavailable':
      return t('Channel names could not be loaded.')
    case 'channel_error_samples_incomplete':
      return t(
        'Channel error samples are incomplete; automatic disabling was skipped.'
      )
    case 'user_spend_query_failed':
      return t('The user spend query failed.')
    case 'task_lease_unavailable':
      return t(
        'The monitor task could not verify its lease; automatic disabling was skipped.'
      )
    case 'task_cancelled':
      return t('The monitor task was cancelled before automatic disabling.')
    case 'notification_config_unavailable':
      return t('Notification settings could not be loaded.')
    case 'monitor_error':
      return t(
        'Monitor state could not be read; automatic disabling was skipped.'
      )
    case 'auto_disable_not_enabled':
      return t('Global auto-disable or channel AutoBan is off.')
    case 'mixed_keys':
      return t(
        'Errors involved multiple keys; automatic disabling was skipped.'
      )
    case 'missing_key':
      return t(
        'The affected key could not be identified; automatic disabling was skipped.'
      )
    case 'unreliable_or_changed':
      return t(
        'Error samples were incomplete or channel settings changed; automatic disabling was skipped.'
      )
    case 'channel_lookup_failed':
      return t(
        'Channel status could not be loaded; automatic disabling was skipped.'
      )
    case 'channel_state_changed':
      return t('Channel status or settings changed before automatic disabling.')
    case 'disable_failed':
      return t('The channel status update failed.')
    default:
      return reason
  }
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
          t('We could not load channel alert checks.')
        )
      }
      return { runs: res.data as RunRow[], total: res.total }
    },
    retry: false,
    refetchInterval: 10 * 60 * 1000,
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
              {t('Channel alert monitoring')}
            </h3>
            <p className='text-muted-foreground mt-0.5 text-xs'>
              {t(
                'Runs every 10 minutes on the master node. Only channels with requests are checked; monitoring anomalies only alert and never disable channels.'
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
            title={t('We could not load channel alert checks.')}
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
            title={t('No channel alert checks yet')}
            description={t(
              'Enable any channel alert in channel health settings to start recording results.'
            )}
          />
        )}
        {!loading && !runsQuery.isError && runs.length > 0 && (
          <div className='divide-y'>
            {runs.map((run) => {
              const result = run.result
              const channels = result?.channels ?? []
              const errorChannels = result?.error_channels ?? []
              const disabledChannels = result?.auto_disabled_channels ?? []
              const spendUsers = result?.high_spend_users ?? []
              const monitorWarnings = [
                ...new Set(
                  result?.monitor_warning
                    ?.split(';')
                    .map((warning) => warning.trim())
                    .filter(Boolean) ?? []
                ),
              ]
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
                  {monitorWarnings.length > 0 && (
                    <MonitorWarnings warnings={monitorWarnings} />
                  )}
                  {result?.truncated && (
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'One or more result lists are capped at {{limit}} entries; totals include omitted results.',
                        { limit: result.result_limit ?? 100 }
                      )}
                    </p>
                  )}
                  <ChannelRows
                    channels={channels}
                    totalCount={result?.total_channels ?? channels.length}
                    locale={locale}
                  />
                  <AlertRows
                    errorChannels={errorChannels}
                    totalErrorChannels={
                      result?.total_error_channels ?? errorChannels.length
                    }
                    disabledChannels={disabledChannels}
                    totalDisableResults={
                      result?.total_disable_results ?? disabledChannels.length
                    }
                    spendUsers={spendUsers}
                    totalHighSpendUsers={
                      result?.total_high_spend_users ?? spendUsers.length
                    }
                    locale={locale}
                  />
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

function MonitorWarnings(props: { warnings: string[] }) {
  const { t } = useTranslation()
  return (
    <Alert variant='destructive'>
      <AlertDescription className='space-y-1'>
        <p className='font-medium'>{t('Monitoring warnings')}</p>
        <ul className='list-disc space-y-1 pl-5'>
          {props.warnings.map((warning) => (
            <li key={warning}>{channelAlertReasonText(t, warning)}</li>
          ))}
        </ul>
        <p>
          {t(
            'Monitoring issues only raise alerts; automatic channel disabling is skipped.'
          )}
        </p>
      </AlertDescription>
    </Alert>
  )
}

function AlertRows(props: {
  errorChannels: NonNullable<ChannelLatencyRunResult['error_channels']>
  totalErrorChannels: number
  disabledChannels: NonNullable<
    ChannelLatencyRunResult['auto_disabled_channels']
  >
  totalDisableResults: number
  spendUsers: NonNullable<ChannelLatencyRunResult['high_spend_users']>
  totalHighSpendUsers: number
  locale?: string
}) {
  const { t } = useTranslation()
  if (
    props.errorChannels.length === 0 &&
    props.disabledChannels.length === 0 &&
    props.spendUsers.length === 0
  ) {
    return null
  }

  return (
    <div className='space-y-2 text-xs'>
      {props.errorChannels.length > 0 && (
        <div>
          <p className='font-medium'>
            {t('Consecutive channel errors: {{shown}} of {{total}}', {
              shown: formatNumber(props.errorChannels.length, props.locale),
              total: formatNumber(props.totalErrorChannels, props.locale),
            })}
          </p>
          <ul className='text-muted-foreground mt-1 space-y-1'>
            {props.errorChannels.map((channel) => (
              <li key={channel.channel_id}>
                #{channel.channel_id}{' '}
                {channel.channel_name || t('Deleted channel')}
                {' · '}
                {t('{{count}} consecutive errors', {
                  count: formatNumber(channel.consecutive, props.locale),
                })}
                {' · '}
                {channel.threshold_reached
                  ? t('Disable threshold reached ({{count}})', {
                      count: channel.threshold,
                    })
                  : t('Disable threshold: {{count}}', {
                      count: channel.threshold,
                    })}
              </li>
            ))}
          </ul>
        </div>
      )}
      {props.disabledChannels.length > 0 && (
        <div>
          <p className='font-medium'>
            {t('Automatic disable results: {{shown}} of {{total}}', {
              shown: formatNumber(props.disabledChannels.length, props.locale),
              total: formatNumber(props.totalDisableResults, props.locale),
            })}
          </p>
          <ul className='text-muted-foreground mt-1 space-y-1'>
            {props.disabledChannels.map((channel) => {
              let status = t('Disable not attempted')
              if (channel.succeeded) {
                status = t('Disabled successfully')
              } else if (channel.attempted) {
                status = t('Could not disable channel')
              }
              return (
                <li key={channel.channel_id}>
                  #{channel.channel_id}{' '}
                  {channel.channel_name || t('Deleted channel')}
                  {' · '}
                  {status}
                  {channel.reason && (
                    <span>
                      {' · '}
                      {channelAlertReasonText(t, channel.reason)}
                    </span>
                  )}
                </li>
              )
            })}
          </ul>
        </div>
      )}
      {props.spendUsers.length > 0 && (
        <div>
          <p className='font-medium'>
            {t('Top {{shown}} of {{total}} high-spend users', {
              shown: formatNumber(
                Math.min(
                  props.spendUsers.length,
                  CHANNEL_ALERT_SPEND_USER_DISPLAY_LIMIT
                ),
                props.locale
              ),
              total: formatNumber(props.totalHighSpendUsers, props.locale),
            })}
          </p>
          <ul className='text-muted-foreground mt-1 space-y-1'>
            {props.spendUsers
              .slice(0, CHANNEL_ALERT_SPEND_USER_DISPLAY_LIMIT)
              .map((user) => (
                <li key={user.user_id}>
                  {user.username || t('User #{{id}}', { id: user.user_id })}
                  {' · '}
                  <SpendAmount
                    value={user.amount}
                    currency={user.currency}
                    symbol={user.currency_symbol}
                    locale={props.locale}
                  />
                  {' / '}
                  <SpendAmount
                    value={user.threshold}
                    currency={user.currency}
                    symbol={user.currency_symbol}
                    locale={props.locale}
                  />
                </li>
              ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function SpendAmount(props: {
  value: string
  currency: string
  symbol: string
  locale?: string
}) {
  const { t } = useTranslation()
  if (props.currency === 'TOKENS') {
    // Quota is an integer string and can exceed Number.MAX_SAFE_INTEGER.
    const amount = /^-?\d+$/.test(props.value)
      ? new Intl.NumberFormat(props.locale).format(BigInt(props.value))
      : '-'
    return (
      <>
        {amount} {t('Internal quota units')}
      </>
    )
  }
  const fractionDigits = Math.min(props.value.split('.')[1]?.length ?? 0, 20)
  // These are historical display amounts, not USD values to convert again.
  const amount = formatLocalCurrencyAmount(Number(props.value), {
    locale: props.locale,
    showSymbol: false,
    abbreviate: false,
    digitsLarge: fractionDigits,
    digitsSmall: fractionDigits,
  })
  return (
    <>
      {props.symbol}
      {amount}
    </>
  )
}

function ChannelRows(props: {
  channels: ChannelLatencyChannel[]
  totalCount: number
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
    <div className='space-y-1'>
      <p className='text-xs font-medium'>
        {t('First-byte results: {{shown}} of {{total}}', {
          shown: formatNumber(props.channels.length, props.locale),
          total: formatNumber(props.totalCount, props.locale),
        })}
      </p>
      <StaticDataTable
        data={props.channels}
        columns={columns}
        getRowKey={(channel) => channel.channel_id}
        tableClassName='min-w-[640px]'
      />
    </div>
  )
}
