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
const WORKBENCH_PLACEHOLDERS = ['{key}', '{address}'] as const

export function hasWorkbenchKeyPlaceholder(template: string): boolean {
  return template.includes('{key}')
}

export function isExternalWorkbenchURL(
  workbenchURL: string,
  applicationOrigin: string
): boolean {
  try {
    return new URL(workbenchURL).origin !== new URL(applicationOrigin).origin
  } catch {
    return false
  }
}

export function isValidWorkbenchURLTemplate(template: string): boolean {
  if (!template) {
    return true
  }
  if (template.trim() !== template || /%7b|%7d/i.test(template)) {
    return false
  }

  const queryStart = template.indexOf('?')
  const fragmentStart = template.indexOf('#')
  const queryEnd = fragmentStart > queryStart ? fragmentStart : template.length
  const query = queryStart >= 0 ? template.slice(queryStart + 1, queryEnd) : ''

  for (const placeholder of WORKBENCH_PLACEHOLDERS) {
    if (!template.includes(placeholder)) continue
    if (
      queryStart < 0 ||
      template.slice(0, queryStart).includes(placeholder) ||
      (fragmentStart >= 0 &&
        template.slice(fragmentStart).includes(placeholder))
    ) {
      return false
    }

    let inQueryValue = false
    for (const part of query.split('&')) {
      const equalsIndex = part.indexOf('=')
      const name = equalsIndex < 0 ? part : part.slice(0, equalsIndex)
      if (name.includes(placeholder)) return false
      if (equalsIndex < 0) continue
      const value = part.slice(equalsIndex + 1)
      inQueryValue ||= value.includes(placeholder)
    }
    if (!inQueryValue) {
      return false
    }
  }

  if (
    /[{}]/.test(template.replaceAll('{key}', '').replaceAll('{address}', ''))
  ) {
    return false
  }

  const candidate = template
    .replaceAll('{key}', 'selected-api-key')
    .replaceAll('{address}', 'https%3A%2F%2Fapi.example.test')
  try {
    const url = new URL(candidate)
    return (
      url.protocol === 'https:' &&
      !!url.hostname &&
      !url.username &&
      !url.password
    )
  } catch {
    return false
  }
}

export function buildWorkbenchURL(
  template: string,
  values: { key?: string; address: string }
): string {
  if (!isValidWorkbenchURLTemplate(template)) {
    throw new Error('Invalid image/video workbench URL template')
  }
  if (hasWorkbenchKeyPlaceholder(template) && !values.key) {
    throw new Error('An API key is required by the workbench URL template')
  }
  return template
    .replaceAll('{key}', encodeURIComponent(values.key ?? ''))
    .replaceAll('{address}', encodeURIComponent(values.address))
}

export function buildWorkbenchResumeURL(template: string): string {
  if (!isValidWorkbenchURLTemplate(template)) {
    throw new Error('Invalid image/video workbench URL template')
  }

  const url = new URL(template)
  url.search = new URLSearchParams(
    [...url.searchParams].filter(
      ([, value]) =>
        !WORKBENCH_PLACEHOLDERS.some((placeholder) =>
          value.includes(placeholder)
        )
    )
  ).toString()
  return url.toString()
}
