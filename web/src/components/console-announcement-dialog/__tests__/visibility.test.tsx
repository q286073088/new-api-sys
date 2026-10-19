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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { ConsoleAnnouncementDialog } from '@/components/console-announcement-dialog'
import { NotificationPopover } from '@/components/notification-popover'
import { AnnouncementsPanel } from '@/features/dashboard/components/overview/announcements-panel'
import { getAnnouncementKey, useNotifications } from '@/hooks/use-notifications'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import { useNotificationStore } from '@/stores/notification-store'

let client: QueryClient
let viewed: Map<number, Set<string>>
const originalGetAnimations = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'getAnimations'
)
const announcements = [
  {
    id: 11,
    content: 'First announcement',
    publishDate: '2026-09-12T08:00:00Z',
  },
  {
    id: 12,
    content: 'Second announcement',
    publishDate: '2026-09-14T08:00:00Z',
    extra: '[Release notes](https://example.com/release-notes.pdf)',
  },
  {
    id: 13,
    content: 'Third announcement',
    publishDate: '2026-09-13T08:00:00Z',
  },
]

beforeEach(() => {
  Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  viewed = new Map()
  useNotificationStore.setState({ sessions: {}, closedUntilByAccount: {} })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'first', role: 1 })
  client.setQueryData(['notice'], { success: true, data: '' })
  client.setQueryData(['status'], {
    announcements_enabled: true,
    announcements,
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    expect(url).toBe('/api/user/self/announcement-views')
    return {
      data: {
        success: true,
        data: [
          ...(viewed.get(useAuthStore.getState().auth.user?.id ?? 0) ?? []),
        ],
      },
    }
  })
  vi.spyOn(api, 'post').mockImplementation(async (_, data) => {
    const body = data as { keys: string[] }
    const userId = useAuthStore.getState().auth.user?.id ?? 0
    const keys = viewed.get(userId) ?? new Set<string>()
    for (const key of body.keys) keys.add(key)
    viewed.set(userId, keys)
    return { data: { success: true } }
  })
})

afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
  useNotificationStore.setState({ sessions: {}, closedUntilByAccount: {} })
  localStorage.clear()
  vi.useRealTimers()
  if (originalGetAnimations) {
    Object.defineProperty(
      HTMLElement.prototype,
      'getAnimations',
      originalGetAnimations
    )
  } else Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
})

function NotificationHeader() {
  const notifications = useNotifications()
  return (
    <>
      <NotificationPopover
        open={notifications.popoverOpen}
        onOpenChange={notifications.setPopoverOpen}
        unreadCount={notifications.unreadCount}
      />
      <ConsoleAnnouncementDialog notifications={notifications} />
    </>
  )
}

function showCenter(dashboard = false) {
  return render(
    <QueryClientProvider client={client}>
      <NotificationHeader />
      {dashboard && <AnnouncementsPanel />}
    </QueryClientProvider>
  )
}

function updateContent(items: Record<string, unknown>[], notice = '') {
  act(() => {
    client.setQueryData(['status'], {
      announcements_enabled: true,
      announcements: items,
    })
    client.setQueryData(['notice'], { success: true, data: notice })
  })
}

it('shows all content in stable date order, rich attachments and fixed footer; marks only the opened tab', async () => {
  const user = userEvent.setup()
  client.setQueryData(['notice'], { success: true, data: 'Independent notice' })
  showCenter()
  const dialog = await screen.findByRole('dialog', {
    name: 'System Announcements',
  })
  expect(dialog).toHaveClass('rounded-xl', 'overflow-hidden', 'sm:max-w-4xl')
  expect(
    within(dialog).getByText('Latest platform updates and notices')
  ).toBeVisible()
  expect(
    within(dialog).getByRole('tab', { name: 'System Announcements' })
  ).toHaveAttribute('aria-selected', 'true')
  expect(
    [...dialog.querySelectorAll('article')].map((item) => item.textContent)
  ).toEqual([
    expect.stringContaining('Second announcement'),
    expect.stringContaining('Third announcement'),
    expect.stringContaining('First announcement'),
  ])
  expect(
    within(dialog).getByRole('link', { name: 'Release notes' })
  ).toHaveAttribute('href', 'https://example.com/release-notes.pdf')
  expect(dialog.querySelector('time')).toHaveAttribute(
    'datetime',
    '2026-09-14T08:00:00Z'
  )
  expect(
    within(dialog)
      .getByRole('button', { name: 'Close Today' })
      .closest('[data-slot=dialog-footer]')
  ).toHaveClass('flex-shrink-0')
  expect(
    dialog.querySelector('[data-slot=scroll-area-viewport]')
  ).toBeInTheDocument()
  await waitFor(() =>
    expect(viewed.get(1)).toEqual(new Set(['id:11', 'id:12', 'id:13']))
  )
  expect(
    client.getQueryData<string[]>(['announcement-views', 1])
  ).not.toContain(
    `notice:${getAnnouncementKey({ content: 'Independent notice' })}`
  )
  await user.click(within(dialog).getByRole('tab', { name: 'Notice' }))
  expect(within(dialog).getByText('Independent notice')).toBeVisible()
  await waitFor(() => expect(viewed.get(1)?.size).toBe(4))
})

it('shows and marks only the newest ten deduplicated announcements as read', async () => {
  const items = Array.from({ length: 12 }, (_, index) => ({
    id: index + 20,
    content: `Announcement ${index + 20}`,
    publishDate: `2026-10-${String(index + 1).padStart(2, '0')}T08:00:00Z`,
  }))
  items.push({
    ...items[11],
    content: 'Updated newest announcement',
  })
  updateContent(items)
  showCenter()

  const dialog = await screen.findByRole('dialog', {
    name: 'System Announcements',
  })
  await waitFor(() => expect(viewed.get(1)?.size).toBe(10))

  const articles = [...dialog.querySelectorAll('article')]
  expect(articles).toHaveLength(10)
  expect(articles[0]).toHaveTextContent('Updated newest announcement')
  expect(articles[0]).not.toHaveTextContent('Announcement 31')
  expect(articles.at(-1)).toHaveTextContent('Announcement 22')
  expect(dialog).not.toHaveTextContent('Announcement 20')
  expect(dialog).not.toHaveTextContent('Announcement 21')
  expect(viewed.get(1)).toEqual(
    new Set(Array.from({ length: 10 }, (_, index) => `id:${index + 22}`))
  )
  expect(
    screen.getByLabelText('Notifications', { selector: 'button' })
  ).not.toHaveTextContent('2')
})

it.each(['close', 'escape', 'today'])(
  'does not queue old content after %s or a remount',
  async (action) => {
    const user = userEvent.setup()
    const view = showCenter()
    const dialog = await screen.findByRole('dialog')
    await waitFor(() => expect(viewed.get(1)?.has('id:12')).toBe(true))
    if (action === 'escape') await user.keyboard('{Escape}')
    else if (action === 'today') {
      await user.click(
        within(dialog).getByRole('button', { name: 'Close Today' })
      )
    } else {
      await user.click(
        within(dialog).getByText('Close', { selector: 'button' })
      )
    }
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    view.unmount()
    client.removeQueries({ queryKey: ['announcement-views'] })
    showCenter()
    await waitFor(() => expect(client.isFetching()).toBe(0))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(api.post).toHaveBeenCalledOnce()
  }
)

it.each(['2026-09-15', '2026-09-01', ''])(
  'does not replay historical announcements but reminds about a new publication dated %s',
  async (publishDate) => {
    viewed.set(1, new Set(['id:12']))
    showCenter()
    await waitFor(() => expect(client.isFetching()).toBe(0))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.getByLabelText('Notifications', { selector: 'button' })
    ).toHaveTextContent('2')
    updateContent([
      { id: 14, content: 'New publication', publishDate },
      ...announcements,
    ])
    await waitFor(() =>
      expect(screen.getByText('New publication')).toBeVisible()
    )
  }
)

it('recognizes notice updates independently and never auto-queues the old other tab on close', async () => {
  client.setQueryData(['notice'], { success: true, data: 'Old console notice' })
  showCenter()
  await screen.findByText('Second announcement')
  await waitFor(() => expect(viewed.get(1)?.size).toBe(3))
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  updateContent(announcements, 'Changed console notice')
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByRole('tab', { name: 'Notice' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  expect(within(dialog).getByText('Changed console notice')).toBeVisible()
  await waitFor(() =>
    expect(viewed.get(1)).toContain(
      `notice:${getAnnouncementKey({ content: 'Changed console notice' })}`
    )
  )
})

it.each(['server rejection', 'network failure'])(
  'retains unread badges on %s and lets Retry acknowledge only the visible tab',
  async (failure) => {
    client.setQueryData(['notice'], { success: true, data: 'Unopened notice' })
    if (failure === 'server rejection') {
      vi.mocked(api.post).mockResolvedValueOnce({
        data: { success: false, message: 'Unavailable' },
      })
    } else vi.mocked(api.post).mockRejectedValueOnce(new Error('Offline'))
    showCenter()
    const dialog = await screen.findByRole('dialog')
    await screen.findByRole('alert')
    expect(client.getQueryData(['announcement-views', 1])).toEqual([])
    expect(
      screen.getByLabelText('Notifications', { selector: 'button' })
    ).toHaveTextContent('4')
    expect(api.post).toHaveBeenCalledOnce()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(viewed.get(1)?.size).toBe(3))
    expect(
      screen.getByLabelText('Notifications', { selector: 'button' })
    ).toHaveTextContent('1')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  }
)

it('keeps a failed read fetch retryable on manual open without prematurely posting receipts', async () => {
  vi.mocked(api.get).mockRejectedValueOnce(new Error('Offline'))
  showCenter()
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await userEvent.click(
    screen.getByLabelText('Notifications', { selector: 'button' })
  )
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByRole('alert')).toBeVisible()
  expect(api.post).not.toHaveBeenCalled()
  await userEvent.click(
    within(dialog).getByRole('tab', { name: 'System Announcements' })
  )
  await userEvent.click(within(dialog).getByRole('button', { name: 'Retry' }))
  await waitFor(() => expect(viewed.get(1)?.size).toBe(3))
})

it('shares one dialog and tab state between bell and dashboard, including unread-only tab acknowledgement', async () => {
  viewed.set(1, new Set(['id:12']))
  client.setQueryData(['notice'], { success: true, data: 'Manual notice' })
  useNotificationStore.setState({
    closedUntilByAccount: { '1': new Date().toDateString() },
  })
  showCenter(true)
  await waitFor(() => expect(client.isFetching()).toBe(0))
  await userEvent.click(
    screen.getByRole('button', { name: /First announcement/ })
  )
  const dialog = await screen.findByRole('dialog')
  expect(screen.getAllByRole('dialog')).toHaveLength(1)
  expect(
    within(dialog).getByRole('tab', { name: 'System Announcements' })
  ).toHaveAttribute('aria-selected', 'true')
  await waitFor(() => expect(viewed.get(1)?.size).toBe(3))
  expect(
    screen.getByLabelText('Notifications', { selector: 'button' })
  ).toHaveTextContent('1')
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  await userEvent.click(
    screen.getByLabelText('Notifications', { selector: 'button' })
  )
  expect(screen.getAllByRole('dialog')).toHaveLength(1)
  expect(
    screen.getByRole('tab', { name: 'System Announcements' })
  ).toHaveAttribute('aria-selected', 'true')
})

it('suppresses only automatic reminders for the local calendar day and account, not manual opens or badges', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 9, 19, 23, 55))
  updateContent(announcements)
  showCenter()
  const dialog = await screen.findByRole('dialog')
  await waitFor(() => expect(viewed.get(1)?.size).toBe(3))
  await userEvent.click(
    within(dialog).getByRole('button', { name: 'Close Today' })
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  updateContent(announcements, 'Late-night notice')
  await waitFor(() =>
    expect(
      screen.getByLabelText('Notifications', { selector: 'button' })
    ).toHaveTextContent('1')
  )
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await userEvent.click(
    screen.getByLabelText('Notifications', { selector: 'button' })
  )
  expect(await screen.findByRole('dialog')).toBeVisible()
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 2, username: 'second', role: 1 })
  )
  expect(await screen.findByRole('dialog')).toBeVisible()
  await waitFor(() => expect(viewed.get(2)?.size).toBe(3))
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  act(() => {
    vi.setSystemTime(new Date(2026, 9, 20, 0, 1))
    useAuthStore.getState().auth.setUser({ id: 1, username: 'first', role: 1 })
  })
  updateContent(announcements, 'After-midnight notice')
  await waitFor(() =>
    expect(screen.getByText('After-midnight notice')).toBeVisible()
  )
})

it('allows anonymous manual access without read API calls or automatic reminders', async () => {
  useAuthStore.getState().auth.reset()
  showCenter()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalled()
  await userEvent.click(
    screen.getByLabelText('Notifications', { selector: 'button' })
  )
  await userEvent.click(
    screen.getByRole('tab', { name: 'System Announcements' })
  )
  expect(screen.getByText('First announcement')).toBeVisible()
  expect(api.post).not.toHaveBeenCalled()
})

it('does not resubmit pending receipts after closing, reopening or remounting', async () => {
  let acknowledge!: (value: { data: { success: boolean } }) => void
  vi.mocked(api.post).mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        acknowledge = resolve
      })
  )
  const view = showCenter()
  await screen.findByText('Second announcement')
  await waitFor(() => expect(api.post).toHaveBeenCalledOnce())
  expect(
    screen.getByLabelText('Notifications', { selector: 'button' })
  ).toHaveTextContent('3')
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  view.unmount()
  showCenter()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await userEvent.click(
    screen.getByLabelText('Notifications', { selector: 'button' })
  )
  expect(api.post).toHaveBeenCalledOnce()
  await act(async () => acknowledge({ data: { success: true } }))
  await waitFor(() => expect(client.isMutating()).toBe(0))
  expect(
    screen.getByLabelText('Notifications', { selector: 'button' })
  ).not.toHaveTextContent('3')
})

it('does not retry failed receipts under a different account or share account read caches', async () => {
  let rejectFirst!: (error: Error) => void
  vi.mocked(api.post).mockImplementationOnce(
    () =>
      new Promise((_, reject) => {
        rejectFirst = reject
      })
  )
  viewed.set(2, new Set(['id:12']))
  showCenter()
  await screen.findByText('Second announcement')
  await waitFor(() => expect(api.post).toHaveBeenCalledOnce())
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 2, username: 'second', role: 1 })
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  await act(async () => rejectFirst(new Error('Connection lost')))
  await waitFor(() => expect(client.isMutating()).toBe(0))
  expect(api.post).toHaveBeenCalledOnce()
  expect(client.getQueryData(['announcement-views', 1])).toEqual([])
  expect(client.getQueryData(['announcement-views', 2])).toEqual(['id:12'])
})

it('ignores empty content, orders invalid dates last and uses descending numeric IDs for undated ties', async () => {
  client.setQueryData(['status'], {
    announcements_enabled: true,
    announcements: [
      { id: 20, content: '   ', publishDate: '2026-10-20' },
      { id: 21, content: 'Invalid date', publishDate: 'invalid-date' },
      { id: 22, content: 'Undated newer' },
      ...announcements,
    ],
  })
  showCenter()
  const dialog = await screen.findByRole('dialog')
  const text = [...dialog.querySelectorAll('article')].map(
    (item) => item.textContent
  )
  expect(text).toEqual([
    expect.stringContaining('Second announcement'),
    expect.stringContaining('Third announcement'),
    expect.stringContaining('First announcement'),
    expect.stringContaining('Undated newer'),
    expect.stringContaining('Invalid date'),
  ])
})

it('reminds independently about a long notice edit when no announcements exist, without replaying read notices', async () => {
  const prefix = 'Existing notification content '.repeat(5)
  updateContent([], `${prefix}Original ending`)
  const view = showCenter()
  await waitFor(() =>
    expect(screen.getByText(`${prefix}Original ending`)).toBeVisible()
  )
  await waitFor(() => expect(viewed.get(1)?.size).toBe(1))
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  view.unmount()
  useNotificationStore.setState({ sessions: {} })
  client.removeQueries({ queryKey: ['announcement-views'] })
  showCenter()
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  updateContent([], `${prefix}Changed ending`)
  await waitFor(() =>
    expect(screen.getByText(`${prefix}Changed ending`)).toBeVisible()
  )
  await waitFor(() => expect(viewed.get(1)?.size).toBe(2))
})

it('persists account-local day suppression and only reminds about unread new content after midnight', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 9, 19, 23, 58))
  viewed.set(1, new Set(['id:12']))
  updateContent(announcements)
  const view = showCenter()
  await waitFor(() => expect(client.isFetching()).toBe(0))
  await userEvent.click(
    screen.getByLabelText('Notifications', { selector: 'button' })
  )
  await userEvent.click(screen.getByRole('button', { name: 'Close Today' }))
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  updateContent(announcements, 'Suppressed new notice')
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  view.unmount()
  // A browser restart restores only the per-account local date, not session read flags.
  const persisted = localStorage.getItem('notification-storage')
  useNotificationStore.setState({ sessions: {}, closedUntilByAccount: {} })
  if (persisted) localStorage.setItem('notification-storage', persisted)
  await useNotificationStore.persist.rehydrate()
  const suppressedView = showCenter()
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  suppressedView.unmount()
  act(() => vi.setSystemTime(new Date(2026, 9, 20, 0, 1)))
  // The next visit can show the previously suppressed new notice, not read history.
  showCenter()
  await waitFor(() =>
    expect(screen.getByText('Suppressed new notice')).toBeVisible()
  )
  expect(screen.getByRole('tab', { name: 'Notice' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await waitFor(() => expect(viewed.get(1)?.size).toBe(2))
})

it('limits read receipts to ten visible announcements and retries only that visible batch', async () => {
  vi.mocked(api.post).mockRejectedValueOnce(new Error('Receipt unavailable'))
  updateContent(
    Array.from({ length: 257 }, (_, index) => ({
      id: index + 1,
      content: `Publication ${index + 1}`,
    }))
  )
  showCenter()
  const dialog = await screen.findByRole('dialog')
  await screen.findByRole('alert')
  await waitFor(() => expect(client.isMutating()).toBe(0))
  expect(viewed.get(1)).toBeUndefined()
  expect(
    screen.getByLabelText('Notifications', { selector: 'button' })
  ).not.toHaveTextContent('99+')
  expect(api.post).toHaveBeenCalledTimes(1)
  await userEvent.click(within(dialog).getByRole('button', { name: 'Retry' }))
  await waitFor(() => expect(viewed.get(1)?.size).toBe(10))
  expect(
    vi
      .mocked(api.post)
      .mock.calls.map(([, body]) => (body as { keys: string[] }).keys.length)
  ).toEqual([10, 10])
  expect(
    screen.getByLabelText('Notifications', { selector: 'button' })
  ).not.toHaveTextContent('99+')
})
