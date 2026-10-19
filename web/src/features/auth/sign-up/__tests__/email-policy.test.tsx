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

import {
  captureReferralAttribution,
  getReferralAttribution,
} from '@/features/auth/lib/storage'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { SignUpForm } from '../components/sign-up-form'

const restrictedStatus = {
  email_verification: true,
  email_domain_whitelist: ['qq.com', 'gmail.com'],
  email_alias_restriction: false,
  oauth_register_enabled: false,
}

function renderSignUp(status = restrictedStatus) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, status)
  const verificationRequests: string[] = []
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/verification') {
      verificationRequests.push(String(config?.params?.email))
      return { data: { success: true } }
    }
    return { data: { success: true, data: status } }
  })

  const root = createRootRoute({ component: Outlet })
  const router = createRouter({
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/sign-up',
        component: SignUpForm,
      }),
      createRoute({
        getParentRoute: () => root,
        path: '/sign-in',
        component: () => <div>Sign-in page</div>,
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
  window.localStorage.clear()
  window.history.replaceState(null, '', '/')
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

it('submits the latest explicit attribution pair and clears it after registration succeeds', async () => {
  window.history.replaceState(null, '', '/sign-up?aff=first&source=old')
  // Root captures first; the real form captures the same URL on mount.
  captureReferralAttribution(window.location.search)
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  renderSignUp({ ...restrictedStatus, email_verification: false })
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Username'), 'new-invitee')
  await user.type(
    screen.getByLabelText('Password', { exact: true }),
    'example-password'
  )
  await user.type(
    screen.getByLabelText('Confirm password', { exact: true }),
    'example-password'
  )
  // An explicitly attributed SPA navigation takes precedence over mount-time data.
  captureReferralAttribution('?aff=latest&source=%E5%90%88%E4%BD%9C')
  await user.click(screen.getByRole('button', { name: 'Create account' }))
  expect(await screen.findByText('Sign-in page')).toBeVisible()
  expect(post).toHaveBeenCalledWith(
    '/api/user/register',
    expect.objectContaining({ aff_code: 'latest', invite_source: '合作' }),
    expect.anything()
  )
  expect(getReferralAttribution()).toEqual({ aff_code: '', invite_source: '' })
})
