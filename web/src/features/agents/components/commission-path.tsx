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
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'

import { useAgentFormat } from '../lib/format'
import { parseAgentPath } from '../lib/values'

export function CommissionPath(props: { snapshot: string }) {
  const { t } = useTranslation()
  const fmt = useAgentFormat()
  const nodes = parseAgentPath(props.snapshot)
  return (
    <div>
      <h3 className='mb-2 font-medium'>
        {t('Commission path (nearest first)')}
      </h3>
      {nodes ? (
        <StaticDataTable
          data={nodes}
          getRowKey={(_, index) => index}
          columns={[
            { id: 'user', header: t('User ID'), cell: (node) => node.user_id },
            {
              id: 'level',
              header: t('Level ID'),
              cell: (node) => node.level_id,
            },
            {
              id: 'rate',
              header: t('Commission rate'),
              cell: (node) => fmt.rate(node.rate_bps),
            },
            {
              id: 'active',
              header: t('Status'),
              cell: (node) => (node.active ? t('Enabled') : t('Disabled')),
            },
          ]}
        />
      ) : (
        <p role='status' className='text-muted-foreground text-sm'>
          {t('The recorded commission path is unavailable.')}
        </p>
      )}
    </div>
  )
}
