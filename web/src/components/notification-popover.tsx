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
import { Bell } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

interface NotificationPopoverProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  unreadCount: number
  className?: string
}

// Compatibility name for the shared bell entry point. The header owns the
// single ConsoleAnnouncementDialog used by manual, dashboard and automatic opens.
export function NotificationPopover(props: NotificationPopoverProps) {
  const { t } = useTranslation()
  return (
    <Button
      variant='ghost'
      size='icon'
      className={cn('relative size-9', props.className)}
      aria-label={t('Notifications')}
      aria-haspopup='dialog'
      aria-expanded={props.open}
      onClick={() => props.onOpenChange(true)}
    >
      <Bell className='size-[1.2rem]' />
      {props.unreadCount > 0 && (
        <Badge
          variant='destructive'
          className='absolute -top-1 -right-1 flex h-5 min-w-5 items-center justify-center px-1 text-[10px] font-semibold tabular-nums'
        >
          {props.unreadCount > 99 ? '99+' : formatNumber(props.unreadCount)}
        </Badge>
      )}
    </Button>
  )
}
