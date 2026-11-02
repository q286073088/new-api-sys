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
import type { TFunction } from 'i18next'
import { z } from 'zod'

export function invoiceApplicationSchema(t: TFunction) {
  return z
    .object({
      type: z.enum(['general', 'special']),
      title: z
        .string()
        .trim()
        .min(1, t('This field is required'))
        .max(255, t('Use at most {{count}} characters.', { count: 255 })),
      tax_number: z
        .string()
        .trim()
        .max(64, t('Use at most {{count}} characters.', { count: 64 })),
      address: z
        .string()
        .trim()
        .max(500, t('Use at most {{count}} characters.', { count: 500 })),
      phone: z
        .string()
        .trim()
        .max(64, t('Use at most {{count}} characters.', { count: 64 })),
      bank_name: z
        .string()
        .trim()
        .max(255, t('Use at most {{count}} characters.', { count: 255 })),
      bank_account: z
        .string()
        .trim()
        .max(128, t('Use at most {{count}} characters.', { count: 128 })),
      email: z
        .string()
        .trim()
        .max(320, t('Use at most {{count}} characters.', { count: 320 }))
        .refine(
          (email) => email === '' || z.email().safeParse(email).success,
          t('Please enter a valid email address')
        ),
    })
    .superRefine((values, context) => {
      if (values.type !== 'special') return
      for (const key of [
        'tax_number',
        'address',
        'phone',
        'bank_name',
        'bank_account',
      ] as const) {
        if (!values[key]) {
          context.addIssue({
            code: 'custom',
            path: [key],
            message: t('This field is required'),
          })
        }
      }
    })
}

export type InvoiceFormValues = z.infer<
  ReturnType<typeof invoiceApplicationSchema>
>
