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
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'

import { AgentInput } from './form-fields'

export function UserFilter(props: { onApply: (id?: number) => void }) {
  const { t } = useTranslation()
  const schema = z.object({
    user_id: z
      .string()
      .trim()
      .refine(
        (value) =>
          value === '' ||
          (/^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value))),
        t('Enter a valid positive user or level ID.')
      ),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { user_id: '' },
  })
  return (
    <Form {...form}>
      <form
        className='flex flex-wrap items-end gap-2'
        onSubmit={form.handleSubmit((value) =>
          props.onApply(value.user_id ? Number(value.user_id) : undefined)
        )}
      >
        <AgentInput
          control={form.control}
          name='user_id'
          label={t('User ID filter')}
          inputMode='numeric'
          placeholder={t('All users')}
        />
        <Button type='submit' variant='outline'>
          {t('Apply filter')}
        </Button>
      </form>
    </Form>
  )
}
