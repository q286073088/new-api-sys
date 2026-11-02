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
import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'

import { previewCommissionReversal, reverseCommissions } from '../api'
import { useAgentMutation } from '../hooks'
import { useAgentFormat } from '../lib/format'
import { AgentStatus } from './agent-status'
import { AgentInput } from './form-fields'
import { ReversalSnapshot } from './reversal-snapshot'

export function ReversalPanel() {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const [confirm, setConfirm] = useState(false)
  const required = t('This field is required')
  const schema = z.object({
    trade_no: z
      .string()
      .trim()
      .min(1, required)
      .max(200, t('Use at most {{count}} characters.', { count: 200 })),
    reason: z
      .string()
      .trim()
      .min(1, required)
      .max(500, t('Use at most {{count}} characters.', { count: 500 })),
    external_reference: z
      .string()
      .trim()
      .min(1, required)
      .max(200, t('Use at most {{count}} characters.', { count: 200 })),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { trade_no: '', reason: '', external_reference: '' },
  })
  const preview = useMutation({
    mutationFn: previewCommissionReversal,
    retry: false,
  })
  const tradeNo = form.watch('trade_no').trim()
  const currentPreview =
    preview.data?.trade_no === tradeNo && !preview.isPending && !preview.isError
      ? preview.data
      : undefined
  const mutation = useAgentMutation(reverseCommissions, () => {
    setConfirm(false)
    preview.reset()
    form.reset()
  })
  const ready =
    !!currentPreview &&
    !currentPreview.already_reversed &&
    currentPreview.commissions.length > 0
  let previewStatus = t('No commissions to reverse')
  if (ready) previewStatus = t('Ready for reversal')
  if (currentPreview?.already_reversed) previewStatus = t('Already reversed')
  return (
    <div className='space-y-4'>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Preview all commissions for the paid order before reversing them. Settled reversals are deducted from the available balance, which may become negative.'
        )}
      </p>
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit(() => {
            if (ready) setConfirm(true)
          })}
        >
          <div className='flex items-end gap-2'>
            <div className='min-w-0 flex-1'>
              <AgentInput
                control={form.control}
                name='trade_no'
                label={t('Trade number')}
                disabled={mutation.isPending || preview.isPending}
                maxLength={200}
              />
            </div>
            <Button
              type='button'
              variant='outline'
              disabled={!tradeNo || preview.isPending || mutation.isPending}
              onClick={() => preview.mutate(tradeNo)}
            >
              {t('Preview reversal')}
            </Button>
          </div>
          {currentPreview && (
            <>
              <ReversalSnapshot snapshot={currentPreview.order_snapshot} />
              <p className='text-sm'>
                {t('Top-up ID')}: {currentPreview.top_up_id} · {previewStatus}
              </p>
              <StaticDataTable
                data={currentPreview.commissions}
                getRowKey={(row) => row.id}
                columns={[
                  {
                    id: 'agent',
                    header: t('Agent user ID'),
                    cell: (row) => row.user_id,
                  },
                  {
                    id: 'amount',
                    header: t('Commission amount'),
                    cell: (row) => fmt.money(row.amount_cents),
                  },
                  {
                    id: 'status',
                    header: t('Status'),
                    cell: (row) => <AgentStatus status={row.status} />,
                  },
                ]}
              />
            </>
          )}
          <AgentInput
            control={form.control}
            name='reason'
            label={t('Reversal reason')}
            disabled={mutation.isPending}
            maxLength={500}
          />
          <AgentInput
            control={form.control}
            name='external_reference'
            label={t('External reference')}
            disabled={mutation.isPending}
            maxLength={200}
          />
          <Button
            type='submit'
            variant='destructive'
            disabled={!ready || mutation.isPending}
          >
            {t('Reverse commissions')}
          </Button>
        </form>
      </Form>
      <ConfirmDialog
        open={confirm}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setConfirm(false)
        }}
        title={t('Reverse commissions')}
        desc={t(
          'Reverse every commission for order {{trade}}? This action cannot be undone.',
          { trade: currentPreview?.trade_no ?? '' }
        )}
        disabled={!ready}
        isLoading={mutation.isPending}
        destructive
        handleConfirm={() => {
          if (ready && currentPreview) {
            mutation.mutate({
              ...form.getValues(),
              trade_no: currentPreview.trade_no,
            })
          }
        }}
      />
      <SecureVerificationDialog {...mutation.dialogProps} />
    </div>
  )
}
