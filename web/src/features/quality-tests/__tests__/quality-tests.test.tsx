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
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, expect, test, vi } from 'vitest'

import { useSidebarData } from '@/hooks/use-sidebar-data'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import type {
  QualityResult,
  QualitySource,
  QualityTest,
  QualityTokenOption,
} from '../api'
import { QualityTaskForm } from '../forms'
import { QualityTestSettings, QualityTestsPage } from '../index'

const options: QualityTokenOption[] = [
  {
    id: 9,
    name: 'Administrator',
    key: 'masked',
    groups: [
      {
        name: 'codex',
        models: ['gpt-5.6-sol', 'judge-arithmetic', 'judge-language'],
      },
      { name: 'discount', models: ['deepseek-v4-flash', 'judge-discount'] },
    ],
  },
  {
    id: 10,
    name: 'Alternate',
    key: 'other-masked',
    groups: [{ name: 'codex', models: ['gpt-5.6-sol', 'judge-alternate'] }],
  },
]
const task: QualityTest = {
  id: 1,
  token_id: 9,
  model: 'gpt-5.6-sol',
  group: 'codex',
  endpoint: 'responses',
  name: 'Arithmetic',
  prompt: '6*7?',
  expected_answer: '42',
  judge_model: 'judge-arithmetic',
  judge_instructions: 'Check arithmetic equivalence',
  interval_minutes: 30,
  enabled: false,
  public: true,
  next_run_at: 0,
  requested_at: 0,
  latest_status: 'passed',
  latest_at: 100,
}
const clients: QueryClient[] = []
function client() {
  const value = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(value)
  return value
}
afterEach(() => {
  for (const item of clients) item.clear()
  clients.length = 0
  useAuthStore.getState().auth.reset()
  vi.useRealTimers()
})

test('editing preserves interval and switches and submits the selected local key reference', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const close = vi.fn()
  render(
    <QueryClientProvider client={client()}>
      <QualityTaskForm task={task} options={options} onClose={close} />
    </QueryClientProvider>
  )
  expect(screen.getByLabelText('Judge model')).toHaveValue('judge-arithmetic')
  expect(screen.getByLabelText('Judge instructions')).toHaveValue(
    'Check arithmetic equivalence'
  )
  expect(screen.getByLabelText('Test interval (minutes)')).toHaveValue(30)
  expect(
    screen.getByRole('switch', { name: 'Enable scheduled tests' })
  ).not.toBeChecked()
  expect(
    screen.getByRole('switch', { name: 'Show results to signed-in users' })
  ).toBeChecked()
  fireEvent.change(screen.getByLabelText('Group'), {
    target: { value: 'discount' },
  })
  expect(screen.getByLabelText('Model')).toHaveValue('')
  expect(screen.getByLabelText('Judge model')).toHaveValue('')
  expect(
    within(screen.getByLabelText('Judge model')).queryByRole('option', {
      name: 'judge-arithmetic',
    })
  ).toBeNull()
  fireEvent.change(screen.getByLabelText('Judge model'), {
    target: { value: 'judge-discount' },
  })
  fireEvent.change(screen.getByLabelText('Model'), {
    target: { value: 'deepseek-v4-flash' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  expect(put.mock.calls[0][1]).toMatchObject({
    token_id: 9,
    group: 'discount',
    model: 'deepseek-v4-flash',
    judge_model: 'judge-discount',
    judge_instructions: 'Check arithmetic equivalence',
    interval_minutes: 30,
    enabled: false,
    public: true,
  })
  expect(JSON.stringify(put.mock.calls[0][1])).not.toContain('masked')
  expect(close).toHaveBeenCalledOnce()
})

test('enabling a paused test reports that its first run starts now', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const success = vi.spyOn(toast, 'success')
  render(
    <QueryClientProvider client={client()}>
      <QualityTaskForm task={task} options={options} onClose={vi.fn()} />
    </QueryClientProvider>
  )
  fireEvent.click(
    screen.getByRole('switch', { name: 'Enable scheduled tests' })
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(success).toHaveBeenCalledWith(
      'Quality test saved; the first run starts now'
    )
  )
  put.mockRestore()
  success.mockRestore()
})

test('new tasks save independent judge choices using the task target', async () => {
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        model: 'judge-arithmetic',
        instructions: 'Global comparison default',
      },
    },
  })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  const queryClient = client()
  const close = vi.fn()
  const view = render(
    <QueryClientProvider client={queryClient}>
      <QualityTaskForm options={options} onClose={close} />
    </QueryClientProvider>
  )
  await screen.findByLabelText('Judge instructions')
  expect(screen.getByLabelText('Judge instructions')).toHaveValue(
    'Global comparison default'
  )
  expect(screen.getByLabelText('Judge model')).toHaveValue('')
  fireEvent.change(screen.getByLabelText('Name'), {
    target: { value: 'Arithmetic' },
  })
  fireEvent.change(screen.getByLabelText('Administrator API key'), {
    target: { value: '9' },
  })
  fireEvent.change(screen.getByLabelText('Group'), {
    target: { value: 'codex' },
  })
  fireEvent.change(screen.getByLabelText('Model'), {
    target: { value: 'gpt-5.6-sol' },
  })
  fireEvent.change(screen.getByLabelText('API format'), {
    target: { value: 'responses' },
  })
  fireEvent.change(screen.getByLabelText('Test question'), {
    target: { value: '6*7?' },
  })
  fireEvent.change(screen.getByLabelText('Reference answer'), {
    target: { value: '42' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(screen.getByLabelText('Judge model')).toHaveAttribute(
      'aria-invalid',
      'true'
    )
  )
  expect(post).not.toHaveBeenCalled()
  fireEvent.change(screen.getByLabelText('Judge model'), {
    target: { value: 'judge-arithmetic' },
  })
  fireEvent.change(screen.getByLabelText('Judge instructions'), {
    target: { value: '  ' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(screen.getByLabelText('Judge instructions')).toHaveAttribute(
      'aria-invalid',
      'true'
    )
  )
  expect(
    screen.getByText(
      'Provide a judge model and instructions (up to 20000 bytes)'
    )
  ).toBeVisible()
  expect(post).not.toHaveBeenCalled()
  fireEvent.change(screen.getByLabelText('Judge instructions'), {
    target: { value: 'Check arithmetic equivalence' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(post).toHaveBeenLastCalledWith(
    '/api/quality-tests',
    expect.objectContaining({
      token_id: 9,
      group: 'codex',
      endpoint: 'responses',
      model: 'gpt-5.6-sol',
      judge_model: 'judge-arithmetic',
      judge_instructions: 'Check arithmetic equivalence',
    })
  )
  view.rerender(
    <QueryClientProvider client={queryClient}>
      <QualityTaskForm key='language' options={options} onClose={close} />
    </QueryClientProvider>
  )
  await screen.findByLabelText('Judge instructions')
  fireEvent.change(screen.getByLabelText('Name'), {
    target: { value: 'Language' },
  })
  fireEvent.change(screen.getByLabelText('Administrator API key'), {
    target: { value: '9' },
  })
  fireEvent.change(screen.getByLabelText('Group'), {
    target: { value: 'codex' },
  })
  fireEvent.change(screen.getByLabelText('Model'), {
    target: { value: 'gpt-5.6-sol' },
  })
  fireEvent.change(screen.getByLabelText('Judge model'), {
    target: { value: 'judge-language' },
  })
  fireEvent.change(screen.getByLabelText('Judge instructions'), {
    target: { value: 'Accept equivalent translations' },
  })
  fireEvent.change(screen.getByLabelText('Test question'), {
    target: { value: 'Translate hello' },
  })
  fireEvent.change(screen.getByLabelText('Reference answer'), {
    target: { value: 'bonjour' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(close).toHaveBeenCalledTimes(2))
  expect(post).toHaveBeenLastCalledWith(
    '/api/quality-tests',
    expect.objectContaining({
      token_id: 9,
      group: 'codex',
      endpoint: 'chat',
      model: 'gpt-5.6-sol',
      judge_model: 'judge-language',
      judge_instructions: 'Accept equivalent translations',
    })
  )
  expect(
    get.mock.calls.every(([url]) => url === '/api/quality-tests/judge')
  ).toBe(true)
})

test('changing the task API key clears the group and both model choices', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client()}>
      <QualityTaskForm task={task} options={options} onClose={vi.fn()} />
    </QueryClientProvider>
  )
  await user.selectOptions(screen.getByLabelText('Model'), 'judge-language')
  expect(screen.getByLabelText('Judge model')).toHaveValue('judge-arithmetic')
  await user.selectOptions(screen.getByLabelText('Administrator API key'), '10')
  expect(screen.getByLabelText('Group')).toHaveValue('')
  expect(screen.getByLabelText('Model')).toHaveValue('')
  expect(screen.getByLabelText('Judge model')).toHaveValue('')
  expect(screen.getByLabelText('Judge instructions')).toHaveValue(
    'Check arithmetic equivalence'
  )
  await user.selectOptions(screen.getByLabelText('Group'), 'codex')
  expect(
    within(screen.getByLabelText('Judge model'))
      .getAllByRole('option')
      .map((option) => option.textContent)
  ).toEqual(['Select a model', 'gpt-5.6-sol', 'judge-alternate'])
  await user.selectOptions(screen.getByLabelText('Model'), 'gpt-5.6-sol')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(screen.getByLabelText('Judge model')).toHaveAttribute(
      'aria-invalid',
      'true'
    )
  )
  expect(put).not.toHaveBeenCalled()
})

test.each([
  {
    name: 'omitted legacy fields',
    fields: { judge_model: undefined, judge_instructions: undefined },
    model: 'judge-arithmetic',
    expected: 'judge-arithmetic',
  },
  {
    name: 'empty legacy fields with unauthorized global model',
    fields: { judge_model: '', judge_instructions: '' },
    model: 'judge-alternate',
    expected: '',
  },
])(
  'editing $name preloads global instructions and only an authorized model',
  async ({ fields, model, expected }) => {
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          ...task,
          model,
          instructions: 'Legacy comparison instructions',
        },
      },
    })
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    render(
      <QueryClientProvider client={client()}>
        <QualityTaskForm
          task={{ ...task, ...fields }}
          options={options}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    )
    expect(await screen.findByLabelText('Judge instructions')).toHaveValue(
      'Legacy comparison instructions'
    )
    expect(screen.getByLabelText('Judge model')).toHaveValue(expected)
    expect(get).toHaveBeenCalledWith(
      '/api/quality-tests/judge',
      expect.anything()
    )
    if (!expected) {
      fireEvent.click(screen.getByRole('button', { name: 'Save' }))
      await waitFor(() =>
        expect(screen.getByLabelText('Judge model')).toHaveAttribute(
          'aria-invalid',
          'true'
        )
      )
      expect(put).not.toHaveBeenCalled()
      fireEvent.change(screen.getByLabelText('Judge model'), {
        target: { value: 'judge-language' },
      })
    }
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(put).toHaveBeenCalledOnce())
    expect(put).toHaveBeenCalledWith(
      '/api/quality-tests/1',
      expect.objectContaining({
        judge_model: expected || 'judge-language',
        judge_instructions: 'Legacy comparison instructions',
      })
    )
  }
)

test.each([
  { mode: 'empty defaults', legacy: false },
  { mode: 'unavailable defaults', legacy: false },
  { mode: 'empty defaults', legacy: true },
  { mode: 'unavailable defaults', legacy: true },
])(
  'tasks use the existing English criteria with $mode (legacy: $legacy)',
  async ({ mode, legacy }) => {
    const get = vi.spyOn(api, 'get')
    if (mode === 'empty defaults') {
      get.mockResolvedValue({
        data: { success: true, data: { instructions: '  ' } },
      })
    } else {
      get.mockRejectedValue(new Error('Global judge unavailable'))
    }
    render(
      <QueryClientProvider client={client()}>
        <QualityTaskForm
          task={
            legacy
              ? { ...task, judge_model: '', judge_instructions: '' }
              : undefined
          }
          options={options}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    )
    expect(await screen.findByLabelText('Judge instructions')).toHaveValue(
      'Compare the answer with the reference answer in the context of the question. Accept semantically equivalent correct answers. Explain the decision briefly.'
    )
    expect(screen.getByLabelText('Judge model')).toHaveValue('')
  }
)

test('configured tasks save their own judge while the global judge is unavailable', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockRejectedValue(new Error('Global judge unavailable'))
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={client()}>
      <QualityTaskForm task={task} options={options} onClose={vi.fn()} />
    </QueryClientProvider>
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  expect(put).toHaveBeenCalledWith(
    '/api/quality-tests/1',
    expect.objectContaining({
      judge_model: 'judge-arithmetic',
      judge_instructions: 'Check arithmetic equivalence',
    })
  )
  expect(get).not.toHaveBeenCalled()
})

test.each(['judge_model', 'judge_instructions'] as const)(
  'an incomplete task judge requires %s without reading global defaults',
  async (field) => {
    const get = vi
      .spyOn(api, 'get')
      .mockRejectedValue(new Error('Global judge unavailable'))
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    render(
      <QueryClientProvider client={client()}>
        <QualityTaskForm
          task={{ ...task, [field]: '' }}
          options={options}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    const label = field === 'judge_model' ? 'Judge model' : 'Judge instructions'
    await waitFor(() =>
      expect(screen.getByLabelText(label)).toHaveAttribute(
        'aria-invalid',
        'true'
      )
    )
    expect(get).not.toHaveBeenCalled()
    expect(put).not.toHaveBeenCalled()
  }
)

test.each([
  [
    'model',
    '判'.repeat(86),
    'Check the answer',
    'Judge model',
    'Judge model must not exceed 255 bytes',
  ],
  [
    'instructions',
    'judge-arithmetic',
    '准'.repeat(6667),
    'Judge instructions',
    'Provide a judge model and instructions (up to 20000 bytes)',
  ],
])(
  'judge %s exceeding its UTF-8 byte limit cannot be saved',
  async (_, model, instructions, label, message) => {
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    render(
      <QueryClientProvider client={client()}>
        <QualityTaskForm
          task={{
            ...task,
            judge_model: model,
            judge_instructions: instructions,
          }}
          options={[
            {
              ...options[0],
              groups: [{ name: 'codex', models: ['gpt-5.6-sol', model] }],
            },
          ]}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByText(message)).toBeVisible()
    expect(screen.getByLabelText(label)).toHaveAttribute('aria-invalid', 'true')
    expect(put).not.toHaveBeenCalled()
  }
)

test('judge values at both UTF-8 byte limits save successfully', async () => {
  const model = '判'.repeat(85)
  const instructions = `${'准'.repeat(6666)}ab`
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={client()}>
      <QualityTaskForm
        task={{ ...task, judge_model: model, judge_instructions: instructions }}
        options={[
          {
            ...options[0],
            groups: [{ name: 'codex', models: ['gpt-5.6-sol', model] }],
          },
        ]}
        onClose={vi.fn()}
      />
    </QueryClientProvider>
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  expect(put).toHaveBeenCalledWith(
    '/api/quality-tests/1',
    expect.objectContaining({
      judge_model: model,
      judge_instructions: instructions,
    })
  )
})

test('an unauthorized saved judge requires selecting an available model', async () => {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={client()}>
      <QualityTaskForm
        task={{ ...task, judge_model: 'judge-alternate' }}
        options={options}
        onClose={vi.fn()}
      />
    </QueryClientProvider>
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(screen.getByLabelText('Judge model')).toHaveAttribute(
      'aria-invalid',
      'true'
    )
  )
  expect(put).not.toHaveBeenCalled()
  fireEvent.change(screen.getByLabelText('Judge model'), {
    target: { value: 'judge-arithmetic' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
})

test('public board displays real counts, separate latest status, slot history and safe text answers', async () => {
  const start = Math.floor(Date.now() / 1000) - 86400
  const slots = Array.from({ length: 48 }, (_, i) => ({
    start: start + i * 1800,
    status: i === 47 ? 'failed' : 'passed',
    count: 1,
  }))
  const result = {
    id: 7,
    test_id: 1,
    name: 'Arithmetic',
    model: 'gpt-5.6-sol',
    group: 'codex',
    prompt: '6*7?',
    expected_answer: '42',
    answer: '<script>alert(1)</script>',
    status: 'passed',
    reason: 'Equivalent',
    failure_stage: '',
    request_id: '',
    judge_request_id: '',
    duration_ms: 500,
    started_at: start,
    finished_at: start + 1,
  }
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/quality-test-results/source') {
      return {
        data: { success: true, data: { remote_url: '', share_enabled: false } },
      }
    }
    if (url === '/api/quality-test-results') {
      return { data: { success: true, data: [task] } }
    }
    if (url === '/api/quality-test-results/summary') {
      return {
        data: {
          success: true,
          data: {
            counts: { passed: 3, pending: 1, failed: 2, running: 0 },
            next_run_at: 0,
            timeline: { 1: slots },
            timeline_start: start,
            server_time: start + 86400,
          },
        },
      }
    }
    if (url === '/api/quality-test-results/results') {
      return {
        data: {
          success: true,
          data: { items: [result], total: 21, page: 1, page_size: 20 },
        },
      }
    }
    throw new Error(`Unexpected ${url}`)
  })
  render(
    <QueryClientProvider client={client()}>
      <QualityTestsPage />
    </QueryClientProvider>
  )
  expect(await screen.findByText('75.0%')).toBeVisible()
  expect(screen.queryByText('Shared judge configuration')).toBeNull()
  const timeline = screen.getByLabelText('48-hour test timeline')
  expect(timeline.querySelectorAll('button')).toHaveLength(48)
  fireEvent.click(screen.getByRole('button', { name: 'View result' }))
  expect(await screen.findByText('<script>alert(1)</script>')).toBeVisible()
  expect(document.querySelector('script')).toBeNull()
  fireEvent.keyDown(document, { key: 'Escape' })
  fireEvent.click(timeline.querySelectorAll('button')[47])
  await waitFor(() =>
    expect(
      get.mock.calls.some(
        ([url, config]) =>
          url.endsWith('/results') &&
          config?.params?.test_id === '1' &&
          config.params.from === slots[47].start
      )
    ).toBe(true)
  )
})

test('administrator overrides a judge failure and can restore the automatic result', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  const judgeFailed: QualityResult = {
    id: 8,
    test_id: 1,
    name: 'Arithmetic',
    model: 'gpt-5.6-sol',
    group: 'codex',
    prompt: '6*7?',
    expected_answer: '42',
    answer: 'forty-two',
    status: 'pending',
    verdict: '',
    reason: '',
    failure_stage: 'judge',
    error: 'Invalid judge response: expected a JSON object',
    request_id: '',
    judge_request_id: '',
    duration_ms: 500,
    started_at: 100,
    finished_at: 101,
    auto_status: '',
    review_note: '',
    reviewed_by: 0,
    reviewed_at: 0,
  }
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const data: Record<string, unknown> = {
      '/api/quality-tests/source': { remote_url: '', share_enabled: false },
      '/api/quality-tests': [task],
      '/api/quality-tests/options': options,
      '/api/quality-tests/judge': { ...task, instructions: 'Compare' },
      '/api/quality-tests/summary': {
        counts: { passed: 0, pending: 1, failed: 0, running: 0 },
        next_run_at: 0,
        timeline: { 1: [{ start: 100, status: 'pending', count: 1 }] },
        timeline_start: 0,
        server_time: 0,
      },
      '/api/quality-tests/results': {
        items: [judgeFailed],
        total: 1,
        page: 1,
        page_size: 20,
      },
    }
    if (!(url in data)) throw new Error(`Unexpected ${url}`)
    return { data: { success: true, data: data[url] } }
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const remove = vi
    .spyOn(api, 'delete')
    .mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={client()}>
      <QualityTestSettings />
    </QueryClientProvider>
  )
  const viewResult = await screen.findByRole('button', { name: 'View result' })
  expect(
    within(screen.getByRole('table'))
      .getByText('Pending verification')
      .querySelector('span')
  ).toHaveClass('bg-amber-500')
  expect(
    within(screen.getByLabelText('48-hour test timeline')).getByRole('button', {
      name: /Pending verification/,
    })
  ).toHaveClass('bg-amber-500')
  fireEvent.click(viewResult)
  const review = await screen.findByRole('region', { name: 'Manual review' })
  expect(
    screen.queryByRole('button', { name: 'Restore automatic result' })
  ).toBeNull()
  expect(
    within(screen.getByLabelText('Reviewed status')).getByRole('option', {
      name: 'Not passed',
    })
  ).toHaveValue('rejected')
  fireEvent.change(screen.getByLabelText('Reviewed status'), {
    target: { value: 'rejected' },
  })
  fireEvent.change(screen.getByLabelText('Review note'), {
    target: { value: 'Answer is incorrect after manual verification' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save review' }))
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  expect(put).toHaveBeenCalledWith('/api/quality-tests/results/8/review', {
    status: 'rejected',
    note: 'Answer is incorrect after manual verification',
  })
  expect(
    await screen.findByText(/Manually reviewed · Automatic result/)
  ).toHaveTextContent('Pending verification')
  expect(
    within(screen.getByRole('dialog'))
      .getByText('Not passed', { selector: '[data-slot="badge"]' })
      .querySelector('span')
  ).toHaveClass('bg-rose-500')
  expect(review).not.toBeInTheDocument()
  fireEvent.click(
    await screen.findByRole('button', { name: 'Restore automatic result' })
  )
  await waitFor(() =>
    expect(remove).toHaveBeenCalledWith(
      '/api/quality-tests/results/8/review',
      undefined
    )
  )
  await waitFor(() =>
    expect(screen.queryByText(/Manually reviewed/)).toBeNull()
  )
  expect(
    within(screen.getByRole('dialog'))
      .getByText('Pending verification', { selector: '[data-slot="badge"]' })
      .querySelector('span')
  ).toHaveClass('bg-amber-500')
  vi.restoreAllMocks()
})

test('public viewers see that a result was reviewed but get no review controls', async () => {
  const reviewed = {
    id: 9,
    test_id: 1,
    name: 'Arithmetic',
    model: 'gpt-5.6-sol',
    group: 'codex',
    prompt: '6*7?',
    expected_answer: '42',
    answer: 'forty-two',
    status: 'rejected',
    auto_status: 'pending',
    reviewed_at: 200,
    reason: '',
    failure_stage: '',
    duration_ms: 500,
    started_at: 100,
    finished_at: 101,
  }
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const data: Record<string, unknown> = {
      '/api/quality-test-results/source': {
        remote_url: '',
        share_enabled: false,
      },
      '/api/quality-test-results': [task],
      '/api/quality-test-results/summary': {
        counts: { passed: 0, rejected: 1, pending: 0, failed: 0, running: 0 },
        next_run_at: 0,
        timeline: { 1: [{ start: 100, status: 'rejected', count: 1 }] },
        timeline_start: 0,
        server_time: 0,
      },
      '/api/quality-test-results/results': {
        items: [reviewed],
        total: 1,
        page: 1,
        page_size: 20,
      },
    }
    if (!(url in data)) throw new Error(`Unexpected ${url}`)
    return { data: { success: true, data: data[url] } }
  })
  render(
    <QueryClientProvider client={client()}>
      <QualityTestsPage />
    </QueryClientProvider>
  )
  await screen.findByRole('button', { name: 'View result' })
  expect(screen.getByText('0.0%')).toBeVisible()
  expect(
    within(screen.getByRole('table'))
      .getByText('Not passed')
      .querySelector('span')
  ).toHaveClass('bg-rose-500')
  expect(
    within(screen.getByLabelText('48-hour test timeline')).getByRole('button', {
      name: /Not passed/,
    })
  ).toHaveClass('bg-rose-500')
  fireEvent.change(screen.getByLabelText('Status'), {
    target: { value: 'rejected' },
  })
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      '/api/quality-test-results/results',
      expect.objectContaining({
        params: expect.objectContaining({ status: 'rejected' }),
      })
    )
  )
  fireEvent.click(await screen.findByRole('button', { name: 'View result' }))
  expect(
    await screen.findByText(/Manually reviewed · Automatic result/)
  ).toHaveTextContent('Pending verification')
  expect(screen.queryByRole('region', { name: 'Manual review' })).toBeNull()
  vi.restoreAllMocks()
})

const remoteUrl = 'https://quality.example.com'
const remoteResult: QualityResult = {
  id: 17,
  test_id: 1,
  name: 'Remote history record',
  model: task.model,
  group: task.group,
  prompt: task.prompt,
  expected_answer: '42',
  answer: 'forty-two',
  status: 'passed',
  verdict: 'passed',
  reason: 'Equivalent',
  failure_stage: '',
  started_at: 1_790_000_000,
  finished_at: 1_790_000_001,
  duration_ms: 500,
  auto_status: 'pending',
  reviewed_at: 1_790_000_002,
}

test.each([
  ['ftp://quality.example.com', 'Enter a valid HTTP or HTTPS URL'],
  [
    'https://admin:password@quality.example.com?view=all#results',
    'Provide an HTTP or HTTPS source address without credentials, query or fragment',
  ],
])(
  'invalid source address %s is rejected before saving',
  async (address, message) => {
    useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
    const { put } = mirrorApi({ remote_url: '', share_enabled: false })
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={client()}>
        <QualityTestSettings />
      </QueryClientProvider>
    )
    await user.click(await screen.findByRole('button', { name: 'Remote read' }))
    expect(screen.getByRole('button', { name: 'Remote read' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
    fireEvent.change(screen.getByLabelText('Remote site address'), {
      target: { value: address },
    })
    await user.click(
      screen.getByRole('button', { name: 'Save source settings' })
    )
    expect(await screen.findByText(message)).toBeVisible()
    expect(screen.getByLabelText('Remote site address')).toHaveAttribute(
      'aria-invalid',
      'true'
    )
    expect(put).not.toHaveBeenCalled()
  }
)

// Real query/form behavior with only the HTTP boundary controlled by each case.
function mirrorApi(
  initialSource: QualitySource = { remote_url: remoteUrl, share_enabled: false }
) {
  const state = {
    source: initialSource,
    stale: false,
    offline: false,
    failNewQuery: false,
    error: 'Remote site is offline',
    lastSuccess: 1_790_000_100,
  }
  const sourceIds = new Map([['', '']])
  const get = vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    const admin = !url.startsWith('/api/quality-test-results')
    if (!sourceIds.has(state.source.remote_url)) {
      sourceIds.set(state.source.remote_url, `source-${sourceIds.size}`)
    }
    const identity = admin
      ? { remote_url: state.source.remote_url }
      : { source_id: sourceIds.get(state.source.remote_url) ?? '' }
    if (url.endsWith('/source')) {
      return { data: { success: true, data: admin ? state.source : identity } }
    }
    const error = admin ? state.error : 'Oops! Something went wrong'
    const remote = Boolean(state.source.remote_url)
    const source = remote
      ? {
          ...identity,
          last_success_at: state.lastSuccess,
          stale: state.stale,
          error: state.stale ? error : '',
        }
      : undefined
    if (
      remote &&
      (state.offline ||
        (state.failNewQuery &&
          (config?.params?.status || config?.params?.page > 1)))
    ) {
      throw {
        isAxiosError: true,
        response: {
          status: 502,
          data: {
            success: false,
            message: error,
            source: { ...source, error, stale: true },
          },
        },
      }
    }
    if (remote && (url.endsWith('/options') || url.endsWith('/judge'))) {
      throw new Error('Local configuration must not be read in remote mode')
    }
    const item = remote ? { ...task, name: 'Remote arithmetic' } : task
    const data: Record<string, unknown> = {
      '/api/quality-tests': [item],
      '/api/quality-test-results': [item],
      '/api/quality-tests/options': options,
      '/api/quality-tests/judge': { ...task, instructions: 'Compare' },
    }
    if (url.endsWith('/summary')) {
      return {
        data: {
          success: true,
          source,
          data: {
            counts: { passed: 3, pending: 1, failed: 2, running: 0 },
            next_run_at: 0,
            timeline: {},
            timeline_start: 1_790_000_000,
            server_time: 1_790_000_100,
          },
        },
      }
    }
    if (url.endsWith('/results')) {
      return {
        data: {
          success: true,
          source,
          data: {
            items: [
              {
                ...remoteResult,
                name: remote ? remoteResult.name : 'Local history record',
              },
            ],
            total: 21,
            page: config?.params?.page ?? 1,
            page_size: 20,
          },
        },
      }
    }
    if (!(url in data)) throw new Error(`Unexpected ${url}`)
    return { data: { success: true, source, data: data[url] } }
  })
  const put = vi.spyOn(api, 'put').mockImplementation(async (url, data) => {
    if (url !== '/api/quality-tests/source') {
      throw new Error(`Unexpected write ${url}`)
    }
    const submitted = data as QualitySource
    state.source = {
      remote_url: submitted.remote_url.trim().replace(/\/+$/, ''),
      share_enabled: submitted.share_enabled,
    }
    return { data: { success: true, data: state.source } }
  })
  return { state, get, put }
}

test('global judge defaults load only in a local editor and do not poll or overwrite edits', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  const { get } = mirrorApi({ remote_url: '', share_enabled: false })
  render(
    <QueryClientProvider client={client()}>
      <QualityTestSettings />
    </QueryClientProvider>
  )
  await screen.findByText('Local history record')
  expect(screen.queryByText('Shared judge configuration')).toBeNull()
  expect(get.mock.calls.some(([url]) => url.endsWith('/judge'))).toBe(false)
  fireEvent.click(screen.getByRole('button', { name: 'Add quality test' }))
  expect(await screen.findByLabelText('Judge instructions')).toHaveValue(
    'Compare'
  )
  fireEvent.change(screen.getByLabelText('Judge instructions'), {
    target: { value: 'Unsaved task-specific criteria' },
  })
  get.mockClear()
  vi.useFakeTimers()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(30_000)
  })
  expect(get.mock.calls.some(([url]) => url.endsWith('/judge'))).toBe(false)
  expect(screen.getByLabelText('Judge instructions')).toHaveValue(
    'Unsaved task-specific criteria'
  )
})

test('remote administrators can inspect results but have no local writes, judge or review controls', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  const { get } = mirrorApi()
  render(
    <QueryClientProvider client={client()}>
      <QualityTestSettings />
    </QueryClientProvider>
  )
  expect(
    await screen.findByText('Remote arithmetic · gpt-5.6-sol')
  ).toBeVisible()
  expect(screen.getByText('Read-only')).toBeVisible()
  expect(
    screen.getByText('Last successful fetch', { exact: false })
  ).toBeVisible()
  for (const name of ['Add quality test', 'Edit', 'Delete', 'Test now']) {
    expect(screen.queryByRole('button', { name })).toBeNull()
  }
  expect(screen.queryByRole('switch')).toBeNull()
  expect(screen.queryByText('Shared judge configuration')).toBeNull()
  expect(
    get.mock.calls.some(
      ([url]) => url.endsWith('/options') || url.endsWith('/judge')
    )
  ).toBe(false)
  fireEvent.click(screen.getByRole('button', { name: 'View result' }))
  expect(await screen.findByText('forty-two')).toBeVisible()
  expect(screen.queryByRole('region', { name: 'Manual review' })).toBeNull()
  expect(
    screen.queryByRole('button', { name: 'Restore automatic result' })
  ).toBeNull()
})

test('immediate remote reads bypass cache for the current list, filtered summary and history page only', async () => {
  const { get } = mirrorApi()
  const queryClient = client()
  render(
    <QueryClientProvider client={queryClient}>
      <QualityTestsPage />
    </QueryClientProvider>
  )
  await screen.findByText('Remote history record')
  fireEvent.change(screen.getByLabelText('Status'), {
    target: { value: 'passed' },
  })
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: 'Next' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Previous' })).toBeEnabled()
  )
  get.mockClear()
  fireEvent.click(screen.getByRole('button', { name: 'Refresh records' }))
  await waitFor(() => expect(get).toHaveBeenCalledTimes(3))
  expect(get).toHaveBeenCalledWith(
    '/api/quality-test-results',
    expect.objectContaining({ params: { refresh: 1 } })
  )
  expect(get).toHaveBeenCalledWith(
    '/api/quality-test-results/summary',
    expect.objectContaining({ params: { status: 'passed', refresh: 1 } })
  )
  expect(get).toHaveBeenCalledWith(
    '/api/quality-test-results/results',
    expect.objectContaining({
      params: { status: 'passed', page: 2, page_size: 20, refresh: 1 },
    })
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Refresh records' })
    ).toBeEnabled()
  )
  get.mockClear()
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-tests'] })
  })
  expect(
    get.mock.calls.every(([, config]) => config?.params?.refresh === undefined)
  ).toBe(true)
})

test('ordinary viewers can refresh results without seeing source settings, addresses or diagnostics', async () => {
  useAuthStore.getState().auth.setUser({ id: 2, username: 'viewer', role: 1 })
  const { state } = mirrorApi()
  const queryClient = client()
  render(
    <QueryClientProvider client={queryClient}>
      <QualityTestsPage />
    </QueryClientProvider>
  )
  expect(await screen.findByText('Remote history record')).toBeVisible()
  expect(screen.queryByText(remoteUrl)).toBeNull()
  expect(
    screen.queryByRole('region', { name: 'Quality test source' })
  ).toBeNull()
  expect(screen.queryByText('Read-only')).toBeNull()
  expect(
    screen.queryByText('Last successful fetch', { exact: false })
  ).toBeNull()
  state.offline = true
  fireEvent.click(screen.getByRole('button', { name: 'Refresh records' }))
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Refresh records' })
    ).toBeEnabled()
  )
  expect(screen.getByText('Remote history record')).toBeVisible()
  expect(screen.queryByText('Remote site is offline')).toBeNull()
  expect(screen.queryByText('Read failed')).toBeNull()

  state.source = {
    remote_url: 'https://other.example.com',
    share_enabled: false,
  }
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
  })
  expect(await screen.findByText('Oops! Something went wrong')).toBeVisible()
  expect(screen.queryByText('Remote history record')).toBeNull()
  expect(screen.queryByText('https://other.example.com')).toBeNull()
  expect(screen.queryByText('No cached remote data')).toBeNull()
})

test('switching sources preserves the local sharing preference before and after saving remote mode', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  const { put } = mirrorApi({ remote_url: '', share_enabled: true })
  const queryClient = client()
  const submittedUrl = `${remoteUrl}/mirror/`
  const savedUrl = `${remoteUrl}/mirror`
  const readSources = new Set<unknown>()
  const stopObserving = queryClient.getQueryCache().subscribe((event) => {
    if (event.type === 'added' && event.query.queryKey[0] === 'quality-tests') {
      readSources.add(event.query.queryKey[2])
    }
  })
  render(
    <QueryClientProvider client={queryClient}>
      <QualityTestSettings />
    </QueryClientProvider>
  )
  const share = await screen.findByRole('switch', {
    name: 'Allow other instances to read public results',
  })
  expect(share).toBeChecked()
  fireEvent.click(screen.getByRole('button', { name: 'Remote read' }))
  fireEvent.click(screen.getByRole('button', { name: 'Local tests' }))
  expect(
    screen.getByRole('switch', {
      name: 'Allow other instances to read public results',
    })
  ).toBeChecked()
  fireEvent.click(screen.getByRole('button', { name: 'Remote read' }))
  fireEvent.change(screen.getByLabelText('Remote site address'), {
    target: { value: submittedUrl },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save source settings' }))
  await screen.findByText('Remote arithmetic · gpt-5.6-sol')
  expect(put).toHaveBeenLastCalledWith('/api/quality-tests/source', {
    remote_url: submittedUrl,
    share_enabled: true,
  })
  expect(await screen.findByText('Remote history record')).toBeVisible()
  expect(screen.getByLabelText('Remote site address')).toHaveValue(savedUrl)
  expect(screen.queryByText('Read failed')).toBeNull()
  stopObserving()
  expect(readSources).toContain(savedUrl)
  expect(readSources).not.toContain(submittedUrl)
  expect(screen.queryByText('Local history record')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Add quality test' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Local tests' }))
  expect(
    screen.getByRole('switch', {
      name: 'Allow other instances to read public results',
    })
  ).toBeChecked()
  fireEvent.click(screen.getByRole('button', { name: 'Save source settings' }))
  expect(await screen.findByText('Local history record')).toBeVisible()
  expect(put).toHaveBeenLastCalledWith('/api/quality-tests/source', {
    remote_url: '',
    share_enabled: true,
  })
  expect(
    await screen.findByRole('button', { name: 'Add quality test' })
  ).toBeEnabled()
  expect(screen.queryByLabelText('Judge instructions')).toBeNull()
  expect(screen.queryByText('Shared judge configuration')).toBeNull()
  expect(
    queryClient
      .getQueryCache()
      .findAll({ queryKey: ['quality-tests'] })
      .every((query) => query.queryKey[2] === '')
  ).toBe(true)
})

test.each(['', remoteUrl])(
  'sidebar does not poll or read remote results; only the open quality page polls (source %s)',
  async (address) => {
    vi.useFakeTimers()
    useAuthStore.getState().auth.setUser({ id: 2, username: 'viewer', role: 1 })
    const { get } = mirrorApi({ remote_url: address, share_enabled: false })
    const queryClient = client()
    queryClient.setQueryData(['status'], {})
    function Wrapper(props: { children: React.ReactNode }) {
      return (
        <QueryClientProvider client={queryClient}>
          {props.children}
        </QueryClientProvider>
      )
    }
    const sidebar = renderHook(useSidebarData, { wrapper: Wrapper })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1)
    })
    expect(
      sidebar.result.current.navGroups
        .flatMap((group) => group.items)
        .some((item) => 'url' in item && item.url === '/quality-tests')
    ).toBe(true)
    if (address) {
      expect(get.mock.calls.map(([url]) => url)).toEqual([
        '/api/quality-test-results/source',
      ])
    }
    get.mockClear()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000)
    })
    expect(get).not.toHaveBeenCalled()

    const page = render(<QualityTestsPage />, { wrapper: Wrapper })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1)
    })
    expect(
      screen.getByText(
        address ? 'Remote history record' : 'Local history record'
      )
    ).toBeVisible()
    get.mockClear()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30_000)
    })
    const requests = get.mock.calls.map(([url]) => url)
    expect(requests).toContain('/api/quality-test-results/source')
    expect(requests).toContain('/api/quality-test-results')
    expect(requests).toContain('/api/quality-test-results/summary')
    expect(requests).toContain('/api/quality-test-results/results')

    page.unmount()
    get.mockClear()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60_000)
    })
    expect(get).not.toHaveBeenCalled()
  }
)

test('source changes reset filters and pagination, close open result, editor and delete dialogs, and discard old source queries', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  const { state, get } = mirrorApi()
  const queryClient = client()
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={queryClient}>
      <QualityTestSettings />
    </QueryClientProvider>
  )
  await screen.findByText('Remote history record')
  fireEvent.change(screen.getByLabelText('Status'), {
    target: { value: 'passed' },
  })
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Next' })).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: 'Next' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Previous' })).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: 'View result' }))
  expect(
    await screen.findByRole('dialog', { name: 'Test result' })
  ).toBeVisible()
  state.source = {
    remote_url: 'https://other.example.com',
    share_enabled: false,
  }
  get.mockClear()
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
  })
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(screen.getByLabelText('Status')).toHaveValue('')
  expect(screen.getByRole('button', { name: 'Previous' })).toBeDisabled()
  expect(get).toHaveBeenCalledWith(
    '/api/quality-tests/results',
    expect.objectContaining({ params: { page: 1, page_size: 20 } })
  )
  expect(
    queryClient
      .getQueryCache()
      .findAll({ queryKey: ['quality-tests'] })
      .some((query) => query.queryKey[2] === remoteUrl)
  ).toBe(false)
  state.source = { remote_url: '', share_enabled: false }
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
  })
  await user.click(
    await screen.findByRole('button', { name: 'Add quality test' })
  )
  expect(
    await screen.findByRole('dialog', { name: 'Add quality test' })
  ).toBeVisible()
  state.source = { remote_url: remoteUrl, share_enabled: false }
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
  })
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  state.source = { remote_url: '', share_enabled: false }
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
  })
  await user.click(await screen.findByRole('button', { name: 'Delete' }))
  expect(
    await screen.findByRole('alertdialog', { name: 'Delete quality test' })
  ).toBeVisible()
  state.source = { remote_url: remoteUrl, share_enabled: false }
  await act(async () => {
    await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
  })
  await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
})

test.each(['stale', 'offline'] as const)(
  'a %s remote refresh retains matching data and last success with an error status',
  async (failure) => {
    useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
    const { state } = mirrorApi()
    render(
      <QueryClientProvider client={client()}>
        <QualityTestSettings />
      </QueryClientProvider>
    )
    await screen.findByText('Remote history record')
    state[failure] = true
    fireEvent.click(screen.getByRole('button', { name: 'Immediate read' }))
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByText('Stale data')).toBeVisible()
    expect(within(alert).getByText('Read failed')).toBeVisible()
    expect(within(alert).getByText('Remote site is offline')).toBeVisible()
    expect(alert.querySelector('time')).toHaveAttribute(
      'datetime',
      new Date(state.lastSuccess * 1000).toISOString()
    )
    expect(screen.getByText('Remote history record')).toBeVisible()
    expect(screen.getByText('75.0%')).toBeVisible()
    expect(screen.getByLabelText('Remote site address')).toBeEnabled()
  }
)

test.each(['filter', 'page'] as const)(
  'an uncached remote %s never borrows previously read history or summary',
  async (change) => {
    const { state } = mirrorApi()
    render(
      <QueryClientProvider client={client()}>
        <QualityTestsPage />
      </QueryClientProvider>
    )
    await screen.findByText('Remote history record')
    state.failNewQuery = true
    if (change === 'filter') {
      fireEvent.change(screen.getByLabelText('Status'), {
        target: { value: 'failed' },
      })
    } else {
      fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    }
    expect(await screen.findByText('Oops! Something went wrong')).toBeVisible()
    expect(screen.queryByText('Remote site is offline')).toBeNull()
    await waitFor(() =>
      expect(screen.queryByText('Remote history record')).toBeNull()
    )
    if (change === 'filter') expect(screen.queryByText('75.0%')).toBeNull()
    expect(screen.getByText('Remote arithmetic · gpt-5.6-sol')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Add quality test' })
    ).toBeNull()
  }
)

test('an offline remote source without cached data keeps settings editable and allows local recovery', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'root', role: 100 })
  const { state, get, put } = mirrorApi()
  state.offline = true
  state.lastSuccess = 0
  state.error = 'Request failed with status code 503'
  render(
    <QueryClientProvider client={client()}>
      <QualityTestSettings />
    </QueryClientProvider>
  )
  expect(await screen.findByLabelText('Remote site address')).toBeEnabled()
  expect(
    await screen.findByText('Request failed with status code 503')
  ).toBeVisible()
  expect(screen.getByText('Read failed')).toBeVisible()
  expect(await screen.findByText('No cached remote data')).toBeVisible()
  expect(screen.queryByText('Stale data')).toBeNull()
  expect(screen.getByText('Last successful fetch: Never')).toBeVisible()
  expect(screen.queryByText('75.0%')).toBeNull()
  expect(screen.queryByText('Local history record')).toBeNull()
  expect(
    get.mock.calls.some(
      ([url]) => url.endsWith('/options') || url.endsWith('/judge')
    )
  ).toBe(false)
  fireEvent.click(screen.getByRole('button', { name: 'Local tests' }))
  fireEvent.click(screen.getByRole('button', { name: 'Save source settings' }))
  expect(await screen.findByText('Local history record')).toBeVisible()
  expect(put).toHaveBeenCalledWith('/api/quality-tests/source', {
    remote_url: '',
    share_enabled: false,
  })
  expect(
    await screen.findByRole('button', { name: 'Add quality test' })
  ).toBeEnabled()
})
