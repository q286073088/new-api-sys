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
import { useQuery } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'
import { getSystemOptions } from '@/features/system-settings/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import { saveAgentSettings } from '../api'
import { useAgentMutation, useAgentScope } from '../hooks'
import {
  decimalToUnits,
  moneyInput,
  rateInput,
  unitsToDecimal,
  MAX_AGENT_CENTS,
} from '../lib/values'
import type { AgentSettings } from '../types'
import { AgentInput, AgentSwitch } from './form-fields'

const settingsSchema = z.object({
  enabled: z.boolean(),
  delay_days: z.number().int().min(0).max(365),
  minimum_withdrawal_cents: z.number().int().min(1).max(MAX_AGENT_CENTS),
  withdrawal_fee_bps: z.number().int().min(0).max(9999),
  balance_transfer_rate_bps: z
    .number()
    .int()
    .min(10000)
    .max(99999)
    .default(10000),
})

function AgentSettingsForm(props: { settings: AgentSettings }) {
  const { t } = useTranslation()
  const schema = z.object({
    enabled: z.boolean(),
    delay: z
      .string()
      .regex(/^\d+$/, t('Enter an integer from 0 to 365.'))
      .refine(
        (value) => Number(value) <= 365,
        t('Enter an integer from 0 to 365.')
      ),
    minimum: moneyInput(
      t('Enter a valid CNY amount with at most two decimal places.')
    ),
    fee: rateInput(t('The withdrawal fee must be below 100%.'), 9999),
    conversionRate: rateInput(
      t('Enter a multiplier from 100% to 999.99%.'),
      99999
    ).refine((value) => {
      const rateBPS = decimalToUnits(value)
      return rateBPS !== null && rateBPS >= 10000
    }, t('Enter a multiplier from 100% to 999.99%.')),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: {
      enabled: props.settings.enabled,
      delay: String(props.settings.delay_days),
      minimum: unitsToDecimal(props.settings.minimum_withdrawal_cents),
      fee: unitsToDecimal(props.settings.withdrawal_fee_bps),
      conversionRate: unitsToDecimal(props.settings.balance_transfer_rate_bps),
    },
  })
  const mutation = useAgentMutation(
    async (value: z.infer<typeof schema>, verify) => {
      await saveAgentSettings(
        JSON.stringify({
          enabled: value.enabled,
          delay_days: Number(value.delay),
          minimum_withdrawal_cents: decimalToUnits(value.minimum),
          withdrawal_fee_bps: decimalToUnits(value.fee),
          balance_transfer_rate_bps: decimalToUnits(value.conversionRate),
        }),
        verify
      )
    },
    () => form.reset(form.getValues())
  )
  return (
    <>
      <SecureVerificationDialog {...mutation.dialogProps} />
      <Form {...form}>
        <form
          className='max-w-xl space-y-4'
          onSubmit={form.handleSubmit((value) => mutation.mutate(value))}
        >
          <AgentSwitch
            control={form.control}
            name='enabled'
            label={t('Enable agent commissions')}
            disabled={mutation.isPending}
          />
          <AgentInput
            control={form.control}
            name='delay'
            label={t('Settlement delay (days)')}
            inputMode='numeric'
            disabled={mutation.isPending}
          />
          <AgentInput
            control={form.control}
            name='minimum'
            label={t('Minimum withdrawal (CNY)')}
            inputMode='decimal'
            disabled={mutation.isPending}
          />
          <AgentInput
            control={form.control}
            name='fee'
            label={t('Withdrawal fee (%)')}
            inputMode='decimal'
            disabled={mutation.isPending}
          />
          <AgentInput
            control={form.control}
            name='conversionRate'
            label={t('Cash-to-API conversion multiplier (%)')}
            inputMode='decimal'
            disabled={mutation.isPending}
          />
          <p className='text-muted-foreground text-sm'>
            {t(
              '100% matches the base recharge conversion; higher values grant extra API balance when agents convert cash.'
            )}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Changes apply to future commissions and withdrawals. Historical records keep their original rates.'
            )}
          </p>
          <Button
            type='submit'
            disabled={mutation.isPending || !form.formState.isDirty}
          >
            {t('Save')}
          </Button>
        </form>
      </Form>
    </>
  )
}

export function AgentSettingsPanel() {
  const scope = useAgentScope()
  const query = useQuery({
    queryKey: [...scope, 'settings'],
    queryFn: async () => {
      const options = requireServerSuccess(await getSystemOptions()).data
      const option = options.find((item) => item.key === 'AgentSetting')
      return settingsSchema.parse(
        option
          ? JSON.parse(option.value)
          : {
              enabled: false,
              delay_days: 3,
              minimum_withdrawal_cents: 10000,
              withdrawal_fee_bps: 0,
              balance_transfer_rate_bps: 10000,
            }
      )
    },
  })
  if (query.isPending) return <LoadingState />
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  return <AgentSettingsForm settings={query.data} />
}
