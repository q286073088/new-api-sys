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
import { RefreshCw } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Area,
  CartesianGrid,
  ComposedChart,
  Line,
  XAxis,
  YAxis,
} from 'recharts'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { ModelSelector } from '@/components/model-group-selector'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
} from '@/components/ui/chart'
import { toIntlLocale } from '@/i18n/languages'
import dayjs from '@/lib/dayjs'
import { formatCompactNumber, formatNumber } from '@/lib/format'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'
import { computeTimeRange } from '@/lib/time'

import { getTokenUsageTrend } from '../../api'
import { aggregateTokenUsage } from '../../lib/token-usage'
import type { DashboardFilters, QuotaDataItem } from '../../types'

interface TokenUsageTrendProps {
  filters: DashboardFilters
  models: QuotaDataItem[]
  userId: number
  isAdmin: boolean
}

export function TokenUsageTrend(props: TokenUsageTrendProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [modelName, setModelName] = useState('')
  const timeRange = useMemo(
    () =>
      computeTimeRange(
        1,
        props.filters.start_timestamp,
        props.filters.end_timestamp
      ),
    [props.filters.start_timestamp, props.filters.end_timestamp]
  )
  const params = {
    ...timeRange,
    model_name: modelName,
    username: props.isAdmin ? props.filters.username : undefined,
  }
  const query = useQuery({
    queryKey: ['token-usage-trend', props.userId, props.isAdmin, params],
    queryFn: async ({ signal }) =>
      requireServerSuccess(await getTokenUsageTrend(params, signal)).data,
    staleTime: 60_000,
    gcTime: 0,
    retry: false,
  })
  const granularity = props.filters.time_granularity ?? 'hour'
  const points = useMemo(
    () => aggregateTokenUsage(query.data ?? [], granularity),
    [query.data, granularity]
  )
  const summary = useMemo(
    () =>
      (query.data ?? []).reduce(
        (acc, point) => ({
          requests: acc.requests + point.requests,
          included: acc.included + point.included_requests,
          read: acc.read + point.cache_read_tokens,
          input: acc.input + point.input_total_tokens,
        }),
        { requests: 0, included: 0, read: 0, input: 0 }
      ),
    [query.data]
  )
  const models = useMemo(
    () =>
      [
        ...new Set(
          props.models
            .map((item) => item.model_name)
            .filter((name): name is string => Boolean(name))
        ),
      ].sort(),
    [props.models]
  )
  const modelOptions = [
    { value: '', label: t('All Models') },
    ...models.map((name) => ({ value: name, label: name })),
  ]
  if (modelName && !models.includes(modelName)) {
    modelOptions.push({ value: modelName, label: modelName })
  }
  const config = {
    input_uncached_tokens: { label: t('Uncached input'), color: '#3b82f6' },
    output_tokens: { label: t('Output'), color: '#10b981' },
    cache_write_tokens: { label: t('Cache write'), color: '#f59e0b' },
    cache_read_tokens: { label: t('Cache read'), color: '#06b6d4' },
    cache_hit_rate: { label: t('Cache hit rate'), color: '#8b5cf6' },
  }
  const percent = (value: number | null) =>
    value == null ? '—' : `${formatNumber(value, locale)}%`

  return (
    <Card>
      <CardHeader className='gap-3'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <CardTitle>{t('Token usage trends')}</CardTitle>
          <div className='flex items-center gap-2'>
            <ModelSelector
              selectedModel={modelName}
              models={modelOptions}
              onModelChange={setModelName}
            />
            <Button
              variant='ghost'
              size='icon'
              aria-label={t('Refresh')}
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              <RefreshCw className='size-4' />
            </Button>
          </div>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Cache hit rate = cache read / (uncached input + cache write + cache read).'
          )}
        </p>
        {!query.isPending && !query.isError && (
          <p className='text-muted-foreground text-xs' role='status'>
            {t(
              'Included {{included}} of {{total}} requests. Missing or estimated cache usage is excluded.',
              {
                included: formatNumber(summary.included, locale),
                total: formatNumber(summary.requests, locale),
              }
            )}
            {' · '}
            {t('Cache hit rate')}:{' '}
            {percent(
              summary.input > 0 ? (summary.read / summary.input) * 100 : null
            )}
          </p>
        )}
      </CardHeader>
      <CardContent>
        {query.isPending && <LoadingState />}
        {query.isError && (
          <ErrorState
            description={getServerErrorMessage(query.error)}
            onRetry={() => void query.refetch()}
          />
        )}
        {!query.isPending && !query.isError && summary.included === 0 && (
          <EmptyState
            description={t(
              'No recorded cache usage in this range. Try another model or time range.'
            )}
          />
        )}
        {!query.isPending && !query.isError && summary.included > 0 && (
          <ChartContainer config={config} className='h-[340px] w-full'>
            <ComposedChart
              accessibilityLayer
              data={points}
              margin={{ top: 10, right: 0, left: 0, bottom: 8 }}
            >
              <CartesianGrid vertical={false} />
              <XAxis
                dataKey='created_at'
                type='number'
                domain={['dataMin', 'dataMax']}
                scale='time'
                tickLine={false}
                axisLine={false}
                minTickGap={32}
                tickFormatter={(value: number) =>
                  dayjs
                    .unix(value)
                    .format(granularity === 'hour' ? 'MM-DD HH:mm' : 'MM-DD')
                }
              />
              <YAxis
                yAxisId='tokens'
                width={62}
                allowDecimals={false}
                tickLine={false}
                axisLine={false}
                tickFormatter={(value: number) =>
                  formatCompactNumber(value, locale)
                }
              />
              <YAxis
                yAxisId='rate'
                orientation='right'
                width={48}
                domain={[0, 100]}
                ticks={[0, 25, 50, 75, 100]}
                tickLine={false}
                axisLine={false}
                tickFormatter={percent}
              />
              <ChartTooltip
                filterNull={false}
                content={
                  <ChartTooltipContent
                    labelFormatter={(_, payload) => {
                      // The shared tooltip resolves its label to a series name
                      // for numeric axes. Read the hovered bucket's timestamp.
                      const timestamp = payload[0]?.payload?.created_at
                      const date =
                        typeof timestamp === 'number'
                          ? dayjs.unix(timestamp)
                          : null
                      return date?.isValid()
                        ? date.format('YYYY-MM-DD HH:mm')
                        : '—'
                    }}
                    formatter={(value, name, item) => (
                      <div className='flex w-full items-center justify-between gap-4'>
                        <span className='flex items-center gap-2'>
                          <span
                            className='size-2 rounded-full'
                            style={{ backgroundColor: item.color }}
                          />
                          {config[name as keyof typeof config]?.label}
                        </span>
                        <span className='font-mono tabular-nums'>
                          {name === 'cache_hit_rate'
                            ? percent(value == null ? null : Number(value))
                            : formatNumber(
                                value == null ? null : Number(value),
                                locale
                              )}
                        </span>
                      </div>
                    )}
                  />
                }
              />
              <ChartLegend
                content={<ChartLegendContent className='flex-wrap' />}
              />
              <Area
                yAxisId='tokens'
                dataKey='cache_read_tokens'
                type='linear'
                stroke='var(--color-cache_read_tokens)'
                fill='var(--color-cache_read_tokens)'
                fillOpacity={0.12}
                strokeWidth={2}
                isAnimationActive={false}
              />
              <Line
                yAxisId='tokens'
                dataKey='input_uncached_tokens'
                type='linear'
                stroke='var(--color-input_uncached_tokens)'
                strokeWidth={2}
                dot={false}
                isAnimationActive={false}
              />
              <Line
                yAxisId='tokens'
                dataKey='output_tokens'
                type='linear'
                stroke='var(--color-output_tokens)'
                strokeWidth={2}
                dot={false}
                isAnimationActive={false}
              />
              <Line
                yAxisId='tokens'
                dataKey='cache_write_tokens'
                type='linear'
                stroke='var(--color-cache_write_tokens)'
                strokeWidth={2}
                dot={false}
                isAnimationActive={false}
              />
              <Line
                yAxisId='rate'
                dataKey='cache_hit_rate'
                type='linear'
                stroke='var(--color-cache_hit_rate)'
                strokeWidth={2}
                strokeDasharray='5 4'
                dot={false}
                isAnimationActive={false}
              />
            </ComposedChart>
          </ChartContainer>
        )}
      </CardContent>
    </Card>
  )
}
