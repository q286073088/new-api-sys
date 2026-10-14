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
import { useQuery } from '@tanstack/react-query'
import {
  ExternalLink,
  PanelsTopLeft,
  RotateCw,
  ShieldAlert,
  X,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { fetchTokenKey, getApiKeys } from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import type { ApiKey } from '@/features/keys/types'
import { useStatus } from '@/hooks/use-status'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  buildWorkbenchURL,
  hasWorkbenchKeyPlaceholder,
  isExternalWorkbenchURL,
  isValidWorkbenchURLTemplate,
} from './workbench-url'

async function getEnabledApiKeys(): Promise<ApiKey[]> {
  const firstPage = await getApiKeys({ p: 1, size: 100 })
  if (!firstPage.success || !firstPage.data) {
    throw createServerError(firstPage, 'Failed to load API keys')
  }

  const keys = [...firstPage.data.items]
  const pageCount = Math.ceil(firstPage.data.total / firstPage.data.page_size)
  for (let page = 2; page <= pageCount; page += 1) {
    const result = await getApiKeys({ p: page, size: 100 })
    if (!result.success || !result.data) {
      throw createServerError(result, 'Failed to load API keys')
    }
    keys.push(...result.data.items)
  }

  return keys.filter((key) => key.status === API_KEY_STATUS.ENABLED)
}

export function ImageVideoWorkbenchPage() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const [selectedKeyId, setSelectedKeyId] = useState('')
  const [frame, setFrame] = useState<{ template: string; url: string } | null>(
    null
  )
  const [isOpening, setIsOpening] = useState(false)
  const [keyError, setKeyError] = useState(false)
  const [workbenchError, setWorkbenchError] = useState(false)
  const template =
    typeof status?.image_video_workbench_url === 'string'
      ? status.image_video_workbench_url.trim()
      : ''
  const needsKey = hasWorkbenchKeyPlaceholder(template)
  const keysQuery = useQuery({
    queryKey: ['image-video-workbench', 'api-keys', userId],
    queryFn: getEnabledApiKeys,
    enabled: needsKey,
  })
  const serverAddress =
    (typeof status?.server_address === 'string' &&
      status.server_address.trim()) ||
    (typeof window === 'undefined' ? '' : window.location.origin)

  const openWorkbench = async () => {
    setKeyError(false)
    setWorkbenchError(false)
    setIsOpening(true)
    setFrame(null)
    try {
      let key: string | undefined
      if (needsKey) {
        const selected = keysQuery.data?.find(
          (item) => String(item.id) === selectedKeyId
        )
        if (!selected) {
          setKeyError(true)
          return
        }
        const response = await fetchTokenKey(selected.id)
        if (!response.success || !response.data?.key) {
          setKeyError(true)
          return
        }
        key = `sk-${response.data.key}`
      }

      const url = buildWorkbenchURL(template, {
        key,
        address: serverAddress,
      })
      if (!isExternalWorkbenchURL(url, window.location.origin)) {
        setWorkbenchError(true)
        return
      }
      setFrame({ template, url })
    } catch {
      setKeyError(true)
    } finally {
      setIsOpening(false)
    }
  }

  if (!template) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Image/video workbench')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <EmptyState
            icon={PanelsTopLeft}
            title={t('Workbench is not configured.')}
            description={t(
              'Ask an administrator to configure the workbench URL in site settings.'
            )}
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  if (!isValidWorkbenchURLTemplate(template)) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Image/video workbench')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <ErrorState
            title={t('Invalid workbench URL')}
            description={t(
              'Ask an administrator to correct the workbench URL in site settings.'
            )}
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  if (needsKey && keysQuery.isPending) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Image/video workbench')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <LoadingState message={t('Loading...')} />
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  if (needsKey && keysQuery.isError) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Image/video workbench')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <ErrorState
            title={t('Failed to load API keys')}
            description={keysQuery.error.message}
            onRetry={() => void keysQuery.refetch()}
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  const currentFrame = frame?.template === template ? frame : null
  const enabledKeys = keysQuery.data ?? []

  return (
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>
        {t('Image/video workbench')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        {currentFrame && (
          <Button
            size='sm'
            variant='outline'
            onClick={() => setFrame(null)}
            aria-label={t('Close workbench')}
            title={t('Close workbench')}
          >
            <X />
          </Button>
        )}
        {currentFrame && (
          <Button
            size='sm'
            variant='outline'
            onClick={() => void openWorkbench()}
            disabled={isOpening || (needsKey && !selectedKeyId)}
            aria-label={t('Reload workbench')}
            title={t('Reload workbench')}
          >
            <RotateCw />
          </Button>
        )}
        {!currentFrame && (
          <Button
            size='sm'
            onClick={() => void openWorkbench()}
            disabled={isOpening || (needsKey && !selectedKeyId)}
          >
            <ExternalLink data-icon='inline-start' />
            {t('Open workbench')}
          </Button>
        )}
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex h-full min-h-0 flex-col gap-3'>
          {needsKey && (
            <div className='flex shrink-0 flex-wrap items-end gap-3'>
              <div className='grid w-full min-w-0 gap-2 sm:w-80'>
                <Label htmlFor='workbench-api-key'>{t('API key')}</Label>
                <NativeSelect
                  id='workbench-api-key'
                  className='w-full'
                  value={selectedKeyId}
                  disabled={isOpening}
                  onChange={(event) => {
                    setSelectedKeyId(event.target.value)
                    setFrame(null)
                    setKeyError(false)
                  }}
                >
                  <NativeSelectOption value=''>
                    {t('Select an API key')}
                  </NativeSelectOption>
                  {enabledKeys.map((key) => (
                    <NativeSelectOption key={key.id} value={String(key.id)}>
                      {key.name} · {key.key}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </div>
              {enabledKeys.length === 0 && (
                <p className='text-muted-foreground pb-1 text-sm'>
                  {t('No enabled API keys are available.')}
                </p>
              )}
            </div>
          )}
          {needsKey && (
            <Alert className='shrink-0'>
              <ShieldAlert aria-hidden='true' />
              <AlertDescription>
                {t(
                  'Opening this workbench sends the selected API key to the configured site in the URL query string.'
                )}
              </AlertDescription>
            </Alert>
          )}
          {keyError && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Unable to retrieve the selected API key.')}
            </p>
          )}
          {workbenchError && (
            <p role='alert' className='text-destructive text-sm'>
              {t(
                'Workbench must be hosted on a different origin than this site.'
              )}
            </p>
          )}
          {currentFrame ? (
            <iframe
              key={currentFrame.url}
              src={currentFrame.url}
              title={t('Image/video workbench')}
              className='min-h-0 w-full flex-1 border-0'
              referrerPolicy='no-referrer'
              /* oxlint-disable-next-line react/iframe-missing-sandbox -- Cross-origin workbenches require storage; same-origin targets are rejected. */
              sandbox='allow-forms allow-scripts allow-same-origin allow-downloads'
              allow='clipboard-read; clipboard-write; fullscreen'
              allowFullScreen
            />
          ) : (
            <EmptyState
              className='min-h-0 flex-1'
              icon={PanelsTopLeft}
              title={t('Workbench is ready')}
              description={
                needsKey
                  ? t('Choose an API key, then open the workbench.')
                  : t('Open the configured workbench here.')
              }
            />
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
