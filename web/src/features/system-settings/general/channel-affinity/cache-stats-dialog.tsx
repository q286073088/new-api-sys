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
import { useEffect, useMemo, useState, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  clearAffinityBinding,
  getAffinityBinding,
  getAffinityUsageCache,
  updateAffinityBinding,
  type AffinityBinding,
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
  } | null
}

export function CacheStatsDialog(props: Props) {
  const { t } = useTranslation()
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const target = props.target
  const [loading, setLoading] = useState(false)
  const [stats, setStats] = useState<Record<string, unknown> | null>(null)
  const [clearDialogOpen, setClearDialogOpen] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [binding, setBinding] = useState<AffinityBinding | null>(null)
  const [bindingLoading, setBindingLoading] = useState(false)
  const [bindingLoadFailed, setBindingLoadFailed] = useState(false)
  const [selectedChannelId, setSelectedChannelId] = useState<string | null>(
    null
  )
  const [updatingBinding, setUpdatingBinding] = useState(false)
  const seqRef = useRef(0)

  const handleClearBinding = async () => {
    const cacheKeyFingerprint = props.target?.cache_key_fp
    if (!cacheKeyFingerprint) return

    setClearing(true)
    try {
      const result = await clearAffinityBinding(cacheKeyFingerprint)
      if (!result.success) {
        handleServerError(result, t('Request failed'))
        return
      }
      toast.success(
        result.data?.deleted
          ? t('Session binding cleared')
          : t('Session binding was already absent')
      )
      setBinding(null)
      setClearDialogOpen(false)
    } catch (error) {
      handleServerError(error, t('Request failed'))
    } finally {
      setClearing(false)
    }
  }

  const handleUpdateBinding = async () => {
    const target = props.target
    const channelId = Number(selectedChannelId)
    if (!target?.cache_key_fp || !binding || !Number.isInteger(channelId)) {
      return
    }

    const requestSequence = seqRef.current
    setUpdatingBinding(true)
    try {
      const result = await updateAffinityBinding({
        cache_key_fp: target.cache_key_fp,
        channel_id: channelId,
        expected_revision: binding.revision,
        model: target.model || '',
        group: target.selected_group || target.using_group,
        request_path: target.request_path,
      })
      if (requestSequence !== seqRef.current) return
      if (!result.success) {
        handleServerError(result, t('Request failed'))
        return
      }
      const nextChannel = binding.channels.find(
        (channel) => channel.id === channelId
      )
      setBinding({
        ...binding,
        channel_id: channelId,
        channel_name: nextChannel?.name || binding.channel_name,
        channel_status: nextChannel?.status || binding.channel_status,
        revision: binding.revision + 1,
        manual: true,
      })
      toast.success(t('Session binding updated'))
    } catch (error) {
      if (requestSequence !== seqRef.current) return
      handleServerError(error, t('Request failed'))
      if (target.cache_key_fp) {
        try {
          const refreshed = await getAffinityBinding({
            cache_key_fp: target.cache_key_fp,
            model: target.model,
            group: target.selected_group || target.using_group,
            request_path: target.request_path,
          })
          if (requestSequence === seqRef.current && refreshed.success) {
            setBinding(refreshed.data || null)
            setSelectedChannelId(
              refreshed.data ? String(refreshed.data.channel_id) : null
            )
          }
        } catch {
          // Keep the current selection visible; the next dialog open will reload it.
        }
      }
    } finally {
      if (requestSequence === seqRef.current) setUpdatingBinding(false)
    }
  }

  const targetRuleName = target?.rule_name
  const targetKeyFingerprint = target?.key_fp
  const targetCacheKeyFingerprint = target?.cache_key_fp
  const targetModel = target?.model
  const targetUsingGroup = target?.using_group
  const targetGroup = target?.selected_group || targetUsingGroup
  const targetRequestPath = target?.request_path
  const targetKeyHint = target?.key_hint

  useEffect(() => {
    let active = true
    seqRef.current++
    if (!props.open || !targetRuleName || !targetKeyFingerprint) {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setStats(null)
      setBinding(null)
      setSelectedChannelId(null)
      setLoading(false)
      setBindingLoading(false)
      setBindingLoadFailed(false)
      return () => {
        active = false
      }
    }

    setLoading(true)
    setBindingLoading(Boolean(isRoot && targetCacheKeyFingerprint))
    setBindingLoadFailed(false)
    setUpdatingBinding(false)
    setStats(null)
    setBinding(null)
    setSelectedChannelId(null)

    const bindingRequest: Promise<{
      success: boolean
      message?: string
      data?: AffinityBinding | null
    }> =
      isRoot && targetCacheKeyFingerprint
        ? getAffinityBinding({
            cache_key_fp: targetCacheKeyFingerprint,
            model: targetModel,
            group: targetGroup,
            request_path: targetRequestPath,
          })
        : Promise.resolve({ success: true, data: undefined })

    void Promise.allSettled([
      getAffinityUsageCache({
        rule_name: targetRuleName,
        using_group: targetUsingGroup || '',
        key_hint: targetKeyHint || '',
        key_fp: targetKeyFingerprint,
      }),
      bindingRequest,
    ])
      .then(([usageSettled, bindingSettled]) => {
        if (!active) return
        if (usageSettled.status === 'fulfilled') {
          const usageResult = usageSettled.value
          if (usageResult.success) {
            setStats((usageResult.data as Record<string, unknown>) || {})
          } else {
            handleServerError(usageResult, t('Request failed'))
          }
        } else {
          handleServerError(usageSettled.reason, t('Request failed'))
        }
        if (bindingSettled.status === 'fulfilled') {
          const bindingResult = bindingSettled.value
          if (bindingResult.success) {
            const nextBinding = bindingResult.data || null
            setBinding(nextBinding)
            setSelectedChannelId(
              nextBinding ? String(nextBinding.channel_id) : null
            )
          } else {
            setBindingLoadFailed(true)
            handleServerError(bindingResult, t('Request failed'))
          }
        } else {
          setBindingLoadFailed(true)
          handleServerError(bindingSettled.reason, t('Request failed'))
        }
      })
      .catch((error) => {
        if (!active) return
        handleServerError(error, t('Request failed'))
      })
      .finally(() => {
        if (!active) return
        setLoading(false)
        setBindingLoading(false)
      })

    return () => {
      active = false
    }
  }, [
    isRoot,
    props.open,
    t,
    targetCacheKeyFingerprint,
    targetGroup,
    targetKeyFingerprint,
    targetUsingGroup,
    targetKeyHint,
    targetModel,
    targetRequestPath,
    targetRuleName,
  ])

  const rows = useMemo(() => {
    if (!stats) return []
    const s = stats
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
  }, [stats, props.target, t])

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
      {loading && (
        <div className='text-muted-foreground py-8 text-center text-sm'>
          {t('Loading...')}
        </div>
      )}
      {!loading && rows.length > 0 && (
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
      {!loading && !(rows.length > 0) && (
        <div className='text-muted-foreground py-8 text-center text-sm'>
          {t('No data available')}
        </div>
      )}
      {isRoot && target?.cache_key_fp && bindingLoading && (
        <div className='text-muted-foreground border-t pt-3 text-sm'>
          {t('Loading...')}
        </div>
      )}
      {isRoot &&
        target?.cache_key_fp &&
        !bindingLoading &&
        bindingLoadFailed && (
          <p className='text-muted-foreground border-t pt-3 text-sm'>
            {t('Request failed')}
          </p>
        )}
      {isRoot &&
        target?.cache_key_fp &&
        !bindingLoading &&
        !bindingLoadFailed &&
        !binding && (
          <p className='text-muted-foreground border-t pt-3 text-sm'>
            {t('No channel is currently bound')}
          </p>
        )}
      {isRoot &&
        target?.cache_key_fp &&
        !bindingLoading &&
        !bindingLoadFailed &&
        binding && (
          <div className='space-y-2 border-t pt-3'>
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
            <div className='text-sm font-medium'>
              {t('Switch bound channel')}
            </div>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
              <Combobox
                options={binding.channels.map((channel) => ({
                  value: String(channel.id),
                  label: channel.name
                    ? `${channel.name} (#${channel.id})`
                    : `#${channel.id}`,
                  disabled: channel.status !== 1,
                }))}
                value={selectedChannelId}
                onValueChange={setSelectedChannelId}
                disabled={updatingBinding}
                className='min-w-0 flex-1'
                placeholder={t('Select channel')}
                aria-label={t('Switch bound channel')}
              />
              <Button
                type='button'
                size='sm'
                onClick={() => void handleUpdateBinding()}
                disabled={
                  updatingBinding ||
                  !selectedChannelId ||
                  Number(selectedChannelId) === binding.channel_id
                }
              >
                {t('Switch channel')}
              </Button>
            </div>
          </div>
        )}
      {isRoot && target?.cache_key_fp && (
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={() => setClearDialogOpen(true)}
        >
          {t('Clear Session Binding')}
        </Button>
      )}
      <ConfirmDialog
        open={clearDialogOpen}
        onOpenChange={setClearDialogOpen}
        title={t('Clear Session Binding')}
        desc={t(
          'Remove the cached channel selection for this session? The next request will select a channel again.'
        )}
        confirmText={t('Clear binding')}
        handleConfirm={handleClearBinding}
        destructive
        isLoading={clearing}
      />
    </Dialog>
  )
}
