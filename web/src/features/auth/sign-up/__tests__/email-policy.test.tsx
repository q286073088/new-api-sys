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
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { SignUpForm } from '../components/sign-up-form'

const restrictedStatus = {
  email_verification: true,
  email_domain_whitelist: ['qq.com', 'gmail.com'],
  email_alias_restriction: false,
  oauth_register_enabled: false,
}

function renderSignUp() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, restrictedStatus)
  const verificationRequests: string[] = []
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/verification') {
      verificationRequests.push(String(config?.params?.email))
      return { data: { success: true } }
    }
    return { data: { success: true, data: restrictedStatus } }
  })

  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/sign-up',
        component: SignUpForm,
      }),
    ]),
    history: createMemoryHistory({ initialEntries: ['/sign-up'] }),
  })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { verificationRequests }
}

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
})

it('lists the allowed email domains under the email field when the domain restriction is enabled', async () => {
  renderSignUp()

  expect(
    await screen.findByText('Allowed email domains: qq.com, gmail.com')
  ).toBeVisible()
})

it('does not request a verification code for a domain outside the whitelist and names the allowed domains', async () => {
  const { verificationRequests } = renderSignUp()
  const user = userEvent.setup()

  await user.type(
    await screen.findByPlaceholderText('name@example.com'),
    'user@example.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))

  expect(
    await screen.findByText(
      'This email domain cannot be used to register. Allowed domains: qq.com, gmail.com'
    )
  ).toBeVisible()
  expect(screen.getByPlaceholderText('name@example.com')).toHaveAttribute(
    'aria-invalid',
    'true'
  )
  expect(verificationRequests).toEqual([])
})

it('requests a verification code when the email domain is whitelisted', async () => {
  const { verificationRequests } = renderSignUp()
  const user = userEvent.setup()

  await user.type(
    await screen.findByPlaceholderText('name@example.com'),
    'user@QQ.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))

  await waitFor(() => expect(verificationRequests).toEqual(['user@QQ.com']))
})
