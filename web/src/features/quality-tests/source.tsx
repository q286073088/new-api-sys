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
import { Save } from 'lucide-react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'
import { getServerErrorMessage } from '@/lib/server-error-message'

import {
  qualityRemoteStatus,
  qualityWrite,
  type QualityRead,
  type QualityRemoteStatus,
  type QualitySource,
} from './api'

const sourceSchema = z
  .object({
    mode: z.enum(['local', 'remote']),
    remote_url: z.string().trim(),
    share_enabled: z.boolean(),
  })
  .superRefine((values, context) => {
    if (values.mode !== 'remote') return
    if (!z.url({ protocol: /^https?$/ }).safeParse(values.remote_url).success) {
      context.addIssue({
        code: 'custom',
        path: ['remote_url'],
        message: 'Enter a valid HTTP or HTTPS URL',
      })
      return
    }
    const address = new URL(values.remote_url)
    if (
      address.username ||
      address.password ||
      address.search ||
      address.hash
    ) {
      context.addIssue({
        code: 'custom',
        path: ['remote_url'],
        message:
          'Provide an HTTP or HTTPS source address without credentials, query or fragment',
      })
    }
  })
type SourceValues = z.infer<typeof sourceSchema>

export function QualitySourceForm(props: {
  source: QualitySource
  disabled: boolean
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const form = useForm<SourceValues>({
    resolver: zodResolver(sourceSchema),
    defaultValues: {
      mode: props.source.remote_url ? 'remote' : 'local',
      remote_url: props.source.remote_url,
      share_enabled: props.source.share_enabled,
    },
  })
  const remote = form.watch('mode') === 'remote'
  const save = useMutation({
    mutationKey: ['quality-test-source'],
    onMutate: async () => {
      await Promise.all([
        queryClient.cancelQueries({ queryKey: ['quality-test-source'] }),
        queryClient.cancelQueries({ queryKey: ['quality-tests'] }),
      ])
    },
    mutationFn: (source: QualitySource) =>
      qualityWrite<QualitySource>('/api/quality-tests/source', 'put', source),
    onSuccess: async (source) => {
      await queryClient.cancelQueries({ queryKey: ['quality-test-source'] })
      if (source.remote_url !== props.source.remote_url) {
        await queryClient.cancelQueries({ queryKey: ['quality-tests'] })
        queryClient.removeQueries({ queryKey: ['quality-tests'] })
      }
      queryClient.setQueriesData<QualityRead<QualitySource>>(
        { queryKey: ['quality-test-source'] },
        { data: source }
      )
      form.reset({ ...form.getValues(), ...source })
      toast.success(t('Settings updated successfully'))
      await queryClient.invalidateQueries({ queryKey: ['quality-test-source'] })
    },
    onError: (error) => handleServerError(error),
  })
  return (
    <section
      aria-label={t('Quality test source')}
      className='space-y-4 border-b pb-5'
    >
      <h3 className='font-semibold'>{t('Quality test source')}</h3>
      <Form {...form}>
        <form
          onSubmit={form.handleSubmit((values) =>
            save.mutate({
              remote_url: values.mode === 'remote' ? values.remote_url : '',
              share_enabled: values.mode === 'local' && values.share_enabled,
            })
          )}
        >
          <fieldset
            disabled={props.disabled || save.isPending}
            className='space-y-4'
          >
            <FormField
              control={form.control}
              name='mode'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Source mode')}</FormLabel>
                  <FormControl>
                    <ToggleGroup
                      variant='outline'
                      value={[field.value]}
                      aria-label={t('Source mode')}
                      className='grid w-full max-w-sm grid-cols-2'
                      onValueChange={(values) => {
                        const mode = values[0]
                        if (!mode) return
                        field.onChange(mode)
                        if (mode === 'remote') {
                          form.setValue('share_enabled', false)
                        }
                      }}
                    >
                      <ToggleGroupItem
                        value='local'
                        className='h-auto min-h-9 min-w-0 px-3 py-2 whitespace-normal'
                      >
                        {t('Local tests')}
                      </ToggleGroupItem>
                      <ToggleGroupItem
                        value='remote'
                        className='h-auto min-h-9 min-w-0 px-3 py-2 whitespace-normal'
                      >
                        {t('Remote read')}
                      </ToggleGroupItem>
                    </ToggleGroup>
                  </FormControl>
                </FormItem>
              )}
            />
            {remote ? (
              <FormField
                control={form.control}
                name='remote_url'
                render={({ field }) => (
                  <FormItem className='max-w-xl'>
                    <FormLabel>{t('Remote site address')}</FormLabel>
                    <FormControl>
                      <Input
                        type='url'
                        placeholder='https://example.com'
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            ) : (
              <FormField
                control={form.control}
                name='share_enabled'
                render={({ field }) => (
                  <FormItem className='flex max-w-xl items-center justify-between gap-3'>
                    <FormLabel>
                      {t('Allow other instances to read public results')}
                    </FormLabel>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            )}
            <Button type='submit' disabled={!form.formState.isDirty}>
              <Save className='size-4' aria-hidden='true' />
              {t('Save source settings')}
            </Button>
          </fieldset>
        </form>
      </Form>
    </section>
  )
}

export function QualitySourceStatus(props: {
  remoteUrl: string
  reads: { source?: QualityRemoteStatus; error: unknown }[]
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const sources = props.reads.flatMap((read) => {
    const source = qualityRemoteStatus(read.error) ?? read.source
    return source?.remote_url === props.remoteUrl ? [source] : []
  })
  const lastSuccess = Math.max(
    0,
    ...sources.map((source) => source.last_success_at),
    ...props.reads.map((read) => read.source?.last_success_at ?? 0)
  )
  const failed = props.reads.find((read) => read.error)
  const error =
    sources.find((source) => source.error)?.error ||
    (failed ? getServerErrorMessage(failed.error) : '')
  const stale =
    lastSuccess > 0 &&
    (sources.some((source) => source.stale) || Boolean(failed))
  return (
    <Alert
      variant={error ? 'destructive' : 'default'}
      role={error ? 'alert' : 'status'}
    >
      <AlertTitle className='flex flex-wrap items-center gap-2'>
        <span>{t('Remote')}</span>
        <Badge variant='outline'>{t('Read-only')}</Badge>
        {stale && <Badge variant='secondary'>{t('Stale data')}</Badge>}
        <span className='min-w-0 font-normal break-all'>{props.remoteUrl}</span>
      </AlertTitle>
      <AlertDescription className='space-y-1'>
        <div>
          {t('Last successful fetch')}:{' '}
          {lastSuccess ? (
            <time dateTime={new Date(lastSuccess * 1000).toISOString()}>
              {new Date(lastSuccess * 1000).toLocaleString(locale)}
            </time>
          ) : (
            t('Never')
          )}
        </div>
        {error && (
          <div className='break-words'>
            <span className='font-medium'>{t('Read failed')}</span>:{' '}
            <span>{t(error)}</span>
          </div>
        )}
      </AlertDescription>
    </Alert>
  )
}
