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
import type { ColumnDef } from '@tanstack/react-table'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Bar, BarChart, CartesianGrid, LabelList, XAxis, YAxis } from 'recharts'

import { DataTablePagination, useDataTable } from '@/components/data-table'
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/components/ui/chart'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatNumber } from '@/lib/format'

import type { ApiKeyDailyUsage } from '../types'

export type ApiKeyUsageMetric = 'quota' | 'count' | 'token_used'

const CHART_COLUMNS: ColumnDef<ApiKeyDailyUsage>[] = []

export function ApiKeyUsageChart(props: {
  rows: ApiKeyDailyUsage[]
  metric: ApiKeyUsageMetric
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const totals = useMemo(() => {
    const byKey = new Map<number, ApiKeyDailyUsage>()
    for (const row of props.rows) {
      const total = byKey.get(row.token_id)
      if (total) {
        total.count += row.count
        total.token_used += row.token_used
        total.quota += row.quota
      } else {
        byKey.set(row.token_id, { ...row })
      }
    }
    return [...byKey.values()].sort(
      (a, b) => b[props.metric] - a[props.metric] || a.token_id - b.token_id
    )
  }, [props.rows, props.metric])
  const { table } = useDataTable({
    data: totals,
    columns: CHART_COLUMNS,
    enableSorting: false,
    enableRowSelection: false,
    getRowId: (row) => String(row.token_id),
    initialPagination: { pageIndex: 0, pageSize: 8 },
  })
  const data = table.getRowModel().rows.map(({ original: row }) => ({
    id: row.token_id,
    label: row.token_name
      ? `${row.token_name} #${row.token_id}`
      : t('Deleted Key #{{id}}', { id: row.token_id }),
    value: row[props.metric],
  }))
  const metricLabels = {
    quota: t('Quota consumed'),
    count: t('Requests'),
    token_used: t('Tokens consumed'),
  }
  const metricLabel = metricLabels[props.metric]
  const formatValue = (value: number) =>
    props.metric === 'quota'
      ? formatQuotaWithCurrency(value, { locale })
      : formatNumber(value, locale)

  return (
    <div className='min-w-0 space-y-3'>
      <figure aria-label={t('Usage comparison')} className='min-w-0'>
        <ChartContainer
          config={{ value: { label: metricLabel, color: 'var(--chart-1)' } }}
          className='aspect-auto w-full'
          style={{ height: Math.max(180, data.length * 36 + 24) }}
        >
          <BarChart
            accessibilityLayer
            data={data}
            layout='vertical'
            margin={{ top: 8, right: 88, bottom: 8, left: 0 }}
          >
            <CartesianGrid horizontal={false} />
            <XAxis
              type='number'
              hide
              domain={[0, Math.max(1, totals[0]?.[props.metric] ?? 0)]}
            />
            <YAxis
              dataKey='label'
              type='category'
              width={125}
              tickLine={false}
              axisLine={false}
              interval={0}
              tickFormatter={(value) => {
                const label = String(value)
                return label.length > 20 ? `${label.slice(0, 17)}…` : label
              }}
            />
            <ChartTooltip
              cursor={false}
              content={
                <ChartTooltipContent
                  labelFormatter={(_label, payload) =>
                    String(payload[0]?.payload.label ?? '')
                  }
                  formatter={(value) => formatValue(Number(value))}
                />
              }
            />
            <Bar
              dataKey='value'
              fill='var(--color-value)'
              radius={[0, 4, 4, 0]}
              maxBarSize={20}
              isAnimationActive={false}
            >
              <LabelList
                dataKey='value'
                position='right'
                className='fill-foreground text-xs'
                formatter={(value) => formatValue(Number(value))}
              />
            </Bar>
          </BarChart>
        </ChartContainer>
        <figcaption className='sr-only'>
          <ul>
            {data.map((row) => (
              <li key={row.id}>
                {row.label}: {formatValue(row.value)}
              </li>
            ))}
          </ul>
        </figcaption>
      </figure>
      <DataTablePagination table={table} compact />
    </div>
  )
}
