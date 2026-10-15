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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AnimatedOutlet } from '@/components/page-transition'
import * as keyApi from '@/features/keys/api'
import type { ApiKey } from '@/features/keys/types'
import { Route as WorkbenchRoute } from '@/routes/_authenticated/image-video-workbench'
import { useAuthStore } from '@/stores/auth-store'
import { useWorkbenchPreferencesStore } from '@/stores/workbench-preferences-store'

import { PersistentImageVideoWorkbench } from '../persistent-image-video-workbench'

const template = 'https://canvas.example.com/?apiKey={key}&baseUrl={address}'
const serverAddress = 'https://api.example.com/v1'
const scope = JSON.stringify([41, template, serverAddress])
const clients: QueryClient[] = []

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  localStorage.clear()
  useAuthStore
    .getState()
    .auth.setUser({ id: 41, username: 'creator', role: 10 })
  useWorkbenchPreferencesStore.setState({ selections: {}, activeScope: null })
  useWorkbenchPreferencesStore.getState().rememberKey(scope, 7)
  useWorkbenchPreferencesStore.setState({ activeScope: null })
})

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  useAuthStore.getState().auth.reset()
  useWorkbenchPreferencesStore.setState({ selections: {}, activeScope: null })
  localStorage.clear()
  vi.restoreAllMocks()
})

function PersistentLayout() {
  return (
    <PersistentImageVideoWorkbench>
      <AnimatedOutlet />
    </PersistentImageVideoWorkbench>
  )
}

async function renderFixture(initialPath = '/image-video-workbench') {
  const listKeys = vi.spyOn(keyApi, 'getApiKeys').mockResolvedValue({
    success: true,
    data: {
      items: [
        {
          id: 7,
          name: 'Workbench key',
          key: 'sk-****masked',
          status: 1,
        } as ApiKey,
      ],
      total: 1,
      page: 1,
      page_size: 100,
    },
  })
  const fetchKey = vi.spyOn(keyApi, 'fetchTokenKey').mockResolvedValue({
    success: true,
    data: { key: 'selected-secret' },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  client.setQueryData(['status'], {
    image_video_workbench_url: template,
    server_address: serverAddress,
  })

  const root = createRootRoute()
  const layout = createRoute({
    getParentRoute: () => root,
    id: '_authenticated',
    component: PersistentLayout,
  })
  const workbench = createRoute({
    getParentRoute: () => layout,
    path: '/image-video-workbench/',
    component: WorkbenchRoute.options.component,
  })
  const otherMenu = createRoute({
    getParentRoute: () => layout,
    path: '/keys',
    component: () => <p>Other menu</p>,
  })
  const signIn = createRoute({
    getParentRoute: () => root,
    path: '/sign-in',
    component: () => <p>Sign in</p>,
  })
  const router = createRouter({
    routeTree: root.addChildren([
      layout.addChildren([workbench, otherMenu]),
      signIn,
    ]),
    history: createMemoryHistory({ initialEntries: [initialPath] }),
  })

  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { router, listKeys, fetchKey }
}

describe('PersistentImageVideoWorkbench', () => {
  it('does not initialize the workbench until its menu is first opened', async () => {
    const fixture = await renderFixture('/keys')

    expect(screen.getByText('Other menu')).toBeVisible()
    expect(screen.queryByTitle('Image/video workbench')).not.toBeInTheDocument()
    expect(fixture.listKeys).not.toHaveBeenCalled()
    expect(fixture.fetchKey).not.toHaveBeenCalled()

    await act(async () => {
      await fixture.router.navigate({ to: '/image-video-workbench' })
    })
    expect(
      await screen.findByTitle('Image/video workbench')
    ).toBeInTheDocument()
  })

  it('keeps the same loaded iframe and URL when switching away and back', async () => {
    const fixture = await renderFixture()
    const iframe = (await screen.findByTitle(
      'Image/video workbench'
    )) as HTMLIFrameElement
    fireEvent.load(iframe)
    const frameWindow = iframe.contentWindow
    const frameURL = iframe.src
    expect(iframe).toBeVisible()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(screen.queryByText('Other menu')).not.toBeInTheDocument()

    await act(async () => {
      await fixture.router.navigate({ to: '/keys' })
    })
    expect(screen.getByText('Other menu')).toBeVisible()
    expect(iframe).toBeInTheDocument()
    expect(iframe).not.toBeVisible()

    await act(async () => {
      await fixture.router.navigate({ to: '/image-video-workbench' })
    })
    expect(await screen.findByTitle('Image/video workbench')).toBe(iframe)
    expect(iframe.contentWindow).toBe(frameWindow)
    expect(iframe.src).toBe(frameURL)
    expect(iframe).toBeVisible()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(fixture.fetchKey).toHaveBeenCalledOnce()
  })

  it('finishes an in-flight iframe load while another menu is visible', async () => {
    const fixture = await renderFixture()
    const iframe = await screen.findByTitle('Image/video workbench')
    expect(screen.getByRole('status')).toBeVisible()

    await act(async () => {
      await fixture.router.navigate({ to: '/keys' })
    })
    fireEvent.load(iframe)
    expect(iframe).toBeInTheDocument()
    expect(iframe).not.toBeVisible()

    await act(async () => {
      await fixture.router.navigate({ to: '/image-video-workbench' })
    })
    expect(await screen.findByTitle('Image/video workbench')).toBe(iframe)
    expect(iframe).toBeVisible()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(fixture.fetchKey).toHaveBeenCalledOnce()
  })

  it('discards the previous account iframe even while the workbench is hidden', async () => {
    const fixture = await renderFixture()
    const iframe = await screen.findByTitle('Image/video workbench')
    fireEvent.load(iframe)
    await act(async () => {
      await fixture.router.navigate({ to: '/keys' })
    })

    act(() => {
      useAuthStore
        .getState()
        .auth.setUser({ id: 42, username: 'other', role: 10 })
    })
    expect(iframe).not.toBeInTheDocument()

    await act(async () => {
      await fixture.router.navigate({ to: '/image-video-workbench' })
    })
    expect(
      await screen.findByRole('combobox', { name: 'API key' })
    ).toHaveValue('')
    expect(screen.queryByTitle('Image/video workbench')).not.toBeInTheDocument()
  })

  it('destroys the retained iframe when leaving the authenticated layout', async () => {
    const fixture = await renderFixture()
    const iframe = await screen.findByTitle('Image/video workbench')
    fireEvent.load(iframe)
    await act(async () => {
      await fixture.router.navigate({ to: '/keys' })
    })

    await act(async () => {
      await fixture.router.navigate({ to: '/sign-in' })
    })
    expect(screen.getByText('Sign in')).toBeVisible()
    expect(iframe).not.toBeInTheDocument()
  })
})
