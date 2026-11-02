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

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'

import { createAgentLevel, updateAgentLevel } from '../api'
import { useAgentMutation } from '../hooks'
import { decimalToUnits, rateInput, unitsToDecimal } from '../lib/values'
import type { AgentLevel } from '../types'
import { AgentInput, AgentSwitch } from './form-fields'

export function LevelEditor(props: {
  level: AgentLevel | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const schema = z.object({
    name: z
      .string()
      .trim()
      .min(1, t('This field is required'))
      .max(100, t('Use at most {{count}} characters.', { count: 100 })),
    rate: rateInput(
      t('Enter a percentage from 0 to 100 with at most two decimal places.')
    ),
    enabled: z.boolean(),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: {
      name: props.level?.name ?? '',
      rate: unitsToDecimal(props.level?.rate_bps ?? 0),
      enabled: props.level?.enabled ?? true,
    },
  })
  const mutation = useAgentMutation(
    async (value: z.infer<typeof schema>, verify) => {
      const rate = decimalToUnits(value.rate)
      if (rate === null) {
        throw new Error(
          t('Enter a percentage from 0 to 100 with at most two decimal places.')
        )
      }
      const payload = {
        name: value.name,
        rate_bps: rate,
        enabled: value.enabled,
      }
      if (props.level) await updateAgentLevel(props.level.id, payload, verify)
      else await createAgentLevel(payload, verify)
    },
    props.onClose
  )
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title={props.level ? t('Edit agent level') : t('Add agent level')}
    >
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((value) => mutation.mutate(value))}
        >
          <AgentInput
            control={form.control}
            name='name'
            label={t('Level name')}
            maxLength={100}
            disabled={mutation.isPending}
          />
          <AgentInput
            control={form.control}
            name='rate'
            label={t('Commission rate (%)')}
            inputMode='decimal'
            disabled={mutation.isPending}
          />
          <AgentSwitch
            control={form.control}
            name='enabled'
            label={t('Enabled')}
            disabled={mutation.isPending}
          />
          <div className='flex justify-end'>
            <Button type='submit' disabled={mutation.isPending}>
              {t('Save')}
            </Button>
          </div>
        </form>
      </Form>
      <SecureVerificationDialog {...mutation.dialogProps} />
    </Dialog>
  )
}
