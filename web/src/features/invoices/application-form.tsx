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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { handleServerError } from '@/lib/handle-server-error'

import { createInvoice, type InvoiceOrder, type InvoiceRequest } from './api'
import { formatInvoiceAmount } from './format'
import {
  invoiceApplicationSchema,
  type InvoiceFormValues,
} from './lib/application-schema'
import { InvoiceOrderPicker } from './order-picker'

export function InvoiceApplicationForm(props: {
  userId: number | undefined
  availableAmountCents: number
  onSubmitted: () => void
}) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState<Record<number, InvoiceOrder>>({})
  const selectedOrders = Object.values(selected)
  const amountCents = selectedOrders.reduce(
    (sum, order) => sum + order.amount_cents,
    0
  )
  const schema = invoiceApplicationSchema(t)
  const form = useForm<InvoiceFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      type: 'general',
      title: '',
      tax_number: '',
      address: '',
      phone: '',
      bank_name: '',
      bank_account: '',
      email: '',
    },
  })
  const type = form.watch('type')
  const mutation = useMutation({
    mutationFn: createInvoice,
    onSuccess: async () => {
      toast.success(t('Invoice application submitted'))
      setSelected({})
      props.onSubmitted()
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: ['invoice-summary', props.userId],
        }),
        queryClient.invalidateQueries({ queryKey: ['invoices', props.userId] }),
        queryClient.invalidateQueries({
          queryKey: ['invoice-eligible-orders', props.userId],
        }),
      ])
    },
    onError: (error) => {
      handleServerError(error, t('Failed to submit invoice application'))
      void queryClient.invalidateQueries({
        queryKey: ['invoice-eligible-orders', props.userId],
      })
    },
  })
  const submit = form.handleSubmit((values) => {
    if (selectedOrders.length === 0) {
      toast.error(t('Select at least one eligible order'))
      return
    }
    if (amountCents > props.availableAmountCents) {
      toast.error(
        t('The selected orders exceed your available invoice amount.')
      )
      return
    }
    const payload: InvoiceRequest = {
      ...values,
      order_ids: selectedOrders.map((order) => order.topup_id),
    }
    mutation.mutate(payload)
  })
  const fields = [
    { name: 'title', label: t('Invoice title') },
    { name: 'tax_number', label: t('Tax number') },
    { name: 'email', label: t('Recipient email') },
    ...(type === 'special'
      ? ([
          { name: 'address', label: t('Address') },
          { name: 'phone', label: t('Phone') },
          { name: 'bank_name', label: t('Bank name') },
          { name: 'bank_account', label: t('Bank account') },
        ] as const)
      : []),
  ] as const
  return (
    <Card data-card-hover='false'>
      <CardHeader className='pb-3'>
        <CardTitle className='text-base'>
          {t('Submit invoice application')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <form className='space-y-5' onSubmit={(event) => void submit(event)}>
          <fieldset disabled={mutation.isPending} className='min-w-0 space-y-5'>
            <div className='flex flex-wrap gap-2'>
              <Button
                type='button'
                variant={type === 'general' ? 'default' : 'outline'}
                aria-pressed={type === 'general'}
                onClick={() => form.setValue('type', 'general')}
              >
                {t('General invoice (1% tax)')}
              </Button>
              <Button
                type='button'
                variant={type === 'special' ? 'default' : 'outline'}
                aria-pressed={type === 'special'}
                onClick={() => form.setValue('type', 'special')}
              >
                {t('Special invoice (6% tax)')}
              </Button>
            </div>
            {type === 'special' && (
              <p className='border-destructive/30 bg-destructive/5 text-destructive rounded-lg border px-3 py-2 text-sm'>
                {t(
                  'Special invoices require an additional 5% tax paid offline before approval.'
                )}
              </p>
            )}
            <InvoiceOrderPicker
              userId={props.userId}
              selected={selected}
              disabled={mutation.isPending}
              onToggle={(order, checked) =>
                setSelected((current) => {
                  const next = { ...current }
                  if (checked) next[order.topup_id] = order
                  else delete next[order.topup_id]
                  return next
                })
              }
            />
            <div className='flex flex-wrap items-center justify-between gap-2 text-sm'>
              <span aria-live='polite'>
                {t('Selected orders: {{count}}', {
                  count: selectedOrders.length,
                })}
              </span>
              <Button
                type='button'
                variant='ghost'
                size='sm'
                disabled={selectedOrders.length === 0 || mutation.isPending}
                onClick={() => setSelected({})}
              >
                {t('Clear selection')}
              </Button>
            </div>
            <div className='grid grid-cols-1 gap-4 md:grid-cols-2'>
              <div className='space-y-1.5'>
                <Label htmlFor='invoice-amount'>{t('Amount (CNY)')}</Label>
                <Input
                  id='invoice-amount'
                  readOnly
                  value={formatInvoiceAmount(amountCents, i18n.language)}
                />
                {amountCents > props.availableAmountCents && (
                  <p role='alert' className='text-destructive text-sm'>
                    {t(
                      'The selected orders exceed your available invoice amount.'
                    )}
                  </p>
                )}
              </div>
              {fields.map((field) => (
                <div key={field.name} className='space-y-1.5'>
                  <Label htmlFor={`invoice-${field.name}`}>{field.label}</Label>
                  <Input
                    id={`invoice-${field.name}`}
                    type={field.name === 'email' ? 'email' : 'text'}
                    placeholder={
                      field.name === 'email'
                        ? t('Uses your registered email by default')
                        : undefined
                    }
                    aria-invalid={!!form.formState.errors[field.name]}
                    aria-describedby={
                      form.formState.errors[field.name]
                        ? `invoice-error-${field.name}`
                        : undefined
                    }
                    {...form.register(field.name)}
                  />
                  {form.formState.errors[field.name] && (
                    <p
                      id={`invoice-error-${field.name}`}
                      className='text-destructive text-sm'
                      role='alert'
                    >
                      {form.formState.errors[field.name]?.message}
                    </p>
                  )}
                </div>
              ))}
            </div>
          </fieldset>
          <div className='flex justify-end'>
            <Button
              type='submit'
              disabled={
                mutation.isPending ||
                selectedOrders.length === 0 ||
                amountCents > props.availableAmountCents
              }
            >
              {mutation.isPending
                ? t('Submitting...')
                : t('Submit invoice application')}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
