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
import { useTranslation } from 'react-i18next'

import { Checkbox } from '@/components/ui/checkbox'
import {
  normalizeAdminPermissions,
  type AdminPermissionMatrix,
  type PermissionCatalog,
} from '@/lib/admin-permissions'

function togglePermission(
  catalog: PermissionCatalog,
  value: AdminPermissionMatrix,
  resource: string,
  action: string,
  checked: boolean
): AdminPermissionMatrix {
  const next = normalizeAdminPermissions(value, catalog)
  next[resource][action] = checked
  if (checked) {
    const definition = catalog.resources
      .find((entry) => entry.resource === resource)
      ?.actions.find((entry) => entry.action === action)
    for (const dependency of definition?.requires ?? []) {
      next[dependency.resource][dependency.action] = true
    }
  } else {
    for (const entry of catalog.resources) {
      for (const option of entry.actions) {
        if (
          option.requires?.some(
            (dependency) => !next[dependency.resource]?.[dependency.action]
          )
        ) {
          next[entry.resource][option.action] = false
        }
      }
    }
  }
  return next
}

export function PermissionMatrix(props: {
  catalog: PermissionCatalog
  value: AdminPermissionMatrix
  onChange?: (value: AdminPermissionMatrix) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='grid gap-3 sm:grid-cols-2'>
      {props.catalog.resources.map((resource) => (
        <fieldset
          key={resource.resource}
          className='space-y-2 rounded-md border p-3'
        >
          <legend className='px-1 text-sm font-medium'>
            {t(resource.label_key)}
          </legend>
          {resource.actions.map((option) => (
            <label
              key={option.action}
              className='flex items-start gap-2 text-sm'
            >
              <Checkbox
                checked={
                  props.value[resource.resource]?.[option.action] === true &&
                  !option.root_only
                }
                disabled={props.disabled || !props.onChange || option.root_only}
                onCheckedChange={(checked) =>
                  props.onChange?.(
                    togglePermission(
                      props.catalog,
                      props.value,
                      resource.resource,
                      option.action,
                      checked === true
                    )
                  )
                }
              />
              <span>
                {t(option.label_key)}
                {option.root_only && (
                  <span className='text-muted-foreground'>
                    {' '}
                    · {t('Super Admin')}
                  </span>
                )}
                {option.description_key && (
                  <span className='text-muted-foreground block text-xs'>
                    {t(option.description_key)}
                  </span>
                )}
              </span>
            </label>
          ))}
        </fieldset>
      ))}
    </div>
  )
}
