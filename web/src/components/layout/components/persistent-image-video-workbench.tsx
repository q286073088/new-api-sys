/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU
Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useRouterState } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useState, type ReactNode } from 'react'

import { LoadingState } from '@/components/loading-state'
import { cn } from '@/lib/utils'

import { Main } from './main'

const ImageVideoWorkbenchPage = lazy(async () => {
  const page = await import('@/features/image-video-workbench')
  return { default: page.ImageVideoWorkbenchPage }
})

type PersistentImageVideoWorkbenchProps = {
  children: ReactNode
}

export function PersistentImageVideoWorkbench(
  props: PersistentImageVideoWorkbenchProps
) {
  const active = useRouterState({
    select: (state) =>
      state.matches.some(
        (match) => match.routeId === '/_authenticated/image-video-workbench/'
      ),
  })
  const [hasVisited, setHasVisited] = useState(active)

  useEffect(() => {
    if (active) setHasVisited(true)
  }, [active])

  return (
    <>
      {(active || hasVisited) && (
        // Keep query subscriptions alive while hidden. Activity would dispose
        // the frame query (gcTime: 0), causing the iframe URL to reload on return.
        <div
          hidden={!active}
          className={cn('flex min-h-0 flex-1 flex-col', !active && 'hidden')}
        >
          <Suspense
            fallback={
              <Main className='items-center justify-center'>
                <LoadingState />
              </Main>
            }
          >
            <ImageVideoWorkbenchPage />
          </Suspense>
        </div>
      )}
      {!active && props.children}
    </>
  )
}
