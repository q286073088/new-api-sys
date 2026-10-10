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
import { Download01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMutation } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { exportCsv, type CsvExportOptions } from '@/lib/csv-export'
import { handleServerError } from '@/lib/handle-server-error'

type CsvExportButtonProps<T> = Omit<CsvExportOptions<T>, 'signal'> & {
  disabled?: boolean
}

export function CsvExportButton<T>(props: CsvExportButtonProps<T>) {
  const { t } = useTranslation()
  const controller = useRef<AbortController | null>(null)
  useEffect(() => () => controller.current?.abort(), [])

  const mutation = useMutation({
    mutationFn: async () => {
      const activeController = new AbortController()
      controller.current = activeController
      try {
        return await exportCsv({
          filename: props.filename,
          columns: props.columns,
          fetchRecords: props.fetchRecords,
          signal: activeController.signal,
        })
      } finally {
        controller.current = null
      }
    },
    onSuccess: (count) => {
      if (count === 0) {
        toast.info(t('No matching records to export'))
        return
      }
      toast.success(t('Exported {{count}} records', { count }))
    },
    onError: (error) => handleServerError(error, t('Failed to export data')),
  })

  return (
    <Button
      variant='outline'
      disabled={props.disabled || mutation.isPending}
      aria-busy={mutation.isPending}
      title={t('Export all records matching the current filters')}
      onClick={() => {
        if (!mutation.isPending && !controller.current) mutation.mutate()
      }}
    >
      {mutation.isPending ? (
        <Spinner data-icon='inline-start' aria-hidden='true' />
      ) : (
        <HugeiconsIcon
          icon={Download01Icon}
          data-icon='inline-start'
          aria-hidden='true'
        />
      )}
      {mutation.isPending ? t('Exporting...') : t('Export CSV')}
    </Button>
  )
}
