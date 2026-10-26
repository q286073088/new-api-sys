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
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createElement } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import * as keyApi from '@/features/keys/api'
import type { ApiKey } from '@/features/keys/types'
import { useAuthStore } from '@/stores/auth-store'
import { useWorkbenchPreferencesStore } from '@/stores/workbench-preferences-store'

import { ImageVideoWorkbenchPage } from '..'
import {
  buildWorkbenchURL,
  buildWorkbenchResumeURL,
  hasWorkbenchKeyPlaceholder,
  isExternalWorkbenchURL,
  isValidWorkbenchURLTemplate,
} from '../workbench-url'

const template = 'https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}'
const serverAddress = 'https://api.example.com/v1'
const scope = JSON.stringify([41, template, serverAddress])
const clients: QueryClient[] = []

beforeEach(() => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 41, username: 'creator', role: 10 })
  useWorkbenchPreferencesStore.setState({ selections: {}, activeScope: null })
  localStorage.clear()
})

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  useAuthStore.getState().auth.reset()
  useWorkbenchPreferencesStore.setState({ selections: {}, activeScope: null })
  localStorage.clear()
  vi.restoreAllMocks()
})

function setupWorkbench(
  keys = [
    { id: 7, name: 'Workbench key', key: 'sk-****masked', status: 1 } as ApiKey,
  ]
) {
  const listKeys = vi.spyOn(keyApi, 'getApiKeys').mockResolvedValue({
    success: true,
    data: { items: keys, total: keys.length, page: 1, page_size: 100 },
  })
  const fetchKey = vi.spyOn(keyApi, 'fetchTokenKey').mockResolvedValue({
    success: true,
    data: { key: 'selected-secret' },
  })
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  })
  clients.push(client)
  client.setQueryData(['status'], {
    image_video_workbench_url: template,
    server_address: serverAddress,
  })

  const view = render(
    createElement(
      QueryClientProvider,
      { client },
      createElement(ImageVideoWorkbenchPage)
    )
  )
  return { client, view, listKeys, fetchKey }
}

describe('image/video workbench URL templates', () => {
  it('accepts HTTPS URLs with placeholders in query values', () => {
    expect(
      isValidWorkbenchURLTemplate(
        'https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}'
      )
    ).toBe(true)
    expect(hasWorkbenchKeyPlaceholder('https://example.com/?key={key}')).toBe(
      true
    )
    expect(
      hasWorkbenchKeyPlaceholder('https://example.com/?address={address}')
    ).toBe(false)
  })

  it.each([
    'http://example.com/?key={key}',
    'https://{key}.example.com/',
    'https://example.com/{key}',
    'https://example.com/?{key}=value',
    'https://example.com/?{key}=value&apiKey={key}',
    'https://example.com/?{key}&apiKey={key}',
    'https://example.com/#key={key}',
    'https://example.com/#fragment?key={key}',
    'https://user:pass@example.com/?key={key}',
    'https://example.com/?key={unknown}',
    'https://example.com/?key=%7Bkey%7D',
  ])('rejects unsafe or unsupported template: %s', (template) => {
    expect(isValidWorkbenchURLTemplate(template)).toBe(false)
  })

  it('encodes substituted values without changing the configured origin or other parameters', () => {
    const url = new URL(
      buildWorkbenchURL(
        'https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}&mode=canvas',
        {
          key: 'sk-test&admin=true',
          address: 'https://api.example.com/v1',
        }
      )
    )

    expect(url.origin).toBe('https://huabu.ykxai.top')
    expect(url.searchParams.get('apiKey')).toBe('sk-test&admin=true')
    expect(url.searchParams.get('baseUrl')).toBe('https://api.example.com/v1')
    expect(url.searchParams.get('mode')).toBe('canvas')
  })

  it('requires a key only when the template requests one', () => {
    expect(() =>
      buildWorkbenchURL('https://example.com/?key={key}', {
        address: 'https://api.example.com',
      })
    ).toThrow('An API key is required')
    expect(
      buildWorkbenchURL('https://example.com/?base={address}', {
        address: 'https://api.example.com',
      })
    ).toContain('base=https%3A%2F%2Fapi.example.com')
  })

  it('allows storage only for a workbench on a different origin', () => {
    expect(
      isExternalWorkbenchURL(
        'https://huabu.ykxai.top/?apiKey=key',
        'https://api.example.com'
      )
    ).toBe(true)
    expect(
      isExternalWorkbenchURL(
        'https://api.example.com/workbench',
        'https://api.example.com'
      )
    ).toBe(false)
  })

  it('resumes the embedded configuration without reimporting credentials or changing other URL parameters', () => {
    const url = new URL(
      buildWorkbenchResumeURL(
        'https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}&mode=canvas&tag=a%26b#board'
      )
    )
    expect(url.origin).toBe('https://huabu.ykxai.top')
    expect(url.searchParams.has('apiKey')).toBe(false)
    expect(url.searchParams.has('baseUrl')).toBe(false)
    expect(url.searchParams.get('mode')).toBe('canvas')
    expect(url.searchParams.get('tag')).toBe('a&b')
    expect(url.hash).toBe('#board')
  })
})

describe('image/video workbench onboarding', () => {
  it('requires first-use confirmation, then persists only the key ID and automatically reopens after a refresh', async () => {
    const user = userEvent.setup()
    const first = setupWorkbench()

    const select = await screen.findByRole('combobox', { name: 'API key' })
    expect(first.listKeys).toHaveBeenCalledOnce()
    expect(first.fetchKey).not.toHaveBeenCalled()
    expect(
      screen.getByText('Please select the API key you want to use first')
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Open workbench' })
    ).toBeDisabled()
    expect(screen.queryByTitle('Image/video workbench')).not.toBeInTheDocument()

    await user.selectOptions(select, '7')
    expect(first.fetchKey).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Open workbench' }))

    expect(first.fetchKey).toHaveBeenCalledWith(7)
    const iframe = await screen.findByTitle('Image/video workbench')
    await waitFor(() => {
      const target = new URL((iframe as HTMLIFrameElement).src)
      expect(target.searchParams.get('apiKey')).toBe('sk-selected-secret')
      expect(target.searchParams.get('baseUrl')).toBe(
        'https://api.example.com/v1'
      )
    })
    expect(iframe).toHaveAttribute('referrerpolicy', 'no-referrer')
    expect(iframe).toHaveAttribute(
      'sandbox',
      'allow-forms allow-scripts allow-same-origin allow-downloads allow-popups'
    )
    expect(screen.getByRole('status')).toBeVisible()
    fireEvent.load(iframe)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('combobox', { name: 'API key' })
    ).not.toBeInTheDocument()
    const saved =
      localStorage.getItem('image-video-workbench-preferences') ?? ''
    expect(saved).not.toBe('')
    expect(JSON.parse(saved).state.selections[scope]).toBe(7)
    expect(saved).not.toContain('selected-secret')
    expect(saved).not.toContain('masked')

    first.view.unmount()
    first.client.clear()
    useWorkbenchPreferencesStore.setState({ selections: {}, activeScope: null })
    localStorage.setItem('image-video-workbench-preferences', saved)
    await useWorkbenchPreferencesStore.persist.rehydrate()

    first.fetchKey.mockClear()
    first.listKeys.mockClear()
    const reopened = setupWorkbench()
    const resumedFrame = await screen.findByTitle('Image/video workbench')
    expect(resumedFrame).toHaveAttribute('src', 'https://huabu.ykxai.top/')
    expect(reopened.fetchKey).not.toHaveBeenCalled()
    expect(reopened.listKeys).not.toHaveBeenCalled()
    expect(
      screen.queryByRole('combobox', { name: 'API key' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Open workbench' })
    ).not.toBeInTheDocument()

    expect(
      screen.queryByRole('heading', { name: 'Image/video workbench' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Close workbench' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Reload workbench' })
    ).not.toBeInTheDocument()
  })

  it('keeps the loading indicator visible from key retrieval until the embedded workbench loads', async () => {
    const user = userEvent.setup()
    const fixture = setupWorkbench()
    let resolveKey!: (
      response: Awaited<ReturnType<typeof keyApi.fetchTokenKey>>
    ) => void
    fixture.fetchKey.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveKey = resolve
        })
    )

    await user.selectOptions(
      await screen.findByRole('combobox', { name: 'API key' }),
      '7'
    )
    await user.click(screen.getByRole('button', { name: 'Open workbench' }))
    expect(await screen.findByText('Loading...')).toBeVisible()
    expect(screen.queryByTitle('Image/video workbench')).not.toBeInTheDocument()

    await act(async () => {
      resolveKey({ success: true, data: { key: 'selected-secret' } })
    })
    const iframe = await screen.findByTitle('Image/video workbench')
    expect(screen.getByText('Loading...')).toBeVisible()
    expect(screen.getByRole('status')).toBeVisible()
    expect(screen.getByRole('main')).toHaveAttribute('aria-busy', 'true')
    expect(iframe).toHaveAttribute('aria-hidden', 'true')

    fireEvent.load(iframe)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(screen.getByRole('main')).toHaveAttribute('aria-busy', 'false')
    expect(iframe).toHaveAttribute('aria-hidden', 'false')
    expect(iframe).toBeVisible()
  })

  it('shows a fresh loading indicator on each automatic open and removes the unused page toolbar', async () => {
    useWorkbenchPreferencesStore.getState().rememberKey(scope, 7)
    const first = setupWorkbench()
    const iframe = await screen.findByTitle('Image/video workbench')

    expect(screen.getByText('Loading...')).toBeVisible()
    expect(screen.getByRole('status')).toBeVisible()
    expect(
      screen.queryByRole('heading', { name: 'Image/video workbench' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Close workbench' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Reload workbench' })
    ).not.toBeInTheDocument()
    fireEvent.load(iframe)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()

    first.view.unmount()
    first.client.clear()
    const reopened = setupWorkbench()
    const resumedFrame = await screen.findByTitle('Image/video workbench')
    expect(screen.getByRole('status')).toBeVisible()
    expect(resumedFrame).toHaveAttribute('aria-hidden', 'true')
    expect(reopened.listKeys).not.toHaveBeenCalled()
    expect(reopened.fetchKey).not.toHaveBeenCalled()
    fireEvent.load(resumedFrame)
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(resumedFrame).toHaveAttribute('aria-hidden', 'false')
    expect(resumedFrame).toBeVisible()
  })

  it.each(['deleted', 'disabled'])(
    'returns to key selection when reimporting a %s remembered key after a workspace switch',
    async (state) => {
      useWorkbenchPreferencesStore.getState().rememberKey(scope, 7)
      useWorkbenchPreferencesStore.setState({ activeScope: null })
      const keys =
        state === 'disabled'
          ? [
              {
                id: 7,
                name: 'Disabled key',
                key: 'sk-****masked',
                status: 2,
              } as ApiKey,
            ]
          : []
      const fixture = setupWorkbench(keys)

      expect(
        await screen.findByRole('combobox', { name: 'API key' })
      ).toHaveValue('')
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Unable to retrieve the selected API key.'
      )
      expect(
        screen.getByRole('button', { name: 'Open workbench' })
      ).toBeDisabled()
      expect(fixture.fetchKey).not.toHaveBeenCalled()
      expect(
        screen.queryByTitle('Image/video workbench')
      ).not.toBeInTheDocument()
    }
  )

  it('lets the user select another key after an automatic retrieval failure without retrying indefinitely', async () => {
    useWorkbenchPreferencesStore.getState().rememberKey(scope, 7)
    useWorkbenchPreferencesStore.setState({ activeScope: null })
    const fixture = setupWorkbench()
    fixture.fetchKey.mockResolvedValueOnce({ success: false })

    const select = await screen.findByRole('combobox', { name: 'API key' })
    expect(select).toHaveValue('')
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Unable to retrieve the selected API key.'
    )
    expect(fixture.fetchKey).toHaveBeenCalledOnce()
    const user = userEvent.setup()
    await user.selectOptions(select, '7')
    await user.click(screen.getByRole('button', { name: 'Open workbench' }))
    await screen.findByTitle('Image/video workbench')
  })

  it.each(['account', 'workbench', 'server'])(
    'does not reuse a selection after the %s changes',
    async (change) => {
      useWorkbenchPreferencesStore.getState().rememberKey(scope, 7)
      const fixture = setupWorkbench()
      const resumedFrame = await screen.findByTitle('Image/video workbench')
      expect(resumedFrame).toHaveAttribute('src', 'https://huabu.ykxai.top/')

      await act(async () => {
        if (change === 'account') {
          useAuthStore
            .getState()
            .auth.setUser({ id: 42, username: 'other', role: 10 })
          return
        }
        fixture.client.setQueryData(['status'], {
          image_video_workbench_url:
            change === 'workbench'
              ? 'https://other.example.com/?key={key}&base={address}'
              : template,
          server_address:
            change === 'server'
              ? 'https://other-api.example.com'
              : serverAddress,
        })
      })

      expect(
        await screen.findByRole('combobox', { name: 'API key' })
      ).toHaveValue('')
      expect(
        screen.queryByTitle('Image/video workbench')
      ).not.toBeInTheDocument()
      expect(fixture.fetchKey).not.toHaveBeenCalled()
    }
  )

  it('reimports the current account key rather than resuming a different account configuration', async () => {
    useWorkbenchPreferencesStore.getState().rememberKey(scope, 7)
    useWorkbenchPreferencesStore
      .getState()
      .rememberKey(JSON.stringify([42, template, serverAddress]), 8)
    const fixture = setupWorkbench()
    const iframe = await screen.findByTitle('Image/video workbench')
    expect(
      new URL((iframe as HTMLIFrameElement).src).searchParams.get('apiKey')
    ).toBe('sk-selected-secret')
    expect(fixture.fetchKey).toHaveBeenCalledWith(7)
    fireEvent.load(iframe)
    expect(useWorkbenchPreferencesStore.getState().activeScope).toBe(scope)
  })

  it('does not mount a stale workbench when the account changes during key retrieval', async () => {
    const user = userEvent.setup()
    const fixture = setupWorkbench()
    let resolveKey!: (
      response: Awaited<ReturnType<typeof keyApi.fetchTokenKey>>
    ) => void
    fixture.fetchKey.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveKey = resolve
        })
    )
    await user.selectOptions(
      await screen.findByRole('combobox', { name: 'API key' }),
      '7'
    )
    await user.click(screen.getByRole('button', { name: 'Open workbench' }))
    await waitFor(() => expect(fixture.fetchKey).toHaveBeenCalledOnce())
    await act(async () => {
      useAuthStore
        .getState()
        .auth.setUser({ id: 42, username: 'other', role: 10 })
    })
    await screen.findByRole('combobox', { name: 'API key' })
    await act(async () => {
      resolveKey({ success: true, data: { key: 'old-user-secret' } })
    })
    expect(screen.queryByTitle('Image/video workbench')).not.toBeInTheDocument()
    expect(localStorage.getItem('image-video-workbench-preferences')).toBeNull()
    expect(
      useWorkbenchPreferencesStore.getState().selections[scope]
    ).toBeUndefined()
  })
})
