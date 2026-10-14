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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createElement } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import * as keyApi from '@/features/keys/api'
import type { ApiKey } from '@/features/keys/types'

import { ImageVideoWorkbenchPage } from '..'
import {
  buildWorkbenchURL,
  hasWorkbenchKeyPlaceholder,
  isExternalWorkbenchURL,
  isValidWorkbenchURLTemplate,
} from '../workbench-url'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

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

  it('fetches the selected key only after the user opens the embedded workbench', async () => {
    const user = userEvent.setup()
    const listedKey = {
      id: 7,
      name: 'Workbench key',
      key: 'sk-****masked',
      status: 1,
    } as ApiKey
    const listKeys = vi.spyOn(keyApi, 'getApiKeys').mockResolvedValue({
      success: true,
      data: { items: [listedKey], total: 1, page: 1, page_size: 100 },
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
    client.setQueryData(['status'], {
      image_video_workbench_url:
        'https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}',
      server_address: 'https://api.example.com/v1',
    })

    render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(ImageVideoWorkbenchPage)
      )
    )

    const select = await screen.findByRole('combobox', { name: 'API key' })
    expect(listKeys).toHaveBeenCalledOnce()
    expect(fetchKey).not.toHaveBeenCalled()
    expect(screen.queryByTitle('Image/video workbench')).not.toBeInTheDocument()

    await user.selectOptions(select, '7')
    await user.click(screen.getByRole('button', { name: 'Open workbench' }))

    expect(fetchKey).toHaveBeenCalledWith(7)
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
      'allow-forms allow-scripts allow-same-origin allow-downloads'
    )
    client.clear()
  })
})
