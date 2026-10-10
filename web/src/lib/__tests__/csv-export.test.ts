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
import { afterEach, expect, test, vi } from 'vitest'

import { captureDownloads, readDownload } from '@/test-utils/downloads'

import { exportCsv } from '../csv-export'

afterEach(() => {
  vi.unstubAllGlobals()
})

test('downloads UTF-8 CSV with escaped text, exact identifiers and safe spreadsheet cells', async () => {
  const downloads = captureDownloads()
  const rows = [
    {
      name: '上海,"公司"\n财务',
      account: '001234567890123456789',
      amount: 0.01,
    },
    { name: '=HYPERLINK("https://example.com")', account: '0012', amount: 0 },
    { name: '  +SUM(1,2)', account: 'bank-ref', amount: -2.5 },
    { name: '\t=1+1', account: '', amount: 12 },
  ]
  const count = await exportCsv({
    filename: 'finance',
    signal: new AbortController().signal,
    columns: [
      { header: '公司名称', value: (row: (typeof rows)[number]) => row.name },
      { header: '账号', value: (row) => row.account, preserveText: true },
      { header: '金额', value: (row) => row.amount },
    ],
    fetchRecords: async () => ({ items: rows, total: rows.length }),
  })
  expect(count).toBe(4)
  expect(downloads).toHaveLength(1)
  expect(downloads[0].filename).toMatch(/^finance-\d+\.csv$/)
  expect(downloads[0].blob.type).toBe('text/csv;charset=utf-8')
  expect(await readDownload(downloads[0])).toBe(
    '\uFEFF"公司名称","账号","金额"\r\n' +
      '"上海,""公司""\n财务","\t001234567890123456789","0.01"\r\n' +
      '"\'=HYPERLINK(""https://example.com"")","\t0012","0"\r\n' +
      '"\'  +SUM(1,2)","bank-ref","-2.5"\r\n' +
      '"\'\t=1+1","","12"\r\n'
  )
})

test.each([
  { name: 'an empty result', items: null, total: 0, fails: false },
  { name: 'a truncated page', items: [{ id: 1 }], total: 2, fails: true },
])('does not download $name', async (scenario) => {
  const downloads = captureDownloads()
  const result = exportCsv({
    filename: 'finance',
    columns: [{ header: 'ID', value: (row: { id: number }) => row.id }],
    fetchRecords: async () => scenario,
    signal: new AbortController().signal,
  })
  if (scenario.fails) {
    await expect(result).rejects.toThrow('The records changed during export')
  } else {
    await expect(result).resolves.toBe(0)
  }
  expect(downloads).toEqual([])
})

test('rejects a paginated server response without attempting another live query', async () => {
  const downloads = captureDownloads()
  const fetchRecords = vi
    .fn()
    .mockResolvedValueOnce({
      items: Array.from({ length: 100 }, (_, index) => ({ id: index + 1 })),
      total: 101,
    })
    .mockResolvedValueOnce({ items: [{ id: 101 }], total: 102 })
  await expect(
    exportCsv({
      filename: 'finance',
      columns: [{ header: 'ID', value: (row: { id: number }) => row.id }],
      fetchRecords,
      signal: new AbortController().signal,
    })
  ).rejects.toThrow('The records changed during export')
  expect(fetchRecords).toHaveBeenCalledOnce()
  expect(downloads).toEqual([])
})
