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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, beforeAll, expect, it } from 'vitest'

import { markInterfaceLanguageChosen } from '@/i18n/languages'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { CustomerServiceDialog } from '../customer-service-dialog'
import { LanguageSwitcher } from '../language-switcher'

beforeAll(() => {
  i18next.addResourceBundle('zhCN', 'translation', {
    'Contact support': '联系客服',
  })
})

afterEach(async () => {
  localStorage.clear()
  await i18next.changeLanguage('en')
})

function renderDialog() {
  const client = new QueryClient()
  client.setQueryData(STATUS_QUERY_KEY, { customer_service_qq: '10000' })
  render(
    <QueryClientProvider client={client}>
      <LanguageSwitcher />
      <CustomerServiceDialog />
    </QueryClientProvider>
  )
}

it('defaults to simplified Chinese when the user has not picked a language', () => {
  renderDialog()
  expect(screen.getByRole('button', { name: '联系客服' })).toBeInTheDocument()
})

it('follows the interface language once the user picked one', () => {
  markInterfaceLanguageChosen()
  renderDialog()
  expect(
    screen.getByRole('button', { name: 'Contact support' })
  ).toBeInTheDocument()
})

it('switches with the interface on the first language change', async () => {
  const user = userEvent.setup()
  renderDialog()
  expect(screen.getByRole('button', { name: '联系客服' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Change language' }))
  await user.click(await screen.findByRole('menuitem', { name: 'English' }))
  expect(
    await screen.findByRole('button', { name: 'Contact support' })
  ).toBeInTheDocument()
})
