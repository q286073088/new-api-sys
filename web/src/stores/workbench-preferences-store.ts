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
import { createJSONStorage, persist } from 'zustand/middleware'

type WorkbenchPreferences = {
  selections: Record<string, number>
  activeScope: string | null
  rememberKey: (scope: string, keyId: number) => void
  forgetKey: (scope: string) => void
}

export const useWorkbenchPreferencesStore = create<WorkbenchPreferences>()(
  persist(
    (set) => ({
      selections: {},
      activeScope: null,
      rememberKey: (scope, keyId) =>
        set((state) => ({
          selections: { ...state.selections, [scope]: keyId },
          activeScope: scope,
        })),
      forgetKey: (scope) =>
        set((state) => {
          const selections = { ...state.selections }
          delete selections[scope]
          return {
            selections,
            activeScope: state.activeScope === scope ? null : state.activeScope,
          }
        }),
    }),
    {
      name: 'image-video-workbench-preferences',
      version: 1,
      partialize: (state) => ({
        selections: state.selections,
        activeScope: state.activeScope,
      }),
      storage: createJSONStorage(() => ({
        getItem: (name) => {
          try {
            return localStorage.getItem(name)
          } catch {
            return null
          }
        },
        setItem: (name, value) => {
          try {
            localStorage.setItem(name, value)
          } catch {
            // Keep the in-memory preference when browser storage is unavailable.
          }
        },
        removeItem: (name) => {
          try {
            localStorage.removeItem(name)
          } catch {
            // Browser storage may be disabled.
          }
        },
      })),
    }
  )
)
