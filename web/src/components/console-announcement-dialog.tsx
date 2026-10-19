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
import { Bell, Megaphone } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { RichContent } from '@/components/rich-content'
import { Button } from '@/components/ui/button'
import { IconBadge } from '@/components/ui/icon-badge'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { Notifications } from '@/hooks/use-notifications'
import { getAnnouncementColorClass } from '@/lib/colors'
import { formatDateTimeObject } from '@/lib/time'
import { cn } from '@/lib/utils'

export function ConsoleAnnouncementDialog(props: {
  notifications: Notifications
}) {
  const { t } = useTranslation()
  const notifications = props.notifications
  const attemptedRead = useRef('')
  const selectedArticle = useRef<HTMLElement>(null)

  useEffect(() => {
    if (
      !notifications.userId ||
      notifications.loading ||
      notifications.contentError ||
      !notifications.viewsReady
    ) {
      return
    }
    const pendingAnnouncements = notifications.observeAnnouncements(
      notifications.visibleAnnouncements.map((item) => item.key)
    )
    const candidates = [
      ...pendingAnnouncements,
      notifications.noticeKey,
    ].filter((key): key is string => Boolean(key))
    if (notifications.popoverOpen) {
      // The current candidates were available in this visit. Closing must not
      // immediately queue the other tab (or older entries); only future updates alert.
      notifications.rememberPresented(candidates)
      return
    }
    if (notifications.closedUntilDate === new Date().toDateString()) return
    const next = candidates.find(
      (key) =>
        !notifications.readSet.has(key) &&
        !notifications.presentedKeys.includes(key)
    )
    if (!next) return
    notifications.rememberPresented(candidates)
    notifications.openPopover(
      next === notifications.noticeKey ? 'notice' : 'announcements'
    )
  }, [notifications])

  useEffect(() => {
    if (!notifications.popoverOpen) {
      attemptedRead.current = ''
      return
    }
    if (
      notifications.loading ||
      notifications.contentError ||
      !notifications.viewsReady ||
      notifications.markingRead ||
      notifications.readError ||
      !notifications.unreadKeys.length
    ) {
      return
    }
    const signature = JSON.stringify([
      notifications.account,
      notifications.activeTab,
      notifications.unreadKeys,
    ])
    if (attemptedRead.current === signature) return
    attemptedRead.current = signature
    notifications.markVisibleRead()
  }, [notifications])

  useEffect(() => {
    if (
      !notifications.popoverOpen ||
      notifications.activeTab !== 'announcements' ||
      !notifications.selectedKey ||
      notifications.loading
    ) {
      return
    }
    selectedArticle.current?.scrollIntoView?.({ block: 'nearest' })
  }, [
    notifications.popoverOpen,
    notifications.activeTab,
    notifications.selectedKey,
    notifications.loading,
  ])

  return (
    <Dialog
      open={notifications.popoverOpen}
      onOpenChange={notifications.setPopoverOpen}
      title={
        <>
          <IconBadge tone='primary' size='sm'>
            <Bell />
          </IconBadge>
          {t('System Announcements')}
        </>
      }
      description={t('Latest platform updates and notices')}
      titleClassName='flex items-center gap-2.5 font-semibold'
      headerClassName='border-b pb-4 pr-8'
      contentClassName='overflow-hidden sm:max-w-4xl'
      bodyClassName='py-0'
      footerClassName='bg-muted/30 flex-row flex-wrap items-center justify-end border-t sm:justify-end'
      footer={
        <>
          {notifications.readError && (
            <div
              role='alert'
              className='text-destructive flex min-w-0 flex-1 items-center gap-2 text-xs'
            >
              <span>{t('Unable to sync read status. Please retry.')}</span>
              <Button
                variant='ghost'
                size='sm'
                onClick={notifications.retryRead}
                disabled={notifications.markingRead}
              >
                {t('Retry')}
              </Button>
            </div>
          )}
          <Button
            variant='outline'
            className='shrink-0'
            onClick={notifications.closeToday}
          >
            {t('Close Today')}
          </Button>
          <Button
            className='min-w-24 shrink-0'
            onClick={notifications.closePopover}
          >
            {t('Close')}
          </Button>
        </>
      }
    >
      <Tabs
        value={notifications.activeTab}
        onValueChange={(value) => {
          if (value === 'notice' || value === 'announcements') {
            notifications.setActiveTab(value)
          }
        }}
      >
        <TabsList className='mb-2 h-9 w-full rounded-full'>
          <TabsTrigger value='notice' className='gap-2 rounded-full px-4'>
            <Bell className='size-4' />
            {t('Notice')}
          </TabsTrigger>
          <TabsTrigger
            value='announcements'
            className='gap-2 rounded-full px-4'
          >
            <Megaphone className='size-4' />
            {t('System Announcements')}
          </TabsTrigger>
        </TabsList>
        <ScrollArea className='h-[min(52dvh,32rem)] pr-3'>
          {notifications.loading && <LoadingState />}
          {!notifications.loading && notifications.contentError && (
            <ErrorState
              title={t('Loading failed')}
              onRetry={notifications.refetchContent}
            />
          )}
          {!notifications.loading && !notifications.contentError && (
            <>
              <TabsContent value='notice' className='mt-0 py-3'>
                {notifications.notice ? (
                  <RichContent
                    breaks
                    content={notifications.notice}
                    className='text-sm leading-7 break-words'
                  />
                ) : (
                  <EmptyState
                    icon={Bell}
                    title={t('No announcements at this time')}
                  />
                )}
              </TabsContent>
              <TabsContent value='announcements' className='mt-0'>
                {!notifications.visibleAnnouncements.length && (
                  <EmptyState
                    icon={Megaphone}
                    title={t('No system announcements')}
                  />
                )}
                {notifications.visibleAnnouncements.map((item) => {
                  const date = new Date(item.publishDate)
                  return (
                    <article
                      key={item.key}
                      id={`announcement-${item.key}`}
                      ref={
                        item.key === notifications.selectedKey
                          ? selectedArticle
                          : undefined
                      }
                      className='border-border/60 space-y-3 border-b py-5 last:border-0'
                    >
                      <div className='flex items-start gap-3'>
                        <span
                          className={cn(
                            'mt-2 size-2 shrink-0 rounded-full',
                            getAnnouncementColorClass(item.type)
                          )}
                        />
                        <div className='min-w-0 flex-1 space-y-3'>
                          {item.title && (
                            <h3 className='font-semibold'>{item.title}</h3>
                          )}
                          {Number.isFinite(date.getTime()) && (
                            <time
                              dateTime={item.publishDate}
                              className='text-muted-foreground block text-xs'
                            >
                              {formatDateTimeObject(date)}
                            </time>
                          )}
                          <RichContent
                            breaks
                            content={item.content}
                            className='text-sm leading-7 break-words'
                          />
                          {item.extra && (
                            <RichContent
                              breaks
                              content={item.extra}
                              className='text-muted-foreground text-sm leading-7 break-words'
                            />
                          )}
                        </div>
                      </div>
                    </article>
                  )
                })}
              </TabsContent>
            </>
          )}
        </ScrollArea>
      </Tabs>
    </Dialog>
  )
}
