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
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { MonitoringSettingsSection } from '../monitoring-settings-section'

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <MonitoringSettingsSection
          defaultValues={{
            QuotaRemindThreshold: '1000',
            'perf_metrics_setting.enabled': true,
            'perf_metrics_setting.flush_interval': 5,
            'perf_metrics_setting.bucket_time': 'hour',
            'perf_metrics_setting.retention_days': 0,
          }}
        />
      </SettingsPageProvider>
    </>
  )
}

async function renderSettings() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  const router = createRouter({
    routeTree: createRootRoute({ component: Fixture }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return screen.findByRole('textbox', {
    name: 'Default balance warning amount (USD)',
  })
}

const initialConfig = useSystemConfigStore.getState().config
beforeEach(() => {
  useSystemConfigStore.setState({
    config: { ...initialConfig, currency: { ...DEFAULT_CURRENCY_CONFIG } },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  vi.spyOn(toast, 'info')
})
afterEach(() => {
  vi.restoreAllMocks()
  useSystemConfigStore.setState({ config: initialConfig })
})

test('shows the existing global default as USD and preserves it on an unchanged save', async () => {
  const input = await renderSettings()
  expect(input).toHaveValue('0.002')
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(toast.info).toHaveBeenCalledWith('No changes to save')
  )
  expect(api.put).not.toHaveBeenCalled()
})

test.each([
  ['2.5', '1250000'],
  ['0', '0'],
])(
  'saves a global money threshold of %s as %s quota units',
  async (amount, quota) => {
    const input = await renderSettings()
    fireEvent.change(input, { target: { value: amount } })
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: 'QuotaRemindThreshold',
        value: quota,
      })
    )
  }
)

test('rejects a positive amount too small to represent instead of disabling reminders', async () => {
  const input = await renderSettings()
  fireEvent.change(input, { target: { value: '0.0000001' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  expect(
    await screen.findByText('Enter a valid balance warning amount.')
  ).toBeInTheDocument()
  expect(api.put).not.toHaveBeenCalled()
})
