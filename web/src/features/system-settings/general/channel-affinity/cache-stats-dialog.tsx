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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  clearAffinityBinding,
  getAffinityBinding,
  getAffinityUsageCache,
  updateAffinityBinding,
  type AffinityRequestFilter,
} from './api'

function formatRate(hit: number, total: number): string {
  if (!total || total <= 0) return '-'
  const r = (hit / total) * 100
  if (!Number.isFinite(r)) return '-'
  return `${r.toFixed(2)}%`
}

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  target: {
    rule_name: string
    using_group: string
    key_hint: string
    key_fp: string
    cache_key_fp?: string
    model?: string
    selected_group?: string
    request_path?: string
    request_filters?: AffinityRequestFilter[]
  } | null
}

function AffinityBindingControls(props: {
  target: NonNullable<Props['target']> & { cache_key_fp: string }
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [clearDialogOpen, setClearDialogOpen] = useState(false)
  const [selectedChannelId, setSelectedChannelId] = useState<string | null>(
    null
  )
  const target = props.target
  const requestPath = target.request_path || ''
  const bindingParams = {
    cache_key_fp: target.cache_key_fp,
    model: target.model || '',
    group: target.selected_group || target.using_group,
    request_path: requestPath,
    rule_name: target.rule_name,
    request_filters: target.request_filters,
  }
  const canSwitch = Boolean(
    bindingParams.model &&
    bindingParams.group &&
    bindingParams.rule_name &&
    requestPath &&
    Array.isArray(target.request_filters)
  )
  const bindingKey = ['channel-affinity', 'binding', target.cache_key_fp]
  const bindingQuery = useQuery({
    queryKey: [...bindingKey, bindingParams],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAffinityBinding(bindingParams)
      )
      return result.data || null
    },
    staleTime: 0,
    retry: false,
  })
  const binding = bindingQuery.data
  const clearBinding = useMutation({
    mutationFn: async () => {
      const result = requireServerSuccess(
        await clearAffinityBinding(target.cache_key_fp)
      )
      return result.data
    },
    onSuccess: (data) => {
      setClearDialogOpen(false)
      toast.success(
        data?.deleted
          ? t('Session binding cleared')
          : t('Session binding was already absent')
      )
    },
    onError: (error) => handleServerError(error, t('Request failed')),
    onSettled: () => queryClient.invalidateQueries({ queryKey: bindingKey }),
  })
  const updateBinding = useMutation({
    mutationFn: async (selection: { channelId: number; revision: number }) => {
      if (!canSwitch || !target.request_filters) {
        throw new Error(t('Request failed'))
      }
      const result = requireServerSuccess(
        await updateAffinityBinding({
          ...bindingParams,
          request_filters: target.request_filters,
          channel_id: selection.channelId,
          expected_revision: selection.revision,
        })
      )
      return result.data
    },
    onSuccess: () => {
      setSelectedChannelId(null)
      toast.success(t('Session binding updated'))
    },
    onError: (error) => {
      setSelectedChannelId(null)
      handleServerError(error, t('Request failed'))
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: bindingKey }),
  })
  const busy =
    bindingQuery.isFetching || clearBinding.isPending || updateBinding.isPending
  const selectedChannel = binding?.channels.find(
    (channel) => String(channel.id) === selectedChannelId
  )

  return (
    <div className='space-y-3 border-t pt-3'>
      {bindingQuery.isPending && (
        <LoadingState className='min-h-0 py-4' size='sm' />
      )}
      {bindingQuery.isError && (
        <ErrorState
          title={t('Request failed')}
          onRetry={() => void bindingQuery.refetch()}
          className='min-h-0 py-4'
        />
      )}
      {!bindingQuery.isPending && !bindingQuery.isError && !binding && (
        <EmptyState
          title={t('No channel is currently bound')}
          className='min-h-0 py-4'
        />
      )}
      {binding && (
        <div className='space-y-2'>
          <div className='text-sm'>
            <span className='text-muted-foreground'>
              {t('Bound Channel')}:{' '}
            </span>
            <span className='font-medium'>
              {binding.channel_name
                ? `${binding.channel_name} (#${binding.channel_id})`
                : `#${binding.channel_id}`}
            </span>
          </div>
          {!canSwitch && (
            <p className='text-muted-foreground text-sm'>
              {t('No data available')}
            </p>
          )}
          <div className='text-sm font-medium'>{t('Switch bound channel')}</div>
          <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
            <Combobox
              options={(canSwitch ? binding.channels : []).map((channel) => ({
                value: String(channel.id),
                label: channel.name
                  ? `${channel.name} (#${channel.id})`
                  : `#${channel.id}`,
                disabled: channel.status !== 1,
              }))}
              value={selectedChannelId}
              onValueChange={setSelectedChannelId}
              disabled={busy || !canSwitch || bindingQuery.isError}
              className='min-w-0 flex-1'
              placeholder={t('Select channel')}
              aria-label={t('Switch bound channel')}
            />
            <Button
              type='button'
              size='sm'
              onClick={() => {
                if (
                  !binding ||
                  !selectedChannel ||
                  selectedChannel.status !== 1 ||
                  !canSwitch
                ) {
                  return
                }
                updateBinding.mutate({
                  channelId: selectedChannel.id,
                  revision: binding.revision,
                })
              }}
              disabled={
                busy ||
                !canSwitch ||
                bindingQuery.isError ||
                !selectedChannel ||
                selectedChannel.status !== 1 ||
                selectedChannel.id === binding.channel_id
              }
            >
              {t('Switch channel')}
            </Button>
          </div>
        </div>
      )}
      <Button
        type='button'
        variant='outline'
        size='sm'
        onClick={() => setClearDialogOpen(true)}
        disabled={busy}
      >
        {t('Clear Session Binding')}
      </Button>
      <ConfirmDialog
        open={clearDialogOpen}
        onOpenChange={setClearDialogOpen}
        title={t('Clear Session Binding')}
        desc={t(
          'Remove the cached channel selection for this session? The next request will select a channel again.'
        )}
        confirmText={t('Clear binding')}
        handleConfirm={() => clearBinding.mutate()}
        destructive
        isLoading={clearBinding.isPending}
      />
    </div>
  )
}

export function CacheStatsDialog(props: Props) {
  const { t } = useTranslation()
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const target = props.target
  const usageParams = {
    rule_name: target?.rule_name || '',
    using_group: target?.using_group || '',
    key_hint: target?.key_hint || '',
    key_fp: target?.key_fp || '',
  }
  const statsQuery = useQuery({
    queryKey: ['channel-affinity', 'usage', usageParams],
    queryFn: async () => {
      const result = requireServerSuccess(
        await getAffinityUsageCache(usageParams)
      )
      return (result.data || {}) as Record<string, unknown>
    },
    enabled: props.open && Boolean(target?.rule_name && target?.key_fp),
  })

  const rows = useMemo(() => {
    if (!statsQuery.data) return []
    const s = statsQuery.data
    const data: { key: string; value: string | number }[] = []
    const hit = Number(s.hit || 0)
    const total = Number(s.total || 0)

    if (s.rule_name || props.target?.rule_name) {
      data.push({
        key: t('Rule'),
        value: (s.rule_name || props.target?.rule_name || '') as string,
      })
    }
    if (s.using_group || props.target?.using_group) {
      data.push({
        key: t('Group'),
        value: (s.using_group || props.target?.using_group || '') as string,
      })
    }
    if (props.target?.key_hint) {
      data.push({ key: t('Key Summary'), value: props.target.key_hint })
    }
    if (s.key_fp || props.target?.key_fp) {
      data.push({
        key: t('Key Fingerprint'),
        value: (s.key_fp || props.target?.key_fp || '') as string,
      })
    }
    if (Number(s.window_seconds || 0) > 0) {
      data.push({ key: t('TTL (seconds)'), value: s.window_seconds as number })
    }
    if (total > 0) {
      data.push({
        key: t('Hit Rate'),
        value: `${hit}/${total} (${formatRate(hit, total)})`,
      })
    }
    if (Number(s.last_seen_at || 0) > 0) {
      data.push({
        key: t('Last Seen'),
        value: formatTimestampToDate(s.last_seen_at as number | undefined),
      })
    }

    const promptTokens = Number(s.prompt_tokens || 0)
    const cachedTokens = Number(s.cached_tokens || 0)
    const completionTokens = Number(s.completion_tokens || 0)
    const totalTokens = Number(s.total_tokens || 0)

    if (promptTokens > 0) {
      data.push({ key: 'Prompt tokens', value: promptTokens })
    }
    if (cachedTokens > 0) {
      data.push({ key: 'Cached tokens', value: cachedTokens })
    }
    if (completionTokens > 0) {
      data.push({ key: 'Completion tokens', value: completionTokens })
    }
    if (totalTokens > 0) data.push({ key: 'Total tokens', value: totalTokens })

    return data
  }, [statsQuery.data, props.target, t])

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Channel Affinity: Upstream Cache Hit')}
      contentClassName='sm:max-w-lg'
      contentHeight='auto'
      bodyClassName='space-y-4'
    >
      <p className='text-muted-foreground text-xs'>
        {t(
          'Hit criteria: If cached tokens exist in usage, it counts as a hit.'
        )}
      </p>
      {statsQuery.isFetching && (
        <LoadingState className='min-h-0 py-8' size='sm' />
      )}
      {statsQuery.isError && (
        <ErrorState title={t('Request failed')} className='min-h-0 py-4' />
      )}
      {!statsQuery.isFetching && !statsQuery.isError && rows.length > 0 && (
        <div className='space-y-2'>
          {rows.map((row) => (
            <div
              key={row.key}
              className='flex justify-between gap-4 border-b pb-1 text-sm'
            >
              <span className='text-muted-foreground'>{row.key}</span>
              <span className='text-right font-medium break-all'>
                {row.value}
              </span>
            </div>
          ))}
        </div>
      )}
      {!statsQuery.isFetching && !statsQuery.isError && rows.length === 0 && (
        <EmptyState title={t('No data available')} className='min-h-0 py-8' />
      )}
      {props.open && isRoot && target?.cache_key_fp && (
        <AffinityBindingControls
          key={JSON.stringify(target)}
          target={{ ...target, cache_key_fp: target.cache_key_fp }}
        />
      )}
    </Dialog>
  )
}
