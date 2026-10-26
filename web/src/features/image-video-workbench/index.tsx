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
import { ExternalLink, PanelsTopLeft } from 'lucide-react'
import { useEffect, useState } from 'react'
import { preconnect } from 'react-dom'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { Main } from '@/components/layout/components/main'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { fetchTokenKey, getApiKeys } from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import type { ApiKey } from '@/features/keys/types'
import { useStatus } from '@/hooks/use-status'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { useWorkbenchPreferencesStore } from '@/stores/workbench-preferences-store'

import {
  buildWorkbenchURL,
  buildWorkbenchResumeURL,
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
  const { status } = useStatus()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const template =
    typeof status?.image_video_workbench_url === 'string'
      ? status.image_video_workbench_url.trim()
      : ''
  const serverAddress =
    (typeof status?.server_address === 'string' &&
      status.server_address.trim()) ||
    (typeof window === 'undefined' ? '' : window.location.origin)

  const scope = JSON.stringify([userId, template, serverAddress])

  return (
    <ImageVideoWorkbench
      key={scope}
      scope={scope}
      userId={userId}
      template={template}
      serverAddress={serverAddress}
    />
  )
}

function ImageVideoWorkbench(props: {
  scope: string
  userId: number | undefined
  template: string
  serverAddress: string
}) {
  const { t } = useTranslation()
  const rememberedKeyId = useWorkbenchPreferencesStore(
    (state) => state.selections[props.scope]
  )
  const rememberKey = useWorkbenchPreferencesStore((state) => state.rememberKey)
  const forgetKey = useWorkbenchPreferencesStore((state) => state.forgetKey)
  const canResume = useWorkbenchPreferencesStore(
    (state) => !!rememberedKeyId && state.activeScope === props.scope
  )
  const [selectedKeyId, setSelectedKeyId] = useState(
    rememberedKeyId ? String(rememberedKeyId) : ''
  )
  const [openRequested, setOpenRequested] = useState(!!rememberedKeyId)
  const [openVersion, setOpenVersion] = useState(0)
  const [loadedFrameVersion, setLoadedFrameVersion] = useState<number | null>(
    null
  )
  const [openingError, setOpeningError] = useState('')
  const template = props.template
  const needsKey = hasWorkbenchKeyPlaceholder(template)
  const validTemplate = !!template && isValidWorkbenchURLTemplate(template)
  const keysQuery = useQuery({
    queryKey: ['image-video-workbench', 'api-keys', props.userId],
    queryFn: getEnabledApiKeys,
    enabled: needsKey && !canResume && validTemplate && props.userId != null,
  })
  const frameQuery = useQuery({
    queryKey: [
      'image-video-workbench',
      'frame',
      props.scope,
      selectedKeyId,
      openVersion,
    ],
    enabled:
      openRequested &&
      validTemplate &&
      props.userId != null &&
      (!needsKey ||
        canResume ||
        (keysQuery.isSuccess && !keysQuery.isFetching)),
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
    refetchOnMount: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    meta: { errorToast: false },
    queryFn: async () => {
      if (!isExternalWorkbenchURL(template, window.location.origin)) {
        throw new Error(
          'Workbench must be hosted on a different origin than this site.'
        )
      }
      if (canResume) {
        // The embedded workbench owns subsequent credential changes.
        return { url: buildWorkbenchResumeURL(template), keyId: undefined }
      }
      let key: string | undefined
      let keyId: number | undefined
      if (needsKey) {
        const selected = keysQuery.data?.find(
          (item) => String(item.id) === selectedKeyId
        )
        if (!selected) {
          throw new Error('Unable to retrieve the selected API key.')
        }
        const response = await fetchTokenKey(selected.id)
        if (!response.success || !response.data?.key) {
          throw new Error('Unable to retrieve the selected API key.')
        }
        key = `sk-${response.data.key}`
        keyId = selected.id
      }

      const url = buildWorkbenchURL(template, {
        key,
        address: props.serverAddress,
      })
      return { url, keyId }
    },
  })

  useEffect(() => {
    if (!frameQuery.isError) return
    setOpeningError(frameQuery.error.message)
    forgetKey(props.scope)
    setOpenRequested(false)
    setSelectedKeyId('')
  }, [frameQuery.isError, frameQuery.error, forgetKey, props.scope])

  const openWorkbench = () => {
    setOpeningError('')
    setOpenVersion((version) => version + 1)
    setOpenRequested(true)
  }

  if (
    validTemplate &&
    isExternalWorkbenchURL(template, window.location.origin)
  ) {
    preconnect(new URL(template).origin)
  }

  if (!template) {
    return (
      <Main className='items-center justify-center overflow-auto p-4'>
        <EmptyState
          icon={PanelsTopLeft}
          title={t('Workbench is not configured.')}
          description={t(
            'Ask an administrator to configure the workbench URL in site settings.'
          )}
        />
      </Main>
    )
  }

  if (!isValidWorkbenchURLTemplate(template)) {
    return (
      <Main className='items-center justify-center overflow-auto p-4'>
        <ErrorState
          title={t('Invalid workbench URL')}
          description={t(
            'Ask an administrator to correct the workbench URL in site settings.'
          )}
        />
      </Main>
    )
  }

  if (needsKey && !canResume && keysQuery.isPending) {
    return (
      <Main className='items-center justify-center' aria-busy='true'>
        <div role='status' aria-live='polite'>
          <LoadingState message={t('Loading...')} />
        </div>
      </Main>
    )
  }

  if (needsKey && !canResume && keysQuery.isError) {
    return (
      <Main className='items-center justify-center overflow-auto p-4'>
        <ErrorState
          title={t('Failed to load API keys')}
          description={keysQuery.error.message}
          onRetry={() => void keysQuery.refetch()}
        />
      </Main>
    )
  }

  const currentFrame = openRequested ? frameQuery.data : null
  const isOpening = openRequested && frameQuery.isPending
  const isFrameLoading = !!currentFrame && loadedFrameVersion !== openVersion
  const isLoading = isOpening || isFrameLoading
  const enabledKeys = keysQuery.data ?? []

  return (
    <Main className='bg-background relative' aria-busy={isLoading}>
      {currentFrame && (
        <iframe
          key={openVersion}
          src={currentFrame.url}
          title={t('Image/video workbench')}
          aria-hidden={isFrameLoading}
          className={cn(
            'min-h-0 w-full flex-1 border-0',
            isFrameLoading && 'invisible'
          )}
          referrerPolicy='no-referrer'
          /* oxlint-disable-next-line react/iframe-missing-sandbox -- Cross-origin workbenches require storage; same-origin targets are rejected. */
          sandbox='allow-forms allow-scripts allow-same-origin allow-downloads allow-popups'
          allow='clipboard-read; clipboard-write; fullscreen'
          allowFullScreen
          onLoad={() => {
            setLoadedFrameVersion(openVersion)
            if (currentFrame.keyId) {
              rememberKey(props.scope, currentFrame.keyId)
            }
          }}
        />
      )}
      {isLoading && (
        <div
          role='status'
          aria-live='polite'
          className='bg-background absolute inset-0 z-10 flex items-center justify-center'
        >
          <LoadingState size='lg' message={t('Loading...')} />
        </div>
      )}
      {!currentFrame && !isOpening && (
        <div className='flex min-h-0 flex-1 items-center justify-center overflow-auto p-4'>
          <EmptyState
            className='min-h-0'
            icon={PanelsTopLeft}
            title={t('Workbench is ready')}
            description={
              needsKey && !rememberedKeyId
                ? t('Please select the API key you want to use first')
                : undefined
            }
            action={
              <div className='flex w-full flex-col items-center gap-4'>
                {needsKey && !rememberedKeyId && (
                  <div className='grid w-full min-w-0 gap-2 text-start'>
                    <Label htmlFor='workbench-api-key'>{t('API key')}</Label>
                    <NativeSelect
                      id='workbench-api-key'
                      className='w-full'
                      value={selectedKeyId}
                      onChange={(event) => {
                        setSelectedKeyId(event.target.value)
                        setOpeningError('')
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
                    {enabledKeys.length === 0 && (
                      <p className='text-muted-foreground text-sm'>
                        {t('No enabled API keys are available.')}
                      </p>
                    )}
                  </div>
                )}
                {openingError && (
                  <p role='alert' className='text-destructive text-sm'>
                    {openingError ===
                    'Workbench must be hosted on a different origin than this site.'
                      ? t(
                          'Workbench must be hosted on a different origin than this site.'
                        )
                      : t('Unable to retrieve the selected API key.')}
                  </p>
                )}
                <Button
                  onClick={openWorkbench}
                  disabled={needsKey && !selectedKeyId}
                >
                  <ExternalLink data-icon='inline-start' />
                  {t('Open workbench')}
                </Button>
              </div>
            }
          />
        </div>
      )}
    </Main>
  )
}
