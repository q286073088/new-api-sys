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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test } from 'vitest'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { DetailsDialog } from '../dialogs/details-dialog'

const queryClients: QueryClient[] = []

function makeLog(other: LogOtherData): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 5,
    content: 'request rejected',
    username: 'user',
    token_name: 'token',
    model_name: 'gpt-test',
    quota: 0,
    prompt_tokens: 0,
    completion_tokens: 0,
    use_time: 0,
    is_stream: false,
    channel: 1,
    channel_name: 'channel',
    token_id: 1,
    group: 'default',
    ip: '',
    other: JSON.stringify(other),
    request_id: 'req-1',
    upstream_request_id: '',
  }
}

function renderDetails(
  isAdmin: boolean,
  other: LogOtherData = {
    admin_info: { reject_reason: 'blocked by channel policy' },
  },
  overrides: Partial<UsageLog> = {}
): void {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const freshAt = Date.now() + 60_000
  queryClient.setQueryData(['status'], {}, { updatedAt: freshAt })
  queryClients.push(queryClient)

  render(
    <QueryClientProvider client={queryClient}>
      <DetailsDialog
        log={{ ...makeLog(other), ...overrides }}
        isAdmin={isAdmin}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

afterEach(() => {
  for (const queryClient of queryClients) {
    queryClient.clear()
  }
  queryClients.length = 0
})

describe('usage log reject reason', () => {
  test('shows the nested admin reject reason to admins', () => {
    renderDetails(true)

    expect(screen.getByText('Reject Reason')).toBeInTheDocument()
    expect(screen.getByText('blocked by channel policy')).toBeInTheDocument()
  })

  test('hides the nested admin reject reason from non-admin users', () => {
    renderDetails(false)

    expect(screen.queryByText('Reject Reason')).toBeNull()
    expect(screen.queryByText('blocked by channel policy')).toBeNull()
  })
})

const canceledStream: LogOtherData = {
  stream_status: { status: 'error', end_reason: 'client_gone' },
  admin_info: {
    request_diagnostics: {
      client_context_error: 'context canceled',
      request_body_read: {
        started_at: '2026-11-20 19:44:42.998',
        finished_at: '2026-11-20 19:44:56.331',
        first_data_at: '2026-11-20 19:44:52.998',
        last_data_at: '2026-11-20 19:44:52.998',
        bytes_read: 5072004,
        read_calls: 2,
        elapsed_ms: 13333,
        read_ms: 13333,
        first_data_wait_ms: 10000,
        max_read_wait: {
          started_at: '2026-11-20 19:44:42.998',
          finished_at: '2026-11-20 19:44:52.998',
          duration_ms: 10000,
          after_bytes: 0,
          bytes_read: 5072004,
          result: 'data',
        },
        max_read_wait_after_first_data: {
          started_at: '2026-11-20 19:44:52.998',
          finished_at: '2026-11-20 19:44:56.331',
          duration_ms: 3333,
          after_bytes: 5072004,
          bytes_read: 0,
          result: 'eof',
        },
      },
      downstream_read_error_at: '2026-09-20T02:04:50.502152115Z',
      cloudflare_ray: 'ray-fixture-SJC',
      client_user_agent: 'ExampleClient/1.0',
      upstream_request_id: 'upstream-trace-123',
      upstream_status: 200,
      headers_elapsed_ms: 1250,
      last_upstream_activity_ms: 30000,
      received_events: 0,
      downstream_written_bytes: 0,
      relay_timeout_seconds: 0,
      ping_enabled: false,
    },
  },
}

describe('administrator request diagnostics', () => {
  test('copies a self-contained administrator diagnostic bundle', async () => {
    const user = userEvent.setup()
    renderDetails(true, canceledStream)
    await user.click(screen.getByRole('button', { name: '复制完整诊断' }))
    const report = JSON.parse(await navigator.clipboard.readText())
    expect(report.log_id).toBeDefined()
    expect(report.diagnostics.downstream_read_error_at).toBe(
      '2026-09-20 10:04:50.502'
    )
    expect(report.timezone).toBe('Asia/Shanghai (UTC+08:00)')
    expect(report.log_created_at).not.toMatch(/Z$/)
    expect(report.stream_status.end_reason).toBe('client_gone')
    expect(report.diagnostics.upstream_request_id).toBe('upstream-trace-123')
    expect(report.diagnostics.cloudflare_ray).toBe('ray-fixture-SJC')
    expect(report.diagnostics.request_body_read).toEqual(
      canceledStream.admin_info?.request_diagnostics?.request_body_read
    )
  })

  test('shows cancellation evidence, zero traffic and an unlimited timeout to admins', () => {
    renderDetails(true, canceledStream)
    expect(screen.getByText('2026-09-20 10:04:50.502')).toBeInTheDocument()
    expect(screen.getByText('Request diagnostics')).toBeInTheDocument()
    expect(screen.getByText('ExampleClient/1.0')).toBeInTheDocument()
    expect(screen.getByText('upstream-trace-123')).toBeInTheDocument()
    expect(screen.getByText('1250 ms')).toBeInTheDocument()
    expect(screen.getByText('30000 ms')).toBeInTheDocument()
    expect(
      screen.getByText('First request body data read at').nextElementSibling
    ).toHaveTextContent('2026-11-20 19:44:52.998')
    expect(
      screen.getByText('Last request body data read at').nextElementSibling
    ).toHaveTextContent('2026-11-20 19:44:52.998')
    expect(
      screen.getByText('Total request body read wait').nextElementSibling
    ).toHaveTextContent('13333 ms')
    expect(
      screen.getByText('Longest request body read wait').nextElementSibling
    ).toHaveTextContent('10,000 ms')
    expect(
      screen.getByText('Longest read wait after first body data')
        .nextElementSibling
    ).toHaveTextContent('3,333 ms')
    expect(
      screen.getAllByText('Bytes before read wait')[0].nextElementSibling
    ).toHaveTextContent('0')
    expect(
      screen.getAllByText('Read result')[1].nextElementSibling
    ).toHaveTextContent('eof')
    expect(
      screen.getByText('Upstream events received').nextElementSibling
    ).toHaveTextContent('0')
    expect(
      screen.getByText('Bytes sent to client').nextElementSibling
    ).toHaveTextContent('0')
    expect(
      screen.getByText('Total upstream timeout').nextElementSibling
    ).toHaveTextContent('Unlimited')
  })

  test('hides administrator connection details from users even if present in the supplied data', () => {
    renderDetails(false, canceledStream)
    expect(
      screen.queryByRole('button', { name: '复制完整诊断' })
    ).not.toBeInTheDocument()
    expect(screen.queryByText('Request diagnostics')).not.toBeInTheDocument()
    expect(screen.queryByText('upstream-trace-123')).not.toBeInTheDocument()
    expect(screen.queryByText('ExampleClient/1.0')).not.toBeInTheDocument()
    expect(screen.queryByText('ray-fixture-SJC')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Longest request body read wait')
    ).not.toBeInTheDocument()
    expect(
      screen.queryByText('2026-11-20 19:44:52.998')
    ).not.toBeInTheDocument()
  })

  test('identifies a gateway write timeout without treating it as manual cancellation', () => {
    renderDetails(true, {
      ...canceledStream,
      admin_info: {
        request_diagnostics: {
          ...canceledStream.admin_info?.request_diagnostics,
          downstream_write_error_kind: 'timeout',
          downstream_write_error: 'i/o timeout',
        },
      },
    })
    expect(
      screen.getByText(
        'The gateway socket write timed out. This does not establish that the user canceled the request.'
      )
    ).toBeInTheDocument()
    expect(screen.getByText('ray-fixture-SJC')).toBeInTheDocument()
    expect(screen.getByText('i/o timeout')).toBeInTheDocument()
  })

  test('keeps older logs readable when no diagnostics were recorded', () => {
    renderDetails(true)
    expect(screen.queryByText('Request diagnostics')).not.toBeInTheDocument()
    expect(screen.getByText('blocked by channel policy')).toBeInTheDocument()
  })
})

describe('channel test answers in administrator logs', () => {
  const channelTest = {
    prompt: 'Compute 17 × 23.\nExplain briefly.',
    output: '391.\n<script>alert("not executable")</script>',
  }

  test('shows and copies the answer as plain text', async () => {
    const user = userEvent.setup()
    renderDetails(true, { admin_info: { channel_test: channelTest } })
    const region = screen.getByRole('region', { name: 'Channel test result' })
    expect(region).toHaveTextContent('Compute 17 × 23.')
    expect(region).toHaveTextContent(channelTest.output.replace('\n', ' '))
    expect(region.querySelector('script')).toBeNull()
    await user.click(
      within(region).getAllByRole('button', { name: 'Copy to clipboard' })[1]
    )
    expect(await navigator.clipboard.readText()).toBe(channelTest.output)
  })

  test('hides test questions and answers from non-admin users', () => {
    renderDetails(false, { admin_info: { channel_test: channelTest } })
    expect(
      screen.queryByRole('region', { name: 'Channel test result' })
    ).toBeNull()
    expect(screen.queryByText('Model response')).toBeNull()
  })

  test('explains when a test returned no text', () => {
    renderDetails(true, {
      admin_info: { channel_test: { ...channelTest, output: '' } },
    })
    expect(screen.getByText('No text response was returned.')).toBeVisible()
  })

  test('marks truncated answers', () => {
    renderDetails(true, {
      admin_info: { channel_test: { ...channelTest, output_truncated: true } },
    })
    expect(
      screen.getByText('Only the first 32 KiB of the response is stored.')
    ).toBeVisible()
  })

  test('keeps ordinary logs without a channel test section', () => {
    renderDetails(true)
    expect(
      screen.queryByRole('region', { name: 'Channel test result' })
    ).toBeNull()
  })
})

describe('historical administrator log details', () => {
  test.each([true, false])(
    'given a historical error, only admins see the private error (isAdmin=%s)',
    (isAdmin) => {
      renderDetails(isAdmin, {
        admin_info: { upstream_error: 'provider rejected upstream-private' },
      })

      expect(screen.getByText('request rejected')).toBeVisible()
      expect(
        screen.queryByText('provider rejected upstream-private') !== null
      ).toBe(isAdmin)
      expect(screen.queryByText('Upstream Error') !== null).toBe(isAdmin)
    }
  )

  test.each([true, false])(
    'given a historical refund, keeps the public reason and restricts its detail (isAdmin=%s)',
    (isAdmin) => {
      renderDetails(
        isAdmin,
        {
          reason: 'Task failed',
          admin_info: { reason_detail: 'provider rejected refund-private' },
        },
        { type: 6 }
      )

      expect(screen.getByText('Task failed')).toBeVisible()
      expect(
        screen.queryByText('provider rejected refund-private') !== null
      ).toBe(isAdmin)
      expect(screen.queryByText('Reason Detail') !== null).toBe(isAdmin)
    }
  )

  test.each([true, false])(
    'given only a private refund detail, opens refund details for admins (isAdmin=%s)',
    (isAdmin) => {
      renderDetails(
        isAdmin,
        {
          admin_info: {
            reason_detail: 'private refund without public metadata',
          },
        },
        { type: 6 }
      )

      expect(screen.queryByText('Refund Details') !== null).toBe(isAdmin)
      expect(
        screen.queryByText('private refund without public metadata') !== null
      ).toBe(isAdmin)
    }
  )

  test.each([true, false])(
    'given a historical mapping, restricts the upstream model to admins (isAdmin=%s)',
    (isAdmin) => {
      renderDetails(isAdmin, {
        is_model_mapped: true,
        admin_info: { upstream_model_name: 'private-upstream-model' },
      })

      expect(screen.queryByText('private-upstream-model') !== null).toBe(
        isAdmin
      )
      expect(screen.queryByText('Model Mapping') !== null).toBe(isAdmin)
    }
  )

  test.each([true, false])(
    'given both model formats, keeps the public mapping first (isAdmin=%s)',
    (isAdmin) => {
      renderDetails(isAdmin, {
        is_model_mapped: true,
        upstream_model_name: 'public-upstream-model',
        admin_info: { upstream_model_name: 'older-private-model' },
      })

      expect(screen.getByText('public-upstream-model')).toBeVisible()
      expect(screen.queryByText('older-private-model')).toBeNull()
    }
  )

  test('given an empty public model, falls back to the historical model for admins', () => {
    renderDetails(true, {
      is_model_mapped: true,
      upstream_model_name: '',
      admin_info: { upstream_model_name: 'historical-model' },
    })

    expect(screen.getByText('historical-model')).toBeVisible()
  })

  test('given duplicate or empty private details, keeps the public information without duplicate sections', () => {
    renderDetails(
      true,
      {
        reason: 'public refund reason',
        admin_info: {
          upstream_error: 'request rejected',
          reason_detail: 'public refund reason',
          upstream_model_name: '',
        },
      },
      { type: 6 }
    )

    expect(screen.getAllByText('request rejected')).toHaveLength(1)
    expect(screen.getAllByText('public refund reason')).toHaveLength(1)
    expect(screen.queryByText('Upstream Error')).toBeNull()
    expect(screen.queryByText('Reason Detail')).toBeNull()
    expect(screen.queryByText('Model Mapping')).toBeNull()
  })
})
