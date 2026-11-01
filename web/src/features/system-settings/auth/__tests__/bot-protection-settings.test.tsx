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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance, type i18n } from 'i18next'
import { useState, type ComponentProps } from 'react'
import { I18nextProvider } from 'react-i18next'
import { toast } from 'sonner'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { BotProtectionSection } from '../bot-protection-section'

const defaults: ComponentProps<typeof BotProtectionSection>['defaultValues'] = {
  TurnstileCheckEnabled: false,
  TurnstileSiteKey: '',
  TurnstileSecretKey: '',
}

let testI18n: i18n

function Fixture(props: { values?: Partial<typeof defaults> }) {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  )

  return (
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={client}>
        <div ref={setContainer} />
        <SettingsPageProvider actionsContainer={container}>
          <BotProtectionSection
            defaultValues={{ ...defaults, ...props.values }}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
}

beforeEach(async () => {
  testI18n = createInstance()
  await testI18n.init({
    lng: 'en',
    fallbackLng: 'en',
    resources: { en: { translation: {} } },
    interpolation: { escapeValue: false },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

describe('Turnstile settings saves', () => {
  it('saves both keys before enabling protection on first configuration', async () => {
    const user = userEvent.setup()
    render(<Fixture />)
    await user.type(screen.getByLabelText('Site Key'), 'site-key')
    await user.type(screen.getByLabelText('Secret Key'), 'secret-key')
    await user.click(screen.getByRole('switch', { name: 'Enable Turnstile' }))
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(3))
    expect(vi.mocked(api.put).mock.calls.map((call) => call[1])).toEqual([
      { key: 'TurnstileSiteKey', value: 'site-key' },
      { key: 'TurnstileSecretKey', value: 'secret-key' },
      { key: 'TurnstileCheckEnabled', value: true },
    ])
  })

  it('disables protection before clearing configured keys', async () => {
    const user = userEvent.setup()
    render(
      <Fixture
        values={{
          TurnstileCheckEnabled: true,
          TurnstileSiteKey: 'site-key',
          TurnstileSecretKey: 'secret-key',
        }}
      />
    )
    await user.click(screen.getByRole('switch', { name: 'Enable Turnstile' }))
    await user.clear(screen.getByLabelText('Site Key'))
    await user.clear(screen.getByLabelText('Secret Key'))
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(3))
    expect(vi.mocked(api.put).mock.calls.map((call) => call[1])).toEqual([
      { key: 'TurnstileCheckEnabled', value: false },
      { key: 'TurnstileSiteKey', value: '' },
      { key: 'TurnstileSecretKey', value: '' },
    ])
  })

  it('does not enable protection when saving a key fails and permits retry', async () => {
    vi.mocked(api.put)
      .mockResolvedValueOnce({ data: { success: true } })
      .mockResolvedValueOnce({
        data: { success: false, message: 'Save failed' },
      })
    const errorToast = vi.spyOn(toast, 'error')
    const user = userEvent.setup()
    render(<Fixture />)
    await user.type(screen.getByLabelText('Site Key'), 'site-key')
    await user.type(screen.getByLabelText('Secret Key'), 'secret-key')
    await user.click(screen.getByRole('switch', { name: 'Enable Turnstile' }))
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() => expect(errorToast).toHaveBeenCalledTimes(1))
    expect(api.put).toHaveBeenCalledTimes(2)
    const save = await screen.findByRole('button', { name: 'Save Changes' })
    expect(save).toBeEnabled()
    await user.click(save)
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(5))
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: 'TurnstileCheckEnabled',
      value: true,
    })
  })
})
