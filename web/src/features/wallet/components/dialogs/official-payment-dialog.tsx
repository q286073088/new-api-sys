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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { customAlphabet } from 'nanoid'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatLocalCurrencyAmount } from '@/lib/currency'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { getServerErrorSources } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  checkoutOfficialPayment,
  getOfficialOrder,
  OfficialPaymentCheckoutError,
  quoteOfficialPayment,
  type OfficialOrder,
  type OfficialPaymentRequest,
} from '../../official-payment-api'
import {
  useOfficialPaymentStore,
  type OfficialPaymentAttempt,
} from '../../official-payment-store'
import { PaymentConfirmDialog } from './payment-confirm-dialog'

// getRandomValues also works where the secure-context-only randomUUID is absent.
// Hex keeps the 128-bit request ID within the server's alphanumeric contract.
const createPaymentRequestID = customAlphabet('0123456789abcdef', 32)

interface Props {
  request: OfficialPaymentRequest | null
  onClose: () => void
  onSuccess: () => void | Promise<void>
  returnOrder?: string
  resume?: boolean
}

export function OfficialPaymentDialog(props: Props) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const queryClient = useQueryClient()
  const [attempt, setAttempt] = useState<OfficialPaymentAttempt | null>(() => {
    const saved = useOfficialPaymentStore.getState().attempt
    if (
      !props.resume ||
      saved?.userID !== useAuthStore.getState().auth.user?.id
    ) {
      return null
    }
    if (props.returnOrder && props.returnOrder !== saved?.tradeNo) return null
    return saved
  })
  const [order, setOrder] = useState<OfficialOrder | null>(null)
  const [restoredOrder, setRestoredOrder] = useState(
    props.returnOrder ?? attempt?.tradeNo ?? ''
  )
  const notified = useRef('')
  const dismissed = useRef(new Set<string>())
  const request = attempt?.request ?? props.request
  const blocked = /MicroMessenger/i.test(navigator.userAgent)
  const tradeNo = order?.trade_no || restoredOrder
  const quote = useQuery({
    queryKey: ['official-payment-quote', request],
    queryFn: () => {
      if (!request) throw new Error('No payment request')
      return quoteOfficialPayment(request)
    },
    enabled: !!request && !attempt && !tradeNo && !blocked,
    staleTime: 0,
  })
  const status = useQuery({
    queryKey: ['official-payment-order', tradeNo],
    queryFn: () => getOfficialOrder(tradeNo),
    enabled: !!tradeNo,
    refetchInterval: (query) =>
      query.state.data?.status === 'pending' ? 3000 : false,
    refetchIntervalInBackground: false,
  })
  const current = status.data ?? order
  const checkout = useMutation({
    mutationFn: (pending: OfficialPaymentAttempt) =>
      checkoutOfficialPayment(
        pending.request,
        pending.quote,
        pending.requestID
      ),
    onSuccess: (result, pending) => {
      if (dismissed.current.has(pending.requestID)) return
      setOrder(result)
      queryClient.setQueryData(
        ['official-payment-order', result.trade_no],
        result
      )
      const saved = { ...pending, tradeNo: result.trade_no }
      setAttempt(saved)
      useOfficialPaymentStore.getState().save(saved)
      if (
        result.status === 'pending' &&
        result.action === 'redirect' &&
        result.payment_url
      ) {
        // Browser navigation hands off to the provider; it is not app routing.
        window.location.assign(result.payment_url)
      }
    },
    onError: (error, pending) => {
      if (dismissed.current.has(pending.requestID)) return
      if (error instanceof OfficialPaymentCheckoutError) {
        setOrder(error.order)
        queryClient.setQueryData(
          ['official-payment-order', error.order.trade_no],
          error.order
        )
        const saved = { ...pending, tradeNo: error.order.trade_no }
        setAttempt(saved)
        useOfficialPaymentStore.getState().save(saved)
      }
      handleServerError(error, t('Payment request failed'))
      // Only a definite quote rejection allows a new confirmation. A network
      // error must retain the exact original request, even across reloads.
      if (
        getServerErrorSources(error).some(
          (source) => source.code === 'PAYMENT_QUOTE_CHANGED'
        )
      ) {
        setAttempt(null)
        useOfficialPaymentStore.getState().save(null)
      }
    },
  })
  const sync = useMutation({
    mutationFn: (number: string) => getOfficialOrder(number, true),
    onSuccess: (result) => {
      if (dismissed.current.has(result.trade_no)) return
      setOrder(result)
      queryClient.setQueryData(
        ['official-payment-order', result.trade_no],
        result
      )
    },
  })
  const syncOrder = sync.mutate
  useEffect(() => {
    if (restoredOrder) syncOrder(restoredOrder)
  }, [restoredOrder, syncOrder])
  const onSuccess = props.onSuccess
  useEffect(() => {
    if (
      current?.status !== 'success' ||
      notified.current === current.trade_no
    ) {
      return
    }
    notified.current = current.trade_no
    useOfficialPaymentStore.getState().save(null)
    toast.success(t('Payment successful'))
    void queryClient.invalidateQueries({ queryKey: ['billing-history'] })
    void queryClient.invalidateQueries({ queryKey: ['referral-summary'] })
    void onSuccess()
  }, [current, onSuccess, queryClient, t])

  const close = () => {
    if (tradeNo) dismissed.current.add(tradeNo)
    if (attempt) dismissed.current.add(attempt.requestID)
    setOrder(null)
    setAttempt(null)
    setRestoredOrder('')
    useOfficialPaymentStore.getState().save(null)
    props.onClose()
  }
  const confirm = () => {
    let pending = attempt
    if (!pending && request && quote.data) {
      pending = {
        request,
        quote: quote.data,
        requestID: createPaymentRequestID(),
        userID: useAuthStore.getState().auth.user?.id ?? 0,
      }
      setAttempt(pending)
      useOfficialPaymentStore.getState().save(pending)
    }
    if (pending) checkout.mutate(pending)
  }
  const name =
    request?.provider === 'alipay_official' ||
    current?.provider === 'alipay_official'
      ? t('Official Alipay')
      : t('Official WeChat Pay')
  if (blocked && request && !tradeNo) {
    return (
      <Dialog
        open
        title={name}
        onOpenChange={(open) => {
          if (!open) close()
        }}
      >
        <p>{t('Open this page in an external browser to pay')}</p>
        <CopyButton
          value={window.location.href}
          size='default'
          variant='outline'
        >
          {t('Copy link')}
        </CopyButton>
      </Dialog>
    )
  }
  if (!tradeNo && request && quote.isError && !attempt) {
    return (
      <Dialog
        open
        title={name}
        onOpenChange={(open) => {
          if (!open) close()
        }}
        footer={
          <>
            <Button variant='outline' onClick={close}>
              {t('Cancel')}
            </Button>
            <Button onClick={() => void quote.refetch()}>{t('Retry')}</Button>
          </>
        }
      >
        <p role='alert'>{t('Unable to calculate payment amount')}</p>
      </Dialog>
    )
  }
  if (!tradeNo) {
    const confirmedQuote = attempt?.quote ?? quote.data
    return (
      <PaymentConfirmDialog
        open={!!request}
        onOpenChange={(open) => {
          if (!open && !checkout.isPending) close()
        }}
        onConfirm={confirm}
        topupAmount={request?.amount ?? 0}
        paymentAmount={(confirmedQuote?.total_cents ?? 0) / 100}
        paymentMethod={{ type: request?.provider ?? '', name }}
        calculating={!confirmedQuote && (quote.isPending || quote.isFetching)}
        processing={checkout.isPending}
        confirmDisabled={!confirmedQuote || (!attempt && quote.isFetching)}
        purchaseTitle={
          request?.kind === 'subscription' ? t('Subscription Plans') : undefined
        }
        paymentCurrency='CNY'
      />
    )
  }
  return (
    <Dialog
      open
      title={name}
      onOpenChange={(open) => {
        if (!open) close()
      }}
      contentClassName='sm:max-w-md'
      footer={
        <>
          <Button variant='outline' onClick={close}>
            {t('Close')}
          </Button>
          {current?.status === 'pending' &&
            (!current.payment_url || current.action === 'redirect') &&
            attempt && (
              <Button disabled={checkout.isPending} onClick={confirm}>
                {t('Retry payment')}
              </Button>
            )}
          {current?.status === 'pending' && (
            <Button
              disabled={sync.isPending}
              onClick={() => sync.mutate(tradeNo)}
            >
              {t('I have paid, refresh status')}
            </Button>
          )}
        </>
      }
    >
      <div className='flex flex-col items-center gap-4' aria-live='polite'>
        {current && (
          <p className='text-2xl font-semibold'>
            CNY{' '}
            {formatLocalCurrencyAmount(current.total_cents / 100, {
              digitsLarge: 2,
              digitsSmall: 2,
              abbreviate: false,
              showSymbol: false,
              locale,
            })}
          </p>
        )}
        {current?.status === 'pending' &&
          current.action === 'qrcode' &&
          current.payment_url && (
            <div className='rounded-lg bg-white p-4'>
              <QRCodeSVG
                value={current.payment_url}
                size={224}
                title={t('Scan with WeChat to pay')}
              />
            </div>
          )}
        {current?.status === 'pending' && (
          <p>{t('Waiting for payment confirmation')}</p>
        )}
        {current?.status === 'success' && <p>{t('Payment successful')}</p>}
        {current?.status === 'expired' && <p>{t('Payment order expired')}</p>}
        {status.isError && (
          <p role='alert'>{t('Unable to load payment status')}</p>
        )}
        {current?.status === 'pending' && (
          <p className='text-muted-foreground text-sm'>
            {t('Expires at')}: {formatTimestampToDate(current.expires_at)}
          </p>
        )}
        <div className='flex items-center gap-2 text-xs'>
          <span>{tradeNo}</span>
          <CopyButton value={tradeNo} />
        </div>
      </div>
    </Dialog>
  )
}
