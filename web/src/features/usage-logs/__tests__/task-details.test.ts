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
import assert from 'node:assert/strict'

import {
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { render, renderHook, screen } from '@testing-library/react'
import { createElement, Fragment } from 'react'
import { describe, expect, test } from 'vitest'

import { useTaskLogsColumns } from '../components/columns/task-logs-columns'
import { TaskDetailsDialog } from '../components/dialogs/task-details-dialog'
import { resolveTaskDetailAccess } from '../lib/task-details'
import type { TaskLog } from '../types'

const task: TaskLog = {
  id: 1,
  user_id: 7,
  platform: 'document-parser',
  task_id: 'task_public',
  action: 'GENERATE',
  channel_id: 3,
  group: 'default',
  quota: 100,
  submit_time: 1,
  status: 'SUCCESS',
  admin_info: {
    task_plugin: {
      key: 'document-parser',
      name: 'Document Parser',
      version: '1.2.3',
      author: {
        name: 'Community Maintainer',
        url: 'https://plugins.example.com/maintainers/community',
      },
    },
  },
  root_info: {
    task_plugin: {
      key: 'document-parser',
      version: '1.2.3',
      api_version: 1,
      generation: 42,
    },
    upstream_task_id: 'upstream-private',
    node_name: 'node-a',
  },
}

describe('task detail access', () => {
  test('does not expose elevated fields in a self view', () => {
    assert.deepEqual(resolveTaskDetailAccess(task, false, false), {})
  })

  test('gives admins plugin identity without root diagnostics', () => {
    assert.deepEqual(resolveTaskDetailAccess(task, true, false), {
      plugin: task.admin_info?.task_plugin,
    })
  })

  test('adds runtime and upstream diagnostics for root', () => {
    assert.deepEqual(resolveTaskDetailAccess(task, true, true), {
      plugin: task.admin_info?.task_plugin,
      runtime: task.root_info?.task_plugin,
      upstreamTaskId: 'upstream-private',
      nodeName: 'node-a',
    })
  })
})

function renderTaskIdentity(
  log: TaskLog,
  isAdmin: boolean,
  surface: 'list' | 'details'
) {
  if (surface === 'details') {
    return render(
      createElement(TaskDetailsDialog, {
        log,
        isAdmin,
        isRoot: false,
        open: true,
        onOpenChange: () => undefined,
      })
    )
  }

  const { result } = renderHook(() => {
    const columns = useTaskLogsColumns(isAdmin, false)
    const table = useReactTable({
      columns,
      data: [log],
      getCoreRowModel: getCoreRowModel(),
    })
    return table
      .getRowModel()
      .rows[0].getAllCells()
      .filter(
        (cell) => cell.column.id === 'plugin' || cell.column.id === 'task_id'
      )
  })
  return render(
    createElement(
      'div',
      null,
      result.current.map((cell) =>
        createElement(
          Fragment,
          { key: cell.id },
          flexRender(cell.column.columnDef.cell, cell.getContext())
        )
      )
    )
  )
}

describe('task platform identity fallback', () => {
  test.each([
    ['list', true],
    ['list', false],
    ['details', true],
    ['details', false],
  ] as const)(
    'given missing plugin identity, only admins see the raw platform in %s (isAdmin=%s)',
    (surface, isAdmin) => {
      renderTaskIdentity(
        { ...task, platform: 'legacy-plugin-code', admin_info: undefined },
        isAdmin,
        surface
      )

      expect(screen.getAllByText(/Task Plugin/)[0]).toBeVisible()
      expect(screen.queryByText('legacy-plugin-code') !== null).toBe(isAdmin)
    }
  )

  test.each(['list', 'details'] as const)(
    'given recorded plugin identity, keeps its metadata without a raw platform fallback in %s',
    (surface) => {
      renderTaskIdentity(
        { ...task, platform: 'historical-platform-code' },
        true,
        surface
      )

      expect(screen.getAllByText(/Task Plugin/)[0]).toBeVisible()
      expect(screen.getByText('Document Parser')).toBeVisible()
      expect(screen.getByText(/document-parser/)).toBeVisible()
      expect(screen.getByText(/1.2.3/)).toBeVisible()
      expect(
        screen.getByRole('link', { name: /Community Maintainer/ })
      ).toHaveAttribute(
        'href',
        'https://plugins.example.com/maintainers/community'
      )
      expect(screen.queryByText('historical-platform-code')).toBeNull()
    }
  )

  test.each(['list', 'details'] as const)(
    'given empty identity fields, shows the raw platform and preserves other plugin metadata in %s',
    (surface) => {
      renderTaskIdentity(
        {
          ...task,
          platform: 'legacy-plugin-code',
          admin_info: {
            task_plugin: {
              ...task.admin_info?.task_plugin,
              key: ' ',
              name: '',
            },
          },
        },
        true,
        surface
      )

      expect(screen.getByText('legacy-plugin-code')).toBeVisible()
      expect(screen.getByText(/1.2.3/)).toBeVisible()
      expect(
        screen.getByRole('link', { name: /Community Maintainer/ })
      ).toBeVisible()
    }
  )

  test.each(['list', 'details'] as const)(
    'given admin metadata in self-view data, hides all plugin identity in %s',
    (surface) => {
      renderTaskIdentity(
        { ...task, platform: 'historical-platform-code' },
        false,
        surface
      )

      expect(screen.getAllByText(/Task Plugin/)[0]).toBeVisible()
      expect(screen.queryByText('Document Parser')).toBeNull()
      expect(screen.queryByText('document-parser')).toBeNull()
      expect(screen.queryByText('historical-platform-code')).toBeNull()
      expect(
        screen.queryByRole('link', { name: /Community Maintainer/ })
      ).toBeNull()
    }
  )

  test.each([
    'suno',
    'sunoapi',
    'kling',
    'runway',
    'luma',
    'viggle',
    '',
    '   ',
  ])(
    'given an already named or empty platform (%s), does not add a redundant raw platform',
    (platform) => {
      const access = resolveTaskDetailAccess(
        { ...task, platform, admin_info: undefined },
        true,
        false
      )
      expect(access.rawPlatform).toBeUndefined()
    }
  )
})
