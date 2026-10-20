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
import type { ColumnDef } from '@tanstack/react-table'
import { RotateCw, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePagination,
  DataTableView,
  useDataTable,
} from '@/components/data-table'
import { DatePicker } from '@/components/date-picker'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { MultiSelect } from '@/components/multi-select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency } from '@/lib/currency'
import dayjs from '@/lib/dayjs'
import { formatNumber } from '@/lib/format'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { getApiKeyDailyUsage } from '../api'
import type { ApiKeyDailyUsage } from '../types'
import { ApiKeyUsageChart, type ApiKeyUsageMetric } from './api-key-usage-chart'

const EMPTY_USAGE: ApiKeyDailyUsage[] = []

export function ApiKeyUsageDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('API key daily usage')}
      description={t(
        'Compare daily requests, tokens and quota across your API keys.'
      )}
      contentClassName='sm:max-w-5xl'
    >
      {props.open && <ApiKeyUsageContent />}
    </Dialog>
  )
}

function ApiKeyUsageContent() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const userID = useAuthStore((state) => state.auth.user?.id)
  useSystemConfigStore((state) => state.config.currency)
  const [range, setRange] = useState(() => {
    const today = new Date(Date.now() + 8 * 3600_000).toISOString().slice(0, 10)
    // Calendar controls use browser-local dates; convert the chosen date to
    // Shanghai boundaries only when constructing the API parameters.
    const end = new Date(`${today}T12:00:00`)
    const start = new Date(end)
    start.setDate(start.getDate() - 6)
    return { start: start as Date | undefined, end: end as Date | undefined }
  })
  const [selectedIDs, setSelectedIDs] = useState<string[]>([])
  const [view, setView] = useState('comparison')
  const [metric, setMetric] = useState<ApiKeyUsageMetric>('quota')
  const startDate = range.start ? dayjs(range.start).format('YYYY-MM-DD') : ''
  const endDate = range.end ? dayjs(range.end).format('YYYY-MM-DD') : ''
  const start = Date.parse(`${startDate}T00:00:00+08:00`) / 1000
  const end = Date.parse(`${endDate}T23:59:59+08:00`) / 1000
  const validRange =
    Number.isFinite(start) &&
    Number.isFinite(end) &&
    start > 0 &&
    end >= start &&
    end - start < 31 * 86400
  const validSelection = selectedIDs.length <= 500
  const params = { start_timestamp: start, end_timestamp: end }
  const today = new Date(Date.now() + 8 * 3600_000).toISOString().slice(0, 10)
  const maxDate = new Date(`${today}T23:59:59`)

  // Keep the unfiltered result observed for the selector. It is fetched once
  // per date range, not once per key, and never polls in the background.
  const allUsage = useQuery({
    queryKey: ['api-key-daily-usage', userID, start, end],
    queryFn: async ({ signal }) =>
      requireServerSuccess(await getApiKeyDailyUsage(params, signal)),
    enabled: validRange && selectedIDs.length === 0,
    refetchOnMount: 'always',
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    refetchInterval: false,
    retry: false,
  })
  const filteredUsage = useQuery({
    queryKey: ['api-key-daily-usage', userID, start, end, selectedIDs],
    queryFn: async ({ signal }) =>
      requireServerSuccess(
        await getApiKeyDailyUsage(
          { ...params, token_ids: selectedIDs.join(',') },
          signal
        )
      ),
    enabled: validRange && validSelection && selectedIDs.length > 0,
    refetchOnMount: 'always',
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    refetchInterval: false,
    retry: false,
  })
  const query = selectedIDs.length ? filteredUsage : allUsage
  const rows = query.data?.data ?? EMPTY_USAGE
  const options = useMemo(() => {
    const names = new Map<number, string>()
    for (const row of allUsage.data?.data ?? EMPTY_USAGE) {
      names.set(
        row.token_id,
        row.token_name
          ? `${row.token_name} #${row.token_id}`
          : t('Deleted Key #{{id}}', { id: row.token_id })
      )
    }
    return Array.from(names, ([id, label]) => ({ value: String(id), label }))
  }, [allUsage.data, t])
  const columns = useMemo<ColumnDef<ApiKeyDailyUsage>[]>(
    () => [
      { accessorKey: 'date', header: t('Date'), size: 125 },
      {
        accessorKey: 'token_name',
        header: t('API Key'),
        size: 250,
        cell: ({ row }) => (
          <span className='block max-w-80 break-words whitespace-normal'>
            {row.original.token_name
              ? `${row.original.token_name} #${row.original.token_id}`
              : t('Deleted Key #{{id}}', { id: row.original.token_id })}
          </span>
        ),
      },
      {
        accessorKey: 'count',
        header: t('Requests'),
        cell: ({ row }) => formatNumber(row.original.count, locale),
      },
      {
        accessorKey: 'token_used',
        header: t('Tokens consumed'),
        cell: ({ row }) => formatNumber(row.original.token_used, locale),
      },
      {
        accessorKey: 'quota',
        header: t('Quota consumed'),
        cell: ({ row }) =>
          formatQuotaWithCurrency(row.original.quota, { locale }),
      },
    ],
    [locale, t]
  )
  const { table } = useDataTable({
    data: rows,
    columns,
    enableSorting: false,
    enableRowSelection: false,
    getRowId: (row) => `${row.date}-${row.token_id}`,
    initialPagination: { pageIndex: 0, pageSize: 20 },
  })
  const interval =
    query.data?.update_interval_minutes ??
    allUsage.data?.update_interval_minutes ??
    5
  const collectionEnabled =
    query.data?.collection_enabled ?? allUsage.data?.collection_enabled

  return (
    <div className='min-w-0 space-y-4'>
      <div className='grid min-w-0 gap-3 sm:grid-cols-2'>
        <div className='min-w-0 space-y-2'>
          <Label htmlFor='key-usage-start'>{t('Start Date')}</Label>
          <DatePicker
            id='key-usage-start'
            className='w-full'
            selected={range.start}
            maxDate={maxDate}
            onSelect={(date) => {
              setRange((previous) => ({ ...previous, start: date }))
              setSelectedIDs([])
            }}
          />
        </div>
        <div className='min-w-0 space-y-2'>
          <Label htmlFor='key-usage-end'>{t('End Date')}</Label>
          <DatePicker
            id='key-usage-end'
            className='w-full'
            selected={range.end}
            maxDate={maxDate}
            onSelect={(date) => {
              setRange((previous) => ({ ...previous, end: date }))
              setSelectedIDs([])
            }}
          />
        </div>
      </div>
      <div className='space-y-2'>
        <Label htmlFor='key-usage-keys'>{t('API Keys')}</Label>
        <div className='flex min-w-0 items-start gap-2'>
          <div className='min-w-0 flex-1'>
            <MultiSelect
              id='key-usage-keys'
              aria-label={t('API Keys')}
              options={options}
              selected={selectedIDs}
              onChange={setSelectedIDs}
              placeholder={t('All keys with usage')}
              maxVisibleChips={3}
            />
          </div>
          <Button
            variant='outline'
            className='max-sm:size-8 max-sm:p-0'
            aria-label={t('Clear filters')}
            title={t('Clear filters')}
            disabled={!selectedIDs.length}
            onClick={() => setSelectedIDs([])}
          >
            <X className='sm:hidden' aria-hidden='true' />
            <span className='hidden sm:inline'>{t('Clear filters')}</span>
          </Button>
          <Button
            variant='outline'
            className='max-sm:size-8 max-sm:p-0'
            aria-label={t('Refresh')}
            title={t('Refresh')}
            disabled={!validRange || !validSelection || query.isFetching}
            onClick={() => void query.refetch()}
          >
            <RotateCw aria-hidden='true' />
            <span className='hidden sm:inline'>{t('Refresh')}</span>
          </Button>
        </div>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Daily totals use Asia/Shanghai time. Updates every {{minutes}} minutes and may be delayed.',
          { minutes: interval }
        )}
      </p>
      {collectionEnabled === false && (
        <Alert>
          <AlertDescription>
            {t(
              'Usage collection is paused. Previously collected data is still available.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {!validRange && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Choose a time range of up to 31 days.')}
        </p>
      )}
      {!validSelection && (
        <p role='alert' className='text-destructive text-sm'>
          {t('Select up to 500 valid API keys.')}
        </p>
      )}
      {validRange && validSelection && (
        <Tabs value={view} onValueChange={(value) => setView(String(value))}>
          <div className='flex min-w-0 flex-wrap items-center justify-between gap-3'>
            <TabsList aria-label={t('Usage statistics')}>
              <TabsTrigger value='comparison'>
                {t('Usage comparison')}
              </TabsTrigger>
              <TabsTrigger value='details'>{t('Daily details')}</TabsTrigger>
            </TabsList>
            {view === 'comparison' && (
              <NativeSelect
                aria-label={t('Usage metric')}
                value={metric}
                onChange={(event) =>
                  setMetric(event.target.value as ApiKeyUsageMetric)
                }
              >
                <NativeSelectOption value='quota'>
                  {t('Quota consumed')}
                </NativeSelectOption>
                <NativeSelectOption value='count'>
                  {t('Requests')}
                </NativeSelectOption>
                <NativeSelectOption value='token_used'>
                  {t('Tokens consumed')}
                </NativeSelectOption>
              </NativeSelect>
            )}
          </div>
          {query.isError ? (
            <ErrorState
              title={t('Unable to load API key usage. Please try again.')}
              description={getServerErrorMessage(query.error)}
              onRetry={() => void query.refetch()}
            />
          ) : (
            <>
              <TabsContent value='comparison' className='min-w-0 space-y-2'>
                <p className='text-muted-foreground text-xs'>
                  {t('Totals per key for the selected dates.')}
                </p>
                {query.isLoading && <LoadingState />}
                {!query.isLoading && rows.length === 0 && (
                  <EmptyState
                    title={t('No API key usage in this date range')}
                    className='min-h-40'
                    bordered
                  />
                )}
                {!query.isLoading && rows.length > 0 && (
                  <ApiKeyUsageChart rows={rows} metric={metric} />
                )}
              </TabsContent>
              <TabsContent value='details' className='min-w-0 space-y-3'>
                {!query.isLoading && rows.length === 0 ? (
                  <EmptyState
                    title={t('No API key usage in this date range')}
                    className='min-h-40'
                    bordered
                  />
                ) : (
                  <DataTableView
                    table={table}
                    isLoading={query.isLoading}
                    tableClassName='min-w-[660px]'
                    tableContainerClassName='max-w-full overflow-x-auto'
                    getColumnClassName={(id) =>
                      id === 'count' || id === 'token_used' || id === 'quota'
                        ? 'text-end tabular-nums'
                        : ''
                    }
                  />
                )}
                <DataTablePagination table={table} compact />
              </TabsContent>
            </>
          )}
        </Tabs>
      )}
    </div>
  )
}
