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
import { t } from 'i18next'

import { downloadBlob } from './download'

type CsvValue = string | number | null | undefined

export type CsvColumn<T> = {
  header: string
  value: (item: T) => CsvValue
  preserveText?: boolean
}

export type CsvExportOptions<T> = {
  filename: string
  columns: CsvColumn<T>[]
  // The server returns the complete result from one consistent database read.
  fetchRecords: (
    signal: AbortSignal
  ) => Promise<{ items: T[] | null; total: number }>
  signal: AbortSignal
}

function csvCell(value: CsvValue, preserveText = false): string {
  let text = value == null ? '' : String(value)
  if (
    typeof value === 'string' &&
    (/^\s*[=+\-@]/u.test(text) || /^[\t\r\n]/.test(text))
  ) {
    // Quoting alone does not prevent spreadsheet formula execution.
    text = `'${text}`
  } else if (preserveText && /^\d+$/.test(text)) {
    // Keep account numbers, leading zeroes and long identifiers as text in Excel.
    text = `\t${text}`
  }
  return `"${text.replaceAll('"', '""')}"`
}

export async function exportCsv<T>(
  options: CsvExportOptions<T>
): Promise<number> {
  options.signal.throwIfAborted()
  const result = await options.fetchRecords(options.signal)
  options.signal.throwIfAborted()
  const items = result.items ?? []
  if (
    !Number.isSafeInteger(result.total) ||
    result.total < 0 ||
    items.length !== result.total
  ) {
    // Refuse a truncated result, including a paginated response from an old server.
    throw new Error(t('The records changed during export. Please try again.'))
  }
  if (items.length === 0) return 0

  const parts = [
    '\uFEFF',
    `${options.columns.map((column) => csvCell(column.header)).join(',')}\r\n`,
  ]
  for (const item of items) {
    parts.push(
      `${options.columns
        .map((column) => csvCell(column.value(item), column.preserveText))
        .join(',')}\r\n`
    )
  }

  const blob = new Blob(parts, { type: 'text/csv;charset=utf-8' })
  downloadBlob(blob, `${options.filename}-${Date.now()}.csv`)
  return items.length
}
