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
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { useMemo } from 'react'

import { useStatus } from '@/hooks/use-status'
import { api, getNotice } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'
import {
  EMPTY_NOTIFICATION_SESSION,
  useNotificationStore,
  type NotificationTab,
} from '@/stores/notification-store'

const ANNOUNCEMENT_CENTER_LIMIT = 10

function hashString(input: string): string {
  let hash = 0
  if (!input) return '0'

  for (let i = 0; i < input.length; i += 1) {
    const chr = input.charCodeAt(i)
    hash = (hash << 5) - hash + chr
    hash |= 0
  }

  return hash.toString(36)
}

/**
 * Generate a unique key for an announcement
 * Prefer backend id, fall back to a content hash so edits register
 */
export function getAnnouncementKey(item: Record<string, unknown>): string {
  if (!item) return ''

  if (item.id !== undefined && item.id !== null) {
    return `id:${item.id}`
  }

  const fingerprint = JSON.stringify({
    publishDate: (item?.publishDate as string) || '',
    content: ((item?.content as string) || '').trim(),
    extra: ((item?.extra as string) || '').trim(),
    type: (item?.type as string) || '',
    title: ((item?.title as string) || '').trim(),
    link: ((item?.link as string) || '').trim(),
  })
  return `hash:${hashString(fingerprint)}`
}

export interface NotificationAnnouncement {
  key: string
  content: string
  extra: string
  title: string
  type: string
  publishDate: string
}

/** Shared data/cache and account-scoped UI state; only the header renders a dialog. */
export function useNotifications() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const account = userId ? String(userId) : 'anonymous'
  const session = useNotificationStore(
    (state) => state.sessions[account] ?? EMPTY_NOTIFICATION_SESSION
  )
  const closedUntilDate = useNotificationStore(
    (state) => state.closedUntilByAccount[account]
  )
  const openCenter = useNotificationStore((state) => state.openCenter)
  const closeCenter = useNotificationStore((state) => state.closeCenter)
  const setActiveTab = useNotificationStore((state) => state.setActiveTab)
  const observeAnnouncements = useNotificationStore(
    (state) => state.observeAnnouncements
  )
  const rememberPresented = useNotificationStore(
    (state) => state.rememberPresented
  )
  const markGuestRead = useNotificationStore((state) => state.markGuestRead)
  const queryClient = useQueryClient()
  const noticeQuery = useQuery({
    queryKey: ['notice'],
    queryFn: async () => requireServerSuccess(await getNotice()),
    staleTime: 1000 * 60 * 5,
  })
  const { status, loading: statusLoading, error: statusError } = useStatus()
  const announcements = useMemo<NotificationAnnouncement[]>(() => {
    if (status?.announcements_enabled === false) return []
    const items = (status?.announcements ?? []) as Record<string, unknown>[]
    const unique = new Map<string, NotificationAnnouncement>()
    for (const item of items) {
      if (typeof item.content !== 'string' || !item.content.trim()) continue
      const key = getAnnouncementKey(item)
      unique.set(key, {
        key,
        content: item.content,
        extra: typeof item.extra === 'string' ? item.extra : '',
        title: typeof item.title === 'string' ? item.title : '',
        type: typeof item.type === 'string' ? item.type : '',
        publishDate:
          typeof item.publishDate === 'string' ? item.publishDate : '',
      })
    }
    return [...unique.values()].sort((a, b) => {
      const aTime = Date.parse(a.publishDate)
      const bTime = Date.parse(b.publishDate)
      const dateOrder =
        (Number.isFinite(bTime) ? bTime : -Infinity) -
        (Number.isFinite(aTime) ? aTime : -Infinity)
      if (dateOrder && !Number.isNaN(dateOrder)) return dateOrder
      const aId = a.key.startsWith('id:') ? Number(a.key.slice(3)) : Number.NaN
      const bId = b.key.startsWith('id:') ? Number(b.key.slice(3)) : Number.NaN
      const idOrder =
        (Number.isFinite(bId) ? bId : -Infinity) -
        (Number.isFinite(aId) ? aId : -Infinity)
      if (idOrder && !Number.isNaN(idOrder)) return idOrder
      // Content keys break equal-date/equal-ID ties independently of input order.
      return a.key < b.key ? -1 : Number(a.key > b.key)
    })
  }, [status?.announcements, status?.announcements_enabled])
  const visibleAnnouncements = announcements.slice(0, ANNOUNCEMENT_CENTER_LIMIT)
  const notice = (noticeQuery.data?.data ?? '').trim()
  const noticeKey = notice
    ? `notice:${getAnnouncementKey({ content: notice })}`
    : ''
  const views = useQuery({
    queryKey: ['announcement-views', userId],
    enabled: Boolean(userId),
    queryFn: async ({ signal }) =>
      requireServerSuccess(
        (
          await api.get<{ success: boolean; data: string[] }>(
            '/api/user/self/announcement-views',
            { signal }
          )
        ).data
      ).data,
    staleTime: 60_000,
    meta: { errorToast: false },
  })
  const readSet = useMemo(
    () => new Set(userId ? (views.data ?? []) : session.guestReadKeys),
    [userId, views.data, session.guestReadKeys]
  )
  const unreadNoticeKeys =
    noticeKey && !readSet.has(noticeKey) ? [noticeKey] : []
  const unreadAnnouncementKeys = visibleAnnouncements
    .filter((item) => !readSet.has(item.key))
    .map((item) => item.key)
  const visibleUnreadAnnouncementKeys = visibleAnnouncements
    .filter((item) => !readSet.has(item.key))
    .map((item) => item.key)
  const markingRead =
    useIsMutating({ mutationKey: ['announcement-views', userId] }) > 0
  const markViewed = useMutation({
    mutationKey: ['announcement-views', userId],
    mutationFn: async (request: {
      userId: number
      keys: string[]
      tab: NotificationTab
    }) => {
      const queryKey = ['announcement-views', request.userId]
      await queryClient.cancelQueries({ queryKey })
      // Match the server's bounded batch size. Successful chunks remain read if
      // a later chunk fails; failed keys are never optimistically acknowledged.
      for (let start = 0; start < request.keys.length; start += 256) {
        if (useAuthStore.getState().auth.user?.id !== request.userId) {
          throw new Error('Account changed')
        }
        const keys = request.keys.slice(start, start + 256)
        requireServerSuccess(
          (await api.post('/api/user/self/announcement-views', { keys })).data
        )
        queryClient.setQueryData<string[]>(queryKey, (previous = []) => [
          ...new Set([...previous, ...keys]),
        ])
      }
    },
    retry: false,
    meta: { errorToast: false },
  })
  const unreadKeys =
    session.activeTab === 'notice'
      ? unreadNoticeKeys
      : visibleUnreadAnnouncementKeys
  const markingCurrentTab =
    markViewed.variables?.userId === userId &&
    markViewed.variables?.tab === session.activeTab
  const markVisibleRead = () => {
    if (!unreadKeys.length) return
    if (!userId) {
      markGuestRead(unreadKeys)
      return
    }
    if (!views.isSuccess || markingRead) return
    markViewed.mutate({ userId, keys: unreadKeys, tab: session.activeTab })
  }

  return {
    account,
    userId,
    notice,
    noticeKey,
    announcements,
    visibleAnnouncements,
    loading: noticeQuery.isLoading || statusLoading,
    contentError: noticeQuery.isError || Boolean(statusError),
    unreadCount: unreadNoticeKeys.length + unreadAnnouncementKeys.length,
    unreadNoticeCount: unreadNoticeKeys.length,
    unreadAnnouncementsCount: unreadAnnouncementKeys.length,
    unreadKeys,
    readSet,
    viewsReady: !userId || views.isSuccess,
    readError: views.isError || (markingCurrentTab && markViewed.isError),
    markingRead,
    popoverOpen: session.open,
    activeTab: session.activeTab,
    selectedKey: session.selectedKey,
    presentedKeys: session.presentedKeys,
    closedUntilDate,
    openPopover: (tab?: NotificationTab, key?: string) =>
      openCenter(account, tab, key),
    closePopover: () => closeCenter(account),
    setPopoverOpen: (open: boolean) => {
      if (open) openCenter(account)
      else closeCenter(account)
    },
    setActiveTab: (tab: NotificationTab) => setActiveTab(account, tab),
    closeToday: () => closeCenter(account, new Date().toDateString()),
    observeAnnouncements: (keys: string[]) =>
      observeAnnouncements(account, keys),
    rememberPresented: (keys: string[]) => rememberPresented(account, keys),
    markVisibleRead,
    retryRead: () => {
      if (views.isError) void views.refetch()
      else markVisibleRead()
    },
    refetchContent: () => {
      void noticeQuery.refetch()
      void queryClient.invalidateQueries({ queryKey: ['status'] })
    },
  }
}

export type Notifications = ReturnType<typeof useNotifications>
