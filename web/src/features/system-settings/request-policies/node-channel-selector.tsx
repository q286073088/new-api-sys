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
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { MultiSelect, type Option } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getChannels, searchChannels } from '@/features/channels/api'
import { useDebounce } from '@/hooks/use-debounce'
import { createServerError } from '@/lib/server-error-message'

type Props = {
  selected: number[]
  onChange: (ids: number[]) => void
  disabled: boolean
}
const PAGE_SIZE = 50

export function NodeChannelSelector(props: Props) {
  const { t } = useTranslation()
  const id = useId()
  const [search, setSearch] = useState('')
  const keyword = useDebounce(search, 250)
  const [pagination, setPagination] = useState({ keyword: '', page: 1 })
  const page = pagination.keyword === keyword ? pagination.page : 1
  const [labels, setLabels] = useState<Record<string, string>>({})
  const query = useQuery({
    queryKey: ['channels', 'node-policy-selector', keyword, page],
    queryFn: async () => {
      const params = {
        p: page,
        page_size: PAGE_SIZE,
        id_sort: true,
        tag_mode: false,
      }
      const res = await (keyword
        ? searchChannels({ ...params, keyword })
        : getChannels(params))
      if (!res.success || !Array.isArray(res.data?.items)) {
        throw createServerError(res, t('Failed to load channels'))
      }
      return res.data
    },
  })
  const options = new Map<string, Option>(
    props.selected.map((channelId) => [
      String(channelId),
      {
        value: String(channelId),
        label: labels[String(channelId)] ?? `#${channelId}`,
      },
    ])
  )
  for (const channel of query.data?.items ?? []) {
    options.set(String(channel.id), {
      value: String(channel.id),
      label: `${channel.name} (#${channel.id})`,
    })
  }
  return (
    <div className='space-y-2'>
      <Label htmlFor={`${id}-search`}>
        {t('Search channels by name or ID')}
      </Label>
      <Input
        id={`${id}-search`}
        value={search}
        disabled={props.disabled}
        onChange={(event) => {
          setSearch(event.target.value)
          setPagination({ keyword: '', page: 1 })
        }}
      />
      {query.isPending && <p role='status'>{t('Loading...')}</p>}
      {query.isError && (
        <ErrorState
          title={t('Failed to load channels')}
          onRetry={() => {
            void query.refetch()
          }}
          className='min-h-0 py-3'
        />
      )}
      <Label htmlFor={id}>{t('Excluded channels')}</Label>
      <MultiSelect
        id={id}
        options={[...options.values()]}
        selected={props.selected.map(String)}
        disabled={
          props.disabled ||
          query.isError ||
          query.isPending ||
          search !== keyword
        }
        placeholder={t('Excluded channels')}
        maxVisibleChips={6}
        onChange={(values) => {
          setLabels(
            Object.fromEntries(
              [...options.entries()].map(([value, option]) => [
                value,
                option.label,
              ])
            )
          )
          props.onChange(values.map(Number))
        }}
      />
      <div className='flex flex-wrap items-center gap-2'>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={props.disabled || page <= 1 || query.isFetching}
          onClick={() => setPagination({ keyword, page: page - 1 })}
        >
          {t('Previous page')}
        </Button>
        <span className='text-muted-foreground text-xs'>
          {t('Page {{page}}', { page })}
        </span>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={
            props.disabled ||
            query.isFetching ||
            !query.data ||
            page * PAGE_SIZE >= query.data.total
          }
          onClick={() => setPagination({ keyword, page: page + 1 })}
        >
          {t('Next page')}
        </Button>
      </div>
    </div>
  )
}
