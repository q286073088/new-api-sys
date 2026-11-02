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
import {
  Activity,
  Box,
  BrainCircuit,
  ClipboardList,
  CreditCard,
  ReceiptText,
  FileText,
  FlaskConical,
  Key,
  LayoutDashboard,
  ListTodo,
  MessageSquare,
  PanelsTopLeft,
  PlugZap,
  Radio,
  Share2,
  ServerCog,
  Settings,
  ShieldCheck,
  Ticket,
  User,
  Users,
  Wallet,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type { SidebarData } from '@/components/layout/types'
import { useAgentCenterVisible } from '@/features/agents/hooks'
import {
  qualitySourceKey,
  useQualitySource,
  useQualityTests,
} from '@/features/quality-tests/api'
import { useStatus } from '@/hooks/use-status'
import { hasPermission } from '@/lib/admin-permissions'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

/**
 * Root navigation groups for the application sidebar.
 *
 * These are shown when the URL does not match any nested sidebar view
 * registered in `layout/lib/sidebar-view-registry.ts`.
 */
export function useSidebarData(): SidebarData {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const { status } = useStatus()
  const agentCenterVisible = useAgentCenterVisible()
  const canReadQuality = hasPermission(user, 'quality_test', 'read')
  const qualitySource = useQualitySource(false, !!user && !canReadQuality)
  // Navigation only checks local availability; remote reads belong to the page.
  const quality = useQualityTests(
    false,
    !!user && !canReadQuality && qualitySourceKey(qualitySource.data) === '',
    ''
  )
  const workbenchUrl = status?.image_video_workbench_url

  return {
    navGroups: [
      {
        id: 'chat',
        title: t('Chat'),
        items: [
          {
            title: t('Playground'),
            url: '/playground',
            icon: FlaskConical,
          },
          {
            title: t('Chat'),
            icon: MessageSquare,
            type: 'chat-presets',
          },
        ],
      },
      {
        id: 'general',
        title: t('General'),
        items: [
          ...(canReadQuality ||
          qualitySourceKey(qualitySource.data) ||
          quality.data?.length
            ? [
                {
                  title: t('Model quality tests'),
                  url: '/quality-tests' as const,
                  icon: BrainCircuit,
                },
              ]
            : []),
          {
            title: t('Overview'),
            url: '/dashboard/overview',
            icon: Activity,
          },
          {
            title: t('Dashboard'),
            url: '/dashboard/models',
            icon: LayoutDashboard,
          },
          {
            title: t('API Keys'),
            url: '/keys',
            icon: Key,
          },
          ...(typeof workbenchUrl === 'string' && workbenchUrl.trim()
            ? [
                {
                  title: t('Image/video workbench'),
                  url: '/image-video-workbench' as const,
                  icon: PanelsTopLeft,
                },
              ]
            : []),
          {
            title: t('Usage Logs'),
            url: '/usage-logs/common',
            icon: FileText,
          },
          {
            title: t('Audit Logs'),
            url: '/usage-logs/audit',
            icon: ClipboardList,
          },
          {
            title: t('Task Logs'),
            url: '/usage-logs/task',
            activeUrls: ['/usage-logs/drawing'],
            configUrls: ['/usage-logs/drawing', '/usage-logs/task'],
            icon: ListTodo,
          },
        ],
      },
      {
        id: 'personal',
        title: t('Personal'),
        items: [
          {
            title: t('Wallet'),
            url: '/wallet',
            icon: Wallet,
          },
          {
            title: t('Invoice Center'),
            url: '/invoices',
            icon: FileText,
          },
          {
            title: t('Profile'),
            url: '/profile',
            icon: User,
          },
          {
            title: t('Security & Access'),
            url: '/security',
            icon: ShieldCheck,
          },
          ...(agentCenterVisible
            ? [
                {
                  title: t('Agent center'),
                  url: '/agent' as const,
                  icon: Wallet,
                },
              ]
            : []),
          {
            title: t('Referral Rewards'),
            url: '/referrals',
            icon: Share2,
          },
        ],
      },
      {
        id: 'admin',
        title: t('Admin'),
        items: [
          {
            title: t('Agent Management'),
            url: '/agents',
            icon: Users,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('Withdrawal Finance'),
            url: '/withdrawals',
            icon: CreditCard,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('Role management'),
            url: '/roles',
            icon: ShieldCheck,
            requiredRole: ROLE.SUPER_ADMIN,
          },
          {
            title: t('Business Report'),
            url: '/dashboard/business',
            icon: ReceiptText,
          },
          {
            title: t('Channels'),
            url: '/channels',
            icon: Radio,
          },
          {
            title: t('Models'),
            url: '/models',
            icon: Box,
          },
          {
            title: t('Users'),
            url: '/users',
            icon: Users,
          },
          {
            title: t('Order Details'),
            url: '/topup-orders',
            icon: ReceiptText,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('Invoice review'),
            url: '/invoice-review',
            icon: FileText,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('Redemption Codes'),
            url: '/redemption-codes',
            icon: Ticket,
          },
          {
            title: t('Subscriptions'),
            url: '/subscriptions',
            icon: CreditCard,
          },
          {
            title: t('System Info'),
            url: '/system-info',
            icon: ServerCog,
            requiredRole: ROLE.SUPER_ADMIN,
          },
          {
            title: t('Task Plugins'),
            url: '/task-plugins',
            icon: PlugZap,
            requiredRole: ROLE.SUPER_ADMIN,
          },
          {
            title: t('System Settings'),
            url: '/system-settings/site',
            activeUrls: ['/system-settings'],
            icon: Settings,
          },
        ],
      },
    ],
  }
}
