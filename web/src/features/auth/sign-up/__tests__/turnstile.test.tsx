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
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import type { SystemStatus } from '@/features/auth/types'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { SignUpForm } from '../components/sign-up-form'

interface Challenge {
  verify: (token: string) => void
  expire: () => void
  fail: () => void
}

const challenges: Challenge[] = []

function renderSignUp(overrides: Partial<SystemStatus> = {}) {
  const status = {
    turnstile_check: true,
    turnstile_site_key: 'test-site-key',
    email_verification: false,
    oauth_register_enabled: false,
    ...overrides,
  }
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, status)
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true } })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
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
  return { user: userEvent.setup(), get, post }
}

async function fillPasswordRegistration(
  user: ReturnType<typeof userEvent.setup>
) {
  await user.type(await screen.findByLabelText('Username'), 'new-user')
  await user.type(
    screen.getByLabelText('Password', { exact: true }),
    'example-password'
  )
  await user.type(
    screen.getByLabelText('Confirm password', { exact: true }),
    'example-password'
  )
}

beforeEach(() => {
  challenges.length = 0
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  // Mock only Cloudflare's browser SDK; the real component, hooks and API run.
  vi.stubGlobal('turnstile', {
    render(element: HTMLElement, options: Record<string, unknown>) {
      const challenge: Challenge = {
        verify: options.callback as Challenge['verify'],
        expire: options['expired-callback'] as Challenge['expire'],
        fail: options['error-callback'] as Challenge['fail'],
      }
      challenges.push(challenge)
      const token = `token-${challenges.length}`
      const button = document.createElement('button')
      button.type = 'button'
      button.textContent = 'Complete human check'
      button.addEventListener('click', () => {
        button.disabled = true
        challenge.verify(token)
      })
      element.replaceChildren(button)
    },
  })
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  window.localStorage.clear()
  window.history.replaceState(null, '', '/')
})

it('submits the verified token and redirects after successful password registration', async () => {
  const { user, post } = renderSignUp()
  await fillPasswordRegistration(user)
  expect(screen.getByRole('button', { name: 'Create account' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Complete human check' }))
  await user.click(screen.getByRole('button', { name: 'Create account' }))
  expect(await screen.findByText('Sign-in page')).toBeVisible()
  expect(post).toHaveBeenCalledWith(
    '/api/user/register',
    expect.objectContaining({ turnstile: 'token-1' }),
    { params: { turnstile: 'token-1' } }
  )
})

it.each(['business', 'network'] as const)(
  'requires a fresh token to retry registration after a %s failure',
  async (failure) => {
    const { user, post } = renderSignUp()
    if (failure === 'business') {
      post.mockResolvedValueOnce({
        data: { success: false, message: 'Registration rejected' },
      })
    } else {
      post.mockRejectedValueOnce(new Error('Network unavailable'))
    }
    await fillPasswordRegistration(user)
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    await user.click(screen.getByRole('button', { name: 'Create account' }))
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Complete human check' })
      ).toBeEnabled()
    )
    expect(
      screen.getByRole('button', { name: 'Create account' })
    ).toBeDisabled()
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    await user.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('Sign-in page')).toBeVisible()
    expect(
      post.mock.calls.map(([, , config]) => config?.params?.turnstile)
    ).toEqual(['token-1', 'token-2'])
  }
)

it.each(['success', 'business', 'network'] as const)(
  'consumes the email-code token after a %s response and uses a fresh token for registration',
  async (outcome) => {
    const { user, get, post } = renderSignUp({ email_verification: true })
    if (outcome === 'business') {
      get.mockResolvedValueOnce({
        data: { success: false, message: 'Email rejected' },
      })
    } else if (outcome === 'network') {
      get.mockRejectedValueOnce(new Error('Network unavailable'))
    }
    await fillPasswordRegistration(user)
    await user.type(
      screen.getByPlaceholderText('name@example.com'),
      'new@example.com'
    )
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    await user.click(screen.getByRole('button', { name: 'Send code' }))
    expect(get).toHaveBeenCalledWith('/api/verification', {
      params: { email: 'new@example.com', turnstile: 'token-1' },
    })
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Complete human check' })
      ).toBeEnabled()
    )
    expect(
      screen.getByRole('button', { name: 'Create account' })
    ).toBeDisabled()
    if (outcome === 'success') {
      expect(screen.getByRole('button', { name: /Resend/ })).toBeDisabled()
    } else {
      expect(screen.getByRole('button', { name: 'Send code' })).toBeDisabled()
    }
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    let registrationToken = 'token-2'
    if (outcome !== 'success') {
      await user.click(screen.getByRole('button', { name: 'Send code' }))
      expect(
        get.mock.calls.map(([, config]) => config?.params?.turnstile)
      ).toEqual(['token-1', 'token-2'])
      await waitFor(() =>
        expect(
          screen.getByRole('button', { name: 'Complete human check' })
        ).toBeEnabled()
      )
      expect(
        screen.getByRole('button', { name: 'Create account' })
      ).toBeDisabled()
      await user.click(
        screen.getByRole('button', { name: 'Complete human check' })
      )
      registrationToken = 'token-3'
    }
    await user.type(screen.getByPlaceholderText('Verification code'), '123456')
    await user.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('Sign-in page')).toBeVisible()
    expect(post).toHaveBeenCalledWith(
      '/api/user/register',
      expect.objectContaining({ turnstile: registrationToken }),
      { params: { turnstile: registrationToken } }
    )
  }
)

it.each(['expire', 'fail'] as const)(
  'blocks password registration and email codes when Cloudflare reports %s',
  async (event) => {
    const { user, get, post } = renderSignUp({ email_verification: true })
    await fillPasswordRegistration(user)
    await user.type(
      screen.getByPlaceholderText('name@example.com'),
      'new@example.com'
    )
    await user.type(screen.getByPlaceholderText('Verification code'), '123456')
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    expect(screen.getByRole('button', { name: 'Create account' })).toBeEnabled()
    act(() => challenges.at(-1)?.[event]())
    expect(
      screen.getByRole('button', { name: 'Create account' })
    ).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Send code' })).toBeDisabled()
    expect(get).not.toHaveBeenCalled()
    expect(post).not.toHaveBeenCalled()
    act(() => challenges.at(-1)?.verify('fresh-after-expiry'))
    await user.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByText('Sign-in page')).toBeVisible()
    expect(post).toHaveBeenCalledWith(
      '/api/user/register',
      expect.objectContaining({ turnstile: 'fresh-after-expiry' }),
      { params: { turnstile: 'fresh-after-expiry' } }
    )
  }
)

it('preserves the verified token when local password or email policy validation rejects the input', async () => {
  const { user, get, post } = renderSignUp({
    email_verification: true,
    email_domain_whitelist: ['example.com'],
  })
  await user.click(
    await screen.findByRole('button', { name: 'Complete human check' })
  )
  await user.click(screen.getByRole('button', { name: 'Create account' }))
  expect(await screen.findByText('Please enter your username')).toBeVisible()
  await user.type(
    screen.getByPlaceholderText('name@example.com'),
    'user@invalid.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  expect(
    await screen.findByText(
      'This email domain cannot be used to register. Allowed domains: example.com'
    )
  ).toBeVisible()
  expect(get).not.toHaveBeenCalled()
  expect(post).not.toHaveBeenCalled()
  await user.clear(screen.getByPlaceholderText('name@example.com'))
  await user.type(
    screen.getByPlaceholderText('name@example.com'),
    'user@example.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  expect(get).toHaveBeenCalledWith('/api/verification', {
    params: { email: 'user@example.com', turnstile: 'token-1' },
  })
})

it('keeps OAuth and WeChat available without a token and after token expiry', async () => {
  const { user } = renderSignUp({
    oauth_register_enabled: true,
    github_oauth: true,
    wechat_login: true,
  })
  const github = await screen.findByRole('button', {
    name: /Continue with GitHub/,
  })
  const wechat = screen.getByRole('button', { name: /Continue with WeChat/ })
  expect(github).toBeEnabled()
  expect(wechat).toBeEnabled()
  await user.click(screen.getByRole('button', { name: 'Complete human check' }))
  act(() => challenges.at(-1)?.expire())
  expect(github).toBeEnabled()
  expect(wechat).toBeEnabled()
  await user.click(wechat)
  expect(
    await screen.findByRole('dialog', { name: 'WeChat sign in' })
  ).toBeVisible()
})

it.each(['registration', 'email code'] as const)(
  'ignores new CAPTCHA tokens and blocks duplicate password requests while %s is pending',
  async (operation) => {
    const { user, get, post } = renderSignUp({ email_verification: true })
    let completeRequest:
      | ((value: { data: { success: boolean } }) => void)
      | undefined
    const pending = new Promise<{ data: { success: boolean } }>((resolve) => {
      completeRequest = resolve
    })
    if (operation === 'registration') {
      post.mockReturnValueOnce(pending)
    } else {
      get.mockReturnValueOnce(pending)
    }
    await fillPasswordRegistration(user)
    await user.type(
      screen.getByPlaceholderText('name@example.com'),
      'new@example.com'
    )
    await user.type(screen.getByPlaceholderText('Verification code'), '123456')
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    const submit = screen.getByRole('button', { name: 'Create account' })
    const send = screen.getByRole('button', { name: 'Send code' })
    await user.click(operation === 'registration' ? submit : send)
    // Cloudflare may finish a retry while the server is still checking the old token.
    act(() => challenges.at(-1)?.verify('token-during-pending-request'))
    expect(submit).toBeDisabled()
    expect(send).toBeDisabled()
    await user.click(submit)
    await user.click(send)
    // Enter must not bypass the disabled password buttons.
    await user.click(screen.getByLabelText('Username'))
    await user.keyboard('{Enter}')
    expect(post).toHaveBeenCalledTimes(operation === 'registration' ? 1 : 0)
    expect(get).toHaveBeenCalledTimes(operation === 'email code' ? 1 : 0)
    await act(async () => completeRequest?.({ data: { success: false } }))
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Complete human check' })
      ).toBeEnabled()
    )
    expect(submit).toBeDisabled()
    await user.click(
      screen.getByRole('button', { name: 'Complete human check' })
    )
    await user.click(submit)
    expect(await screen.findByText('Sign-in page')).toBeVisible()
    expect(post).toHaveBeenLastCalledWith(
      '/api/user/register',
      expect.objectContaining({ turnstile: 'token-2' }),
      { params: { turnstile: 'token-2' } }
    )
  }
)

it('keeps password registration usable when Turnstile is disabled', async () => {
  const { user, post } = renderSignUp({ turnstile_check: false })
  await fillPasswordRegistration(user)
  expect(
    screen.queryByRole('button', { name: 'Complete human check' })
  ).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Create account' }))
  expect(await screen.findByText('Sign-in page')).toBeVisible()
  expect(post).toHaveBeenCalledWith(
    '/api/user/register',
    expect.objectContaining({ turnstile: '' }),
    { params: { turnstile: '' } }
  )
})
