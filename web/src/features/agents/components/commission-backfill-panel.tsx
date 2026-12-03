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
import type { ColumnDef } from '@tanstack/react-table'
import { useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { SecureVerificationDialog } from '@/features/auth/secure-verification'

import {
  backfillCommissions,
  getCommissionBackfillHistory,
  previewCommissionBackfill,
} from '../api'
import { useAgentMutation } from '../hooks'
import { useAgentFormat } from '../lib/format'
import type { BackfillRecord, CommissionBackfillRequest } from '../types'
import { AgentTable } from './agent-table'
import { CommissionBackfillSnapshot } from './commission-backfill-snapshot'
import { AgentInput } from './form-fields'

export function CommissionBackfillPanel() {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const [confirmation, setConfirmation] =
    useState<CommissionBackfillRequest | null>(null)
  const [previewSnapshot, setPreviewSnapshot] = useState<Awaited<
    ReturnType<typeof previewCommissionBackfill>
  > | null>(null)
  const [previewErrorRequestId, setPreviewErrorRequestId] = useState<
    number | null
  >(null)
  const previewRequestId = useRef(0)
  const required = t('This field is required')
  const schema = z.object({
    trade_no: z
      .string()
      .trim()
      .min(1, required)
      .max(255, t('Use at most {{count}} characters.', { count: 255 })),
    reason: z
      .string()
      .trim()
      .min(1, required)
      .max(500, t('Use at most {{count}} characters.', { count: 500 })),
  })
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { trade_no: '', reason: '' },
  })
  const preview = useMutation({
    mutationFn: previewCommissionBackfill,
    retry: false,
    gcTime: 0,
  })
  const mutation = useAgentMutation(backfillCommissions, () => {
    setConfirmation(null)
    previewRequestId.current += 1
    setPreviewSnapshot(null)
    preview.reset()
    form.reset()
  })
  const tradeNo = form.watch('trade_no').trim()
  const reason = form.watch('reason').trim()
  const currentPreview =
    previewSnapshot?.trade_no === tradeNo ? previewSnapshot : undefined
  const ready =
    !!currentPreview?.eligible &&
    !currentPreview.backfill &&
    !currentPreview.blocked_reason &&
    !!currentPreview.preview_hash &&
    !mutation.isPending
  const historyColumns: ColumnDef<BackfillRecord>[] = [
    {
      accessorKey: 'trade_no',
      header: t('Trade number'),
      cell: ({ row }) => (
        <Button
          type='button'
          variant='link'
          size='sm'
          className='h-auto max-w-64 p-0 text-start break-all whitespace-normal'
          disabled={mutation.isPending || preview.isPending}
          onClick={() => {
            setConfirmation(null)
            form.setValue('trade_no', row.original.trade_no)
            form.setValue('reason', '')
            const requestId = ++previewRequestId.current
            setPreviewSnapshot(null)
            setPreviewErrorRequestId(null)
            preview.reset()
            preview.mutate(row.original.trade_no, {
              onSuccess: (snapshot) => {
                if (
                  requestId === previewRequestId.current &&
                  form.getValues('trade_no').trim() === row.original.trade_no
                ) {
                  setPreviewSnapshot(snapshot)
                }
              },
              onError: () => {
                if (requestId === previewRequestId.current) {
                  setPreviewErrorRequestId(requestId)
                }
              },
            })
          }}
        >
          {row.original.trade_no}
        </Button>
      ),
    },
    { accessorKey: 'actor_id', header: t('Executed by') },
    {
      id: 'created',
      header: t('Created At'),
      cell: ({ row }) => fmt.time(row.original.created_at),
    },
    {
      accessorKey: 'reason',
      header: t('Backfill reason'),
      cell: ({ row }) => (
        <span className='break-all whitespace-pre-wrap'>
          {row.original.reason}
        </span>
      ),
    },
  ]
  return (
    <div className='space-y-5'>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Before previewing, set the inviter in user management. Backfills use the invitation path shown below.'
        )}
      </p>
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit((values) => {
            if (ready && currentPreview) {
              setConfirmation({
                trade_no: currentPreview.trade_no,
                preview_hash: currentPreview.preview_hash,
                reason: values.reason,
              })
            }
          })}
        >
          <div className='flex flex-col items-end gap-2 sm:flex-row'>
            <div className='w-full min-w-0 flex-1'>
              <AgentInput
                control={form.control}
                name='trade_no'
                label={t('Trade number')}
                autoComplete='off'
                maxLength={255}
                disabled={mutation.isPending}
                onChange={() => {
                  previewRequestId.current += 1
                  setPreviewSnapshot(null)
                  setPreviewErrorRequestId(null)
                  preview.reset()
                  setConfirmation(null)
                }}
              />
            </div>
            <Button
              type='button'
              variant='outline'
              className='w-full sm:w-auto'
              disabled={!tradeNo || preview.isPending || mutation.isPending}
              onClick={() => {
                setConfirmation(null)
                const requestId = ++previewRequestId.current
                setPreviewSnapshot(null)
                setPreviewErrorRequestId(null)
                preview.reset()
                preview.mutate(tradeNo, {
                  onSuccess: (snapshot) => {
                    if (
                      requestId === previewRequestId.current &&
                      form.getValues('trade_no').trim() === tradeNo
                    ) {
                      setPreviewSnapshot(snapshot)
                    }
                  },
                  onError: () => {
                    if (requestId === previewRequestId.current) {
                      setPreviewErrorRequestId(requestId)
                    }
                  },
                })
              }}
            >
              {preview.isPending
                ? t('Loading preview…')
                : t('Preview backfill')}
            </Button>
          </div>
          {previewErrorRequestId === previewRequestId.current && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Could not load commission preview. Preview the order again.')}
            </p>
          )}
          {currentPreview && (
            <CommissionBackfillSnapshot snapshot={currentPreview} />
          )}
          <AgentInput
            control={form.control}
            name='reason'
            label={t('Backfill reason')}
            maxLength={500}
            disabled={mutation.isPending || !!currentPreview?.backfill}
          />
          <Button type='submit' disabled={!ready || !reason}>
            {t('Backfill commissions')}
          </Button>
        </form>
      </Form>
      <h3 className='font-medium'>{t('Backfill history')}</h3>
      <p className='text-muted-foreground text-sm'>
        {t('Select an order to view its frozen backfill snapshot.')}
      </p>
      <AgentTable
        name='commission-backfills'
        columns={historyColumns}
        fetchPage={getCommissionBackfillHistory}
      />
      <ConfirmDialog
        open={confirmation !== null}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setConfirmation(null)
        }}
        title={t('Confirm commission backfill')}
        desc={t(
          'Backfill the previewed rewards for order {{trade}}? Reason: {{reason}}',
          {
            trade: confirmation?.trade_no ?? '',
            reason: confirmation?.reason ?? '',
          }
        )}
        disabled={
          !ready ||
          confirmation?.preview_hash !== currentPreview?.preview_hash ||
          confirmation?.trade_no !== tradeNo
        }
        isLoading={mutation.isPending}
        handleConfirm={() => {
          if (
            ready &&
            confirmation &&
            confirmation.preview_hash === currentPreview?.preview_hash &&
            confirmation.trade_no === tradeNo
          ) {
            mutation.mutate(confirmation, {
              onError: () => {
                setConfirmation(null)
                previewRequestId.current += 1
                setPreviewSnapshot(null)
                preview.reset()
              },
            })
          }
        }}
      />
      <SecureVerificationDialog {...mutation.dialogProps} />
    </div>
  )
}
