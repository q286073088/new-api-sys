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
import { useState } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ChannelAlertNotificationSettings } from '../channel-alert-notification-settings'
import { ChannelHealthSection } from '../channel-health-section'
import { defaultRequestPolicySettings } from '../defaults'

const settingsUrl = '/api/option/channel-alert-notification'
const savedSettings = { wecom_enabled: true, wecom_webhook_configured: true }
let client: QueryClient

function SettingsHarness(props: { health: boolean }) {
  const [actions, setActions] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setActions} />
      <SettingsPageProvider
        actionsContainer={actions}
        suppressSectionHeader={false}
      >
        {props.health ? (
          <ChannelHealthSection defaultValues={defaultRequestPolicySettings} />
        ) : (
          <ChannelAlertNotificationSettings />
        )}
      </SettingsPageProvider>
    </>
  )
}

function showSettings(health = false) {
  render(
    <QueryClientProvider client={client}>
      <SettingsHarness health={health} />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: savedSettings },
  })
  vi.spyOn(api, 'put').mockResolvedValue({
    data: { success: true, data: savedSettings },
  })
  vi.spyOn(api, 'patch').mockResolvedValue({
    data: { success: true, data: { options: {} } },
  })
})

afterEach(() => {
  cleanup()
  client.clear()
  vi.restoreAllMocks()
})

it('never requests or fills the saved webhook and preserves it when the input is blank', async () => {
  const user = userEvent.setup()
  showSettings()
  const webhook = await screen.findByLabelText('WeCom webhook URL')
  expect(webhook).toHaveValue('')
  expect(webhook).toHaveAttribute('type', 'password')
  expect(screen.getByText('Configured')).toBeVisible()
  expect(api.get).toHaveBeenCalledWith(settingsUrl)
  await user.click(
    screen.getByRole('switch', { name: 'Enable WeCom channel alerts' })
  )
  await user.click(
    screen.getByRole('button', { name: 'Save notification settings' })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(settingsUrl, { wecom_enabled: false })
  )
  expect(api.patch).not.toHaveBeenCalled()
  expect(webhook).toHaveValue('')
})

it('masks replacement values and supports cancelling or saving an explicit credential clear', async () => {
  const user = userEvent.setup()
  vi.mocked(api.put)
    .mockResolvedValueOnce({ data: { success: true, data: savedSettings } })
    .mockResolvedValue({
      data: {
        success: true,
        data: { wecom_enabled: true, wecom_webhook_configured: false },
      },
    })
  showSettings()
  const webhook = await screen.findByLabelText('WeCom webhook URL')
  await user.type(
    webhook,
    ' https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=replacement '
  )
  await user.click(
    screen.getByRole('button', { name: 'Save notification settings' })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(settingsUrl, {
      wecom_webhook:
        'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=replacement',
    })
  )
  await waitFor(() => expect(webhook).toHaveValue(''))

  await user.click(screen.getByRole('button', { name: 'Clear saved value' }))
  expect(screen.getByText('Will clear on save')).toBeVisible()
  expect(api.put).toHaveBeenCalledTimes(1)
  await user.click(screen.getByRole('button', { name: 'Cancel clearing' }))
  expect(screen.getByText('Configured')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Clear saved value' }))
  await user.click(
    screen.getByRole('button', { name: 'Save notification settings' })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenLastCalledWith(settingsUrl, {
      wecom_webhook: '',
    })
  )
  expect(await screen.findByText('Not configured')).toBeVisible()
  expect(
    screen.getByText('Alerts are skipped until a webhook is configured.')
  ).toBeVisible()
  expect(
    screen.queryByRole('button', { name: 'Clear saved value' })
  ).not.toBeInTheDocument()
})

it.each(['business', 'network'])(
  'retains input after a %s save error and permits a retry',
  async (failure) => {
    const user = userEvent.setup()
    if (failure === 'business') {
      vi.mocked(api.put).mockResolvedValueOnce({
        data: { success: false, message: 'Webhook URL rejected' },
      })
    } else {
      vi.mocked(api.put).mockRejectedValueOnce(
        new Error('Webhook URL rejected')
      )
    }
    showSettings()
    const webhook = await screen.findByLabelText('WeCom webhook URL')
    await user.type(
      webhook,
      'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=replacement'
    )
    await user.click(
      screen.getByRole('button', { name: 'Save notification settings' })
    )
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Webhook URL rejected'
    )
    expect(webhook).toHaveValue(
      'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=replacement'
    )
    await user.click(
      screen.getByRole('button', { name: 'Save notification settings' })
    )
    await waitFor(() => expect(webhook).toHaveValue(''))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(api.put).toHaveBeenCalledTimes(2)
  }
)

it('updates a cached switch from the background response while preserving an edited webhook and saving only that webhook', async () => {
  const user = userEvent.setup()
  client.setQueryData(['channel-alert-notification-settings'], {
    ...savedSettings,
    wecom_enabled: false,
  })
  let finishRefresh!: () => void
  const refreshReady = new Promise<void>((resolve) => {
    finishRefresh = resolve
  })
  vi.mocked(api.get).mockImplementationOnce(async () => {
    await refreshReady
    return { data: { success: true, data: savedSettings } }
  })
  showSettings()
  const toggle = screen.getByRole('switch', {
    name: 'Enable WeCom channel alerts',
  })
  expect(toggle).not.toBeChecked()
  const webhook = screen.getByLabelText('WeCom webhook URL')
  const replacement =
    'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=replacement'
  await user.type(webhook, replacement)
  await act(async () => finishRefresh())
  await waitFor(() => expect(toggle).toBeChecked())
  expect(webhook).toHaveValue(replacement)
  await user.click(
    screen.getByRole('button', { name: 'Save notification settings' })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(settingsUrl, {
      wecom_webhook: replacement,
    })
  )
  await waitFor(() => expect(webhook).toHaveValue(''))
  expect(
    screen.getByRole('button', { name: 'Save notification settings' })
  ).toBeDisabled()
  expect(api.put).toHaveBeenCalledTimes(1)
})

it('preserves a dirty switch across cache updates and omits changes reverted to the current server value', async () => {
  const user = userEvent.setup()
  showSettings()
  const toggle = await screen.findByRole('switch', {
    name: 'Enable WeCom channel alerts',
  })
  await user.click(toggle)
  await act(async () => {
    client.setQueryData(['channel-alert-notification-settings'], {
      ...savedSettings,
      wecom_webhook_configured: false,
    })
  })
  expect(await screen.findByText('Not configured')).toBeVisible()
  expect(toggle).not.toBeChecked()
  await user.click(toggle)
  expect(
    screen.getByRole('button', { name: 'Save notification settings' })
  ).toBeDisabled()
  expect(api.put).not.toHaveBeenCalled()
  await user.click(toggle)
  await user.click(
    screen.getByRole('button', { name: 'Save notification settings' })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(settingsUrl, { wecom_enabled: false })
  )
})

it.each([
  'not-a-url',
  'https://invalid.example/webhook',
  'http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example',
  'https://qyapi.weixin.qq.com/cgi-bin/webhook/send',
  'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example&extra=value',
])(
  'shows a webhook field error without submitting the invalid destination %s',
  async (value) => {
    const user = userEvent.setup()
    showSettings()
    const webhook = await screen.findByLabelText('WeCom webhook URL')
    await user.type(webhook, value)
    await user.click(
      screen.getByRole('button', { name: 'Save notification settings' })
    )
    expect(await screen.findByText('Must be a valid URL')).toBeVisible()
    expect(webhook).toHaveAttribute('aria-invalid', 'true')
    expect(webhook).toHaveAccessibleDescription(/Must be a valid URL/)
    expect(api.put).not.toHaveBeenCalled()
  }
)

it('shows an actionable loading failure and allows enabling notifications without a saved webhook', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get)
    .mockResolvedValueOnce({
      data: { success: false, message: 'Destination unavailable' },
    })
    .mockResolvedValue({
      data: {
        success: true,
        data: { wecom_enabled: false, wecom_webhook_configured: false },
      },
    })
  vi.mocked(api.put).mockResolvedValue({
    data: {
      success: true,
      data: { wecom_enabled: true, wecom_webhook_configured: false },
    },
  })
  showSettings()
  expect(await screen.findByText('Destination unavailable')).toBeVisible()
  expect(screen.queryByLabelText('WeCom webhook URL')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  const toggle = await screen.findByRole('switch', {
    name: 'Enable WeCom channel alerts',
  })
  toggle.focus()
  await user.keyboard(' ')
  expect(toggle).toBeChecked()
  expect(
    screen.getByText('Alerts are skipped until a webhook is configured.')
  ).toBeVisible()
  await user.click(
    screen.getByRole('button', { name: 'Save notification settings' })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(settingsUrl, { wecom_enabled: true })
  )
})

it('saves monitor options independently and explains the master-only schedule, safe disabling and top-three limit', async () => {
  const user = userEvent.setup()
  showSettings(true)
  expect(await screen.findByLabelText('WeCom webhook URL')).toBeVisible()
  expect(
    screen.getByRole('heading', { name: 'Channel alert notifications' })
  ).toBeVisible()
  const autoDisable = screen.getByRole('switch', {
    name: 'Auto-disable after consecutive errors',
  })
  const spendAlert = screen.getByRole('switch', {
    name: 'Alert on high user spend',
  })
  expect(autoDisable).not.toBeChecked()
  expect(spendAlert).not.toBeChecked()
  expect(
    screen.getByRole('spinbutton', {
      name: 'Consecutive errors before disabling',
    })
  ).toHaveValue(3)
  expect(
    screen.getByRole('spinbutton', { name: 'Spend alert window (minutes)' })
  ).toHaveValue(10)
  expect(
    screen.getByRole('spinbutton', { name: 'Spend alert threshold' })
  ).toHaveValue(100)
  expect(
    screen.getByText(/Only consecutive upstream failures count/)
  ).toHaveTextContent('global auto-disable and channel AutoBan')
  expect(
    screen.getByText(/Runs every 10 minutes on the master node/)
  ).toHaveTextContent(
    'monitoring anomalies only alert and never disable channels'
  )
  expect(screen.getByText(/Alerts with the top 3 users/)).toHaveTextContent(
    'Windows shorter than 10 minutes may be missed'
  )
  await user.click(autoDisable)
  await user.click(spendAlert)
  const window = screen.getByRole('spinbutton', {
    name: 'Spend alert window (minutes)',
  })
  fireEvent.change(window, { target: { value: '5' } })
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(api.patch).toHaveBeenCalledWith('/api/option/request_policy', {
      options: {
        'monitor_setting.channel_error_auto_disable_enabled': 'true',
        'monitor_setting.user_spend_alert_enabled': 'true',
        'monitor_setting.user_spend_alert_window_minutes': '5',
      },
    })
  )
  expect(api.put).not.toHaveBeenCalled()
})

it.each([
  [
    'Consecutive errors before disabling',
    '101',
    'Consecutive errors must be between 1 and 100',
  ],
  [
    'Spend alert window (minutes)',
    '1441',
    'Spend alert window must be between 1 and 1,440 minutes',
  ],
  [
    'Spend alert threshold',
    '0',
    'Spend alert threshold must be greater than 0',
  ],
  [
    'Spend alert threshold',
    '1000001',
    'Spend alert threshold must not exceed 1,000,000',
  ],
])(
  'rejects an invalid %s value of %s before saving',
  async (label, value, message) => {
    const user = userEvent.setup()
    showSettings(true)
    const input = screen.getByRole('spinbutton', { name: label })
    fireEvent.change(input, { target: { value } })
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    expect(await screen.findByText(message)).toBeVisible()
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(api.patch).not.toHaveBeenCalled()
    expect(api.put).not.toHaveBeenCalled()
  }
)
