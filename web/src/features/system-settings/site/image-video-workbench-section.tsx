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
import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { isValidWorkbenchURLTemplate } from '@/features/image-video-workbench/workbench-url'

import { FormDirtyIndicator } from '../components/form-dirty-indicator'
import { FormNavigationGuard } from '../components/form-navigation-guard'
import {
  SettingsForm,
  SettingsFormGrid,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useSettingsForm } from '../hooks/use-settings-form'
import { useUpdateOption } from '../hooks/use-update-option'

type WorkbenchFormValues = {
  ImageVideoWorkbenchURL: string
}

export function ImageVideoWorkbenchSection({
  defaultValue,
}: {
  defaultValue: string
}) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const schema = z.object({
    ImageVideoWorkbenchURL: z.string().refine(isValidWorkbenchURLTemplate, {
      error: () =>
        t(
          'Enter an HTTPS URL and place {key} or {address} only in query parameter values.'
        ),
    }),
  })
  const { form, handleSubmit, handleReset, isDirty, isSubmitting } =
    useSettingsForm<WorkbenchFormValues>({
      resolver: zodResolver(schema),
      defaultValues: { ImageVideoWorkbenchURL: defaultValue },
      onSubmit: async (_data, changedFields) => {
        for (const [key, value] of Object.entries(changedFields)) {
          await updateOption.mutateAsync({ key, value: String(value).trim() })
        }
      },
    })

  return (
    <>
      <FormNavigationGuard when={isDirty} />
      <SettingsSection title={t('Image & Video Workbench')}>
        <Form {...form}>
          <SettingsForm onSubmit={handleSubmit}>
            <SettingsPageFormActions
              onSave={handleSubmit}
              onReset={handleReset}
              isSaving={isSubmitting || updateOption.isPending}
              isResetDisabled={!isDirty}
            />
            <FormDirtyIndicator isDirty={isDirty} />
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='ImageVideoWorkbenchURL'
                render={({ field }) => (
                  <FormItem className='lg:col-span-2'>
                    <FormLabel>{t('Workbench URL template')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder='https://huabu.ykxai.top/?apiKey={key}&baseUrl={address}'
                        autoComplete='url'
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Use {key} and {address} as query values. Leave blank to hide this sidebar entry.'
                      )}{' '}
                      {t(
                        'The selected API key is sent to this HTTPS site in the URL; configure only a workbench you trust.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <div className='lg:col-span-2'>
                <Alert>
                  <ShieldAlert aria-hidden='true' />
                  <AlertDescription>
                    {t(
                      'A URL query may be recorded by the workbench host or its network providers.'
                    )}
                  </AlertDescription>
                </Alert>
              </div>
            </SettingsFormGrid>
          </SettingsForm>
        </Form>
      </SettingsSection>
    </>
  )
}
