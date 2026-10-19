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
import { create } from 'zustand'
import { persist } from 'zustand/middleware'

export type NotificationTab = 'notice' | 'announcements'

interface NotificationSession {
  open: boolean
  activeTab: NotificationTab
  selectedKey: string | null
  observedAnnouncementKeys: string[] | null
  pendingAnnouncementKeys: string[]
  presentedKeys: string[]
  guestReadKeys: string[]
}

export const EMPTY_NOTIFICATION_SESSION: NotificationSession = {
  open: false,
  activeTab: 'notice',
  selectedKey: null,
  observedAnnouncementKeys: null,
  pendingAnnouncementKeys: [],
  presentedKeys: [],
  guestReadKeys: [],
}

interface NotificationState {
  sessions: Record<string, NotificationSession>
  closedUntilByAccount: Record<string, string>
  openCenter: (
    account: string,
    tab?: NotificationTab,
    selectedKey?: string
  ) => void
  closeCenter: (account: string, today?: string) => void
  setActiveTab: (account: string, tab: NotificationTab) => void
  observeAnnouncements: (account: string, keys: string[]) => string[]
  rememberPresented: (account: string, keys: string[]) => void
  markGuestRead: (keys: string[]) => void
}

// Only the local-day suppression is persisted. Read receipts belong to the
// server account; legacy browser-wide read flags must not cross account boundaries.
export const useNotificationStore = create<NotificationState>()(
  persist(
    (set, get) => ({
      sessions: {},
      closedUntilByAccount: {},
      openCenter: (account, tab, selectedKey) => {
        set((state) => {
          const session = state.sessions[account] ?? EMPTY_NOTIFICATION_SESSION
          return {
            sessions: {
              ...state.sessions,
              [account]: {
                ...session,
                open: true,
                activeTab: tab ?? session.activeTab,
                selectedKey: selectedKey ?? null,
              },
            },
          }
        })
      },
      closeCenter: (account, today) => {
        set((state) => ({
          sessions: {
            ...state.sessions,
            [account]: {
              ...(state.sessions[account] ?? EMPTY_NOTIFICATION_SESSION),
              open: false,
              selectedKey: null,
            },
          },
          closedUntilByAccount: today
            ? { ...state.closedUntilByAccount, [account]: today }
            : state.closedUntilByAccount,
        }))
      },
      setActiveTab: (account, tab) => {
        set((state) => ({
          sessions: {
            ...state.sessions,
            [account]: {
              ...(state.sessions[account] ?? EMPTY_NOTIFICATION_SESSION),
              activeTab: tab,
              selectedKey: null,
            },
          },
        }))
      },
      observeAnnouncements: (account, keys) => {
        set((state) => {
          const session = state.sessions[account] ?? EMPTY_NOTIFICATION_SESSION
          const previous = session.observedAnnouncementKeys
          if (
            previous &&
            previous.length === keys.length &&
            previous.every((key, i) => key === keys[i])
          ) {
            return state
          }
          // On first load, only the newest announcement can trigger a reminder.
          // Later additions must alert even when backdated or missing a date.
          const added =
            previous === null
              ? keys.slice(0, 1)
              : keys.filter((key) => !previous.includes(key))
          return {
            sessions: {
              ...state.sessions,
              [account]: {
                ...session,
                observedAnnouncementKeys: keys,
                pendingAnnouncementKeys: [
                  ...new Set([...session.pendingAnnouncementKeys, ...added]),
                ].filter((key) => keys.includes(key)),
              },
            },
          }
        })
        return get().sessions[account]?.pendingAnnouncementKeys ?? []
      },
      rememberPresented: (account, keys) => {
        set((state) => {
          const session = state.sessions[account] ?? EMPTY_NOTIFICATION_SESSION
          if (keys.every((key) => session.presentedKeys.includes(key))) {
            return state
          }
          return {
            sessions: {
              ...state.sessions,
              [account]: {
                ...session,
                presentedKeys: [
                  ...new Set([...session.presentedKeys, ...keys]),
                ],
              },
            },
          }
        })
      },
      markGuestRead: (keys) => {
        set((state) => {
          const session = state.sessions.anonymous ?? EMPTY_NOTIFICATION_SESSION
          return {
            sessions: {
              ...state.sessions,
              anonymous: {
                ...session,
                guestReadKeys: [
                  ...new Set([...session.guestReadKeys, ...keys]),
                ],
              },
            },
          }
        })
      },
    }),
    {
      name: 'notification-storage',
      version: 1,
      migrate: () => ({ closedUntilByAccount: {} }),
      partialize: (state) => ({
        closedUntilByAccount: state.closedUntilByAccount,
      }),
    }
  )
)
