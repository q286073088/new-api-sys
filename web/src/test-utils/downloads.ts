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
import { vi } from 'vitest'

export type FileDownload = { filename: string; blob: Blob }

export function captureDownloads(): FileDownload[] {
  const downloads: FileDownload[] = []
  const blobs = new Map<string, Blob>()
  vi.stubGlobal(
    'URL',
    Object.assign(class extends URL {}, {
      createObjectURL: vi.fn((blob: Blob) => {
        const url = `blob:export-${blobs.size + 1}`
        blobs.set(url, blob)
        return url
      }),
      revokeObjectURL: vi.fn(),
    })
  )
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(
    function (this: HTMLAnchorElement) {
      const blob = blobs.get(this.href)
      if (blob) downloads.push({ filename: this.download, blob })
    }
  )
  return downloads
}

export function readDownload(download: FileDownload): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.addEventListener(
      'load',
      () => {
        if (!(reader.result instanceof ArrayBuffer)) {
          reject(new Error('Expected a downloaded file'))
          return
        }
        resolve(
          new TextDecoder('utf-8', { ignoreBOM: true }).decode(reader.result)
        )
      },
      { once: true }
    )
    reader.addEventListener('error', () => reject(reader.error), { once: true })
    reader.readAsArrayBuffer(download.blob)
  })
}
