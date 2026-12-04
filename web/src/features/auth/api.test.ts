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
import { act, renderHook } from '@testing-library/react'
import { toast } from 'sonner'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api, type RefreshOutcome } from '@/lib/api'
import type { AuthBundle } from '@/stores/auth-store'

import { createOAuthAuthorization, executeLogout, register } from './api'
import { useOAuthLogin } from './hooks/use-oauth-login'
import { consumeOAuthLoginRedirect } from './lib/oauth-callback-mode'
import {
  captureReferralAttribution,
  clearReferralAttribution,
  getReferralAttribution,
} from './lib/storage'

afterEach(() => {
  clearReferralAttribution()
  vi.restoreAllMocks()
})

test.each([true, false])(
  'starts Telegram OAuth only when configuration is ready: %s',
  async (configured) => {
    vi.spyOn(window, 'localStorage', 'get').mockReturnValue(
      window.sessionStorage
    )
    const post = vi.spyOn(api, 'post').mockImplementation(async (url) => {
      if (url === '/api/oauth/state') {
        return {
          data: {
            success: true,
            data: {
              flow_token: 'telegram-state',
              authorization_url: 'https://oauth.telegram.org/auth?server=pkce',
            },
          },
        }
      }
      if (url === '/api/user/auth/logout') return { data: { success: true } }
      throw new Error(`Unexpected POST ${url}`)
    })
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const error = vi.spyOn(toast, 'error')
    const { result } = renderHook(() =>
      useOAuthLogin(
        { telegram_oauth: true, telegram_oauth_configured: configured },
        '/console/personal'
      )
    )
    await act(() => result.current.handleTelegramLogin())
    if (configured) {
      expect(post.mock.calls.map(([url]) => url)).toEqual([
        '/api/oauth/state',
        '/api/user/auth/logout',
      ])
      expect(post).toHaveBeenCalledWith(
        '/api/oauth/state',
        expect.objectContaining({ provider: 'telegram', intent: 'login' }),
        expect.anything()
      )
      expect(open).toHaveBeenCalledWith(
        'https://oauth.telegram.org/auth?server=pkce',
        '_self'
      )
      expect(consumeOAuthLoginRedirect('telegram-state')).toBe(
        '/console/personal'
      )
    } else {
      expect(post).not.toHaveBeenCalled()
      expect(open).not.toHaveBeenCalled()
      expect(error).toHaveBeenCalledWith(
        'Telegram OAuth is not configured or enabled. Please contact your administrator.'
      )
    }
  }
)

const bundle: AuthBundle = {
  access_token: 'access-token',
  token_type: 'Bearer',
  access_expires_at: 1_900_000_000,
  user: { id: 1, username: 'test-user', role: 1 },
  session: {
    sid: 'session-b',
    current: true,
    login_method: 'password',
    ip: '127.0.0.1',
    user_agent: 'test',
    created_at: 1,
    last_active_at: 1,
    expires_at: 1_900_000_000,
  },
}

function mismatchError() {
  return {
    isAxiosError: true,
    response: {
      status: 409,
      data: { code: 'AUTH_SESSION_MISMATCH' },
    },
  }
}

describe('logout coordination', () => {
  test('returns an unsuccessful response without pretending to sign out', async () => {
    let refreshCount = 0
    const result = await executeLogout({
      getExpectedSID: () => 'session-a',
      request: async () => ({ success: false, message: 'not revoked' }),
      refresh: async () => {
        refreshCount += 1
        return { kind: 'anonymous' }
      },
    })

    expect(result).toEqual({ success: false, message: 'not revoked' })
    expect(refreshCount).toBe(0)
  })

  test('recovers a cookie mismatch and retries with the refreshed SID', async () => {
    let sid = 'session-a'
    const requestedSIDs: Array<string | undefined> = []
    const result = await executeLogout({
      getExpectedSID: () => sid,
      request: async (expectedSID) => {
        requestedSIDs.push(expectedSID)
        if (requestedSIDs.length === 1) throw mismatchError()
        return { success: true, message: '' }
      },
      refresh: async () => {
        sid = bundle.session.sid
        return { kind: 'authenticated', bundle }
      },
    })

    expect(result).toEqual({ success: true, message: '' })
    expect(requestedSIDs).toEqual(['session-a', 'session-b'])
  })

  test('treats a mismatch that refresh confirms anonymous as signed out', async () => {
    const result = await executeLogout({
      getExpectedSID: () => 'session-a',
      request: async () => {
        throw mismatchError()
      },
      refresh: async () => ({ kind: 'anonymous' }),
    })

    expect(result).toEqual({ success: true, message: '' })
  })

  test('preserves the active session when mismatch recovery is temporary', async () => {
    const originalError = mismatchError()
    const transient: RefreshOutcome = {
      kind: 'transient_error',
      error: new Error('offline'),
    }

    await expect(
      executeLogout({
        getExpectedSID: () => 'session-a',
        request: async () => {
          throw originalError
        },
        refresh: async () => transient,
      })
    ).rejects.toBe(originalError)
  })
})

describe('pending registration attribution', () => {
  test('captures code and source together, ignores source-only links and replaces an omitted source', () => {
    captureReferralAttribution('?aff=first&source=%E7%A4%BE%E7%BE%A4')
    expect(getReferralAttribution()).toEqual({
      aff_code: 'first',
      invite_source: '社群',
    })
    captureReferralAttribution('?source=unrelated')
    expect(getReferralAttribution()).toEqual({
      aff_code: 'first',
      invite_source: '社群',
    })
    // Root and sign-up may both see the same explicit link.
    captureReferralAttribution('?aff=latest')
    captureReferralAttribution('?aff=latest')
    expect(getReferralAttribution()).toEqual({
      aff_code: 'latest',
      invite_source: '',
    })
    clearReferralAttribution()
    expect(getReferralAttribution()).toEqual({
      aff_code: '',
      invite_source: '',
    })
  })

  test('supports short query parameters a and s as aliases for aff and source', () => {
    captureReferralAttribution('?a=short-owner&s=%E7%A4%BE%E7%BE%A4')
    expect(getReferralAttribution()).toEqual({
      aff_code: 'short-owner',
      invite_source: '社群',
    })
    captureReferralAttribution('?s=unrelated')
    expect(getReferralAttribution()).toEqual({
      aff_code: 'short-owner',
      invite_source: '社群',
    })
    captureReferralAttribution('?a=')
    expect(getReferralAttribution()).toEqual({
      aff_code: '',
      invite_source: '',
    })
  })

  test.each(['?aff=', '?aff=%20%20'])(
    'an explicit empty code clears both previous fields: %s',
    (search) => {
      captureReferralAttribution('?aff=first&source=old')
      captureReferralAttribution(search)
      expect(getReferralAttribution()).toEqual({
        aff_code: '',
        invite_source: '',
      })
    }
  )

  test.each([
    'bad%00source',
    'bad%0Asource',
    encodeURIComponent('渠'.repeat(65)),
  ])('never carries an invalid source into registration: %s', (source) => {
    captureReferralAttribution(`?aff=owner&source=${source}`)
    expect(getReferralAttribution()).toEqual({
      aff_code: 'owner',
      invite_source: '',
    })
  })

  test('uses the last explicit pair for login OAuth but not binding or verification', async () => {
    const post = vi
      .spyOn(api, 'post')
      .mockResolvedValue({ data: { success: true, data: 'state' } })
    captureReferralAttribution('?aff=old&source=old')
    captureReferralAttribution('?aff=owner&source=%20%E7%A4%BE%E7%BE%A4%20')
    await createOAuthAuthorization('github', 'login')
    expect(post).toHaveBeenLastCalledWith(
      '/api/oauth/state',
      expect.objectContaining({ aff: 'owner', invite_source: '社群' }),
      expect.objectContaining({ skipAuthRefresh: true })
    )
    expect(getReferralAttribution().aff_code).toBe('owner')
    for (const intent of ['bind', 'verify'] as const) {
      await createOAuthAuthorization('github', intent)
      const payload = post.mock.calls.at(-1)?.[1]
      expect(payload).not.toHaveProperty('aff')
      expect(payload).not.toHaveProperty('invite_source')
    }
  })

  test.each([false, true])(
    'registration clears attribution only on success: %s',
    async (success) => {
      captureReferralAttribution('?aff=owner&source=community')
      const post = vi
        .spyOn(api, 'post')
        .mockResolvedValue({ data: { success } })
      await register({
        username: 'invitee',
        password: 'example-password',
        ...getReferralAttribution(),
      })
      expect(post).toHaveBeenCalledWith(
        '/api/user/register',
        expect.objectContaining({
          aff_code: 'owner',
          invite_source: 'community',
        }),
        expect.anything()
      )
      expect(getReferralAttribution()).toEqual(
        success
          ? { aff_code: '', invite_source: '' }
          : { aff_code: 'owner', invite_source: 'community' }
      )
    }
  )

  test('network failure retains the pending pair for retry', async () => {
    captureReferralAttribution('?aff=owner&source=community')
    vi.spyOn(api, 'post').mockRejectedValue(new Error('offline'))
    await expect(
      register({
        username: 'invitee',
        password: 'example-password',
        ...getReferralAttribution(),
      })
    ).rejects.toThrow('offline')
    expect(getReferralAttribution().invite_source).toBe('community')
  })
})
