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
import { describe, expect, it } from 'vitest'

import { resolveChatUrl } from '../chat-links'

describe('resolveChatUrl AQBot config', () => {
  it('uses the configured system name instead of the upstream brand', () => {
    const url = resolveChatUrl({
      template: 'aqbot://config?{aqbotConfig}',
      apiKey: 'sk-test',
      serverAddress: 'https://api.example.com',
      systemName: 'ykxai',
    })

    expect(url).toContain('name=ykxai')
    expect(url).not.toContain(encodeURIComponent('New API'))
  })

  it('falls back to New API when no system name is configured', () => {
    const url = resolveChatUrl({
      template: 'aqbot://config?{aqbotConfig}',
      apiKey: 'sk-test',
      serverAddress: 'https://api.example.com',
    })

    expect(url).toContain(`name=${encodeURIComponent('New API')}`)
  })
})
