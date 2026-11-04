/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { ComponentProps } from 'react'
import type { Control, FieldValues, Path } from 'react-hook-form'

import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

export function AgentInput<T extends FieldValues>(
  props: {
    control: Control<T>
    name: Path<T>
    label: string
  } & Pick<
    ComponentProps<typeof Input>,
    | 'type'
    | 'inputMode'
    | 'disabled'
    | 'autoComplete'
    | 'maxLength'
    | 'placeholder'
    | 'step'
    | 'onChange'
  >
) {
  return (
    <FormField
      control={props.control}
      name={props.name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{props.label}</FormLabel>
          <FormControl>
            <Input
              {...field}
              onChange={(event) => {
                field.onChange(event)
                props.onChange?.(event)
              }}
              type={props.type}
              inputMode={props.inputMode}
              disabled={props.disabled}
              autoComplete={props.autoComplete}
              maxLength={props.maxLength}
              placeholder={props.placeholder}
              step={props.step}
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

export function AgentSwitch<T extends FieldValues>(props: {
  control: Control<T>
  name: Path<T>
  label: string
  disabled?: boolean
}) {
  return (
    <FormField
      control={props.control}
      name={props.name}
      render={({ field }) => (
        <FormItem className='flex items-center justify-between gap-3'>
          <FormLabel>{props.label}</FormLabel>
          <FormControl>
            <Switch
              checked={Boolean(field.value)}
              onCheckedChange={field.onChange}
              disabled={props.disabled}
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}
