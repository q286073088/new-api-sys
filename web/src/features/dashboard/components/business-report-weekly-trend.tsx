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
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from 'recharts'

import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/components/ui/chart'
import {
  formatReportMoney,
  type WeeklyTrendPoint,
} from '@/features/dashboard/lib/business-report'
import { formatNumber } from '@/lib/format'

type WeeklyMetricKey = Exclude<keyof WeeklyTrendPoint, 'week_start'>

type WeeklyMetric = {
  key: WeeklyMetricKey
  label: string
  format: (value: number) => string
}

type BusinessReportWeeklyTrendProps = {
  points: WeeklyTrendPoint[]
}

/**
 * Weekly trend as small multiples: the metrics have different units and
 * scales, so each gets its own chart instead of sharing one axis.
 */
export function BusinessReportWeeklyTrend(
  props: BusinessReportWeeklyTrendProps
) {
  const { t } = useTranslation()
  const currentWeek = props.points.at(-1)?.week_start
  const metrics: WeeklyMetric[] = [
    {
      key: 'registered_users',
      label: t('Weekly registrations'),
      format: (value) => formatNumber(value),
    },
    {
      key: 'revenue',
      label: t('Weekly paid amount'),
      format: formatReportMoney,
    },
    {
      key: 'orders',
      label: t('Weekly paid orders'),
      format: (value) => formatNumber(value),
    },
    {
      key: 'arppu',
      label: t('Average paid amount per payer'),
      format: formatReportMoney,
    },
  ]

  const weekLabel = (weekStart: unknown) =>
    weekStart === currentWeek
      ? t('Week of {{date}} (in progress)', { date: String(weekStart) })
      : t('Week of {{date}}', { date: String(weekStart) })

  return (
    <Card>
      <CardHeader className='gap-1'>
        <CardTitle>{t('Weekly trend')}</CardTitle>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Last 12 calendar weeks, starting on Monday. The latest week is still in progress.'
          )}
        </p>
      </CardHeader>
      <CardContent className='grid gap-6 md:grid-cols-2'>
        {metrics.map((metric) => (
          <section key={metric.key} aria-label={metric.label}>
            <h3 className='text-muted-foreground mb-2 text-sm'>
              {metric.label}
            </h3>
            <ChartContainer
              config={{
                [metric.key]: { label: metric.label, color: 'var(--chart-1)' },
              }}
              className='h-[180px] w-full'
            >
              <LineChart
                accessibilityLayer
                data={props.points}
                margin={{ top: 8, right: 12, left: 4, bottom: 4 }}
              >
                <CartesianGrid vertical={false} />
                <XAxis
                  dataKey='week_start'
                  tickLine={false}
                  axisLine={false}
                  tickMargin={8}
                  tickFormatter={(value) => String(value).slice(5)}
                />
                <YAxis
                  tickLine={false}
                  axisLine={false}
                  width={56}
                  allowDecimals={false}
                  tickFormatter={(value) => metric.format(Number(value))}
                />
                <ChartTooltip
                  cursor={false}
                  content={
                    <ChartTooltipContent
                      labelFormatter={weekLabel}
                      formatter={(value) => metric.format(Number(value))}
                    />
                  }
                />
                <Line
                  type='monotone'
                  dataKey={metric.key}
                  stroke={`var(--color-${metric.key})`}
                  strokeWidth={2}
                  dot={false}
                />
              </LineChart>
            </ChartContainer>
          </section>
        ))}
      </CardContent>
    </Card>
  )
}
