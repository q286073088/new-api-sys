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
import type { User } from '../types'

/** Stored account identifiers, independent of provider availability. */
export const USER_BINDING_FIELDS = [
  { key: 'email', field: 'email', label: 'Email', statusKey: null },
  {
    key: 'github',
    field: 'github_id',
    label: 'GitHub',
    statusKey: 'github_oauth',
  },
  {
    key: 'discord',
    field: 'discord_id',
    label: 'Discord',
    statusKey: 'discord_oauth',
  },
  {
    key: 'wechat',
    field: 'wechat_id',
    label: 'WeChat',
    statusKey: 'wechat_login',
  },
  { key: 'oidc', field: 'oidc_id', label: 'OIDC', statusKey: 'oidc_enabled' },
  {
    key: 'telegram',
    field: 'telegram_id',
    label: 'Telegram',
    statusKey: 'telegram_oauth',
  },
  {
    key: 'linuxdo',
    field: 'linux_do_id',
    label: 'LinuxDO',
    statusKey: 'linuxdo_oauth',
  },
] as const satisfies ReadonlyArray<{
  key: string
  field: keyof Pick<
    User,
    | 'email'
    | 'github_id'
    | 'discord_id'
    | 'wechat_id'
    | 'oidc_id'
    | 'telegram_id'
    | 'linux_do_id'
  >
  label: string
  statusKey: string | null
}>
