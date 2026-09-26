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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  parseNodeChannelPolicies,
  type NodeChannelPolicies as Policies,
} from '@/features/system-info/channel-policy'
import { ChannelPolicyReport } from '@/features/system-info/components/channel-policy-report'
import { useSystemInstances } from '@/features/system-info/use-system-instances'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { useUpdateOption } from '../hooks/use-update-option'
import { NodeChannelSelector } from './node-channel-selector'

type Props = { value: string; nodeNames: string[] }

export function NodeChannelPolicies(props: Props) {
  const { t } = useTranslation()
  const instances = useSystemInstances()
  const update = useUpdateOption()
  const [draft, setDraft] = useState<Policies | null>(null)
  const [acknowledged, setAcknowledged] = useState<{
    input: string
    value: Policies
  } | null>(null)
  const [heartbeats, setHeartbeats] = useState<Record<string, number>>({})
  const [selectedNode, setSelectedNode] = useState('')
  // Discard the local acknowledgement once refreshed options arrive, so a later
  // server-side reset to the original value cannot revive this old snapshot.
  if (acknowledged && acknowledged.input !== props.value) setAcknowledged(null)
  const parsed = parseNodeChannelPolicies(props.value)
  const saved =
    acknowledged?.input === props.value ? acknowledged.value : parsed
  const policies = draft ?? saved ?? {}
  const nodeNames = [
    ...new Set([
      ...props.nodeNames,
      ...Object.keys(saved ?? {}),
      ...Object.keys(policies),
      ...Object.keys(heartbeats),
    ]),
  ].sort()
  const node = nodeNames.includes(selectedNode)
    ? selectedNode
    : (nodeNames[0] ?? '')
  const overridden = Object.hasOwn(policies, node)
  const instance = instances.data?.find((item) => item.node_name === node)

  const save = async () => {
    const beforeSave = Object.fromEntries(
      nodeNames.map((name) => [
        name,
        instances.data?.find((item) => item.node_name === name)?.last_seen_at ??
          0,
      ])
    )
    try {
      await update.mutateAsync({
        key: 'NodeChannelPolicies',
        value: JSON.stringify(policies),
      })
      setAcknowledged({ input: props.value, value: policies })
      setDraft(null)
      setHeartbeats(beforeSave)
      void instances.refetch()
    } catch {
      // The shared mutation reports the error. Keep the complete draft for retry.
    }
  }

  return (
    <section
      className='space-y-4 border-t pt-4'
      aria-labelledby='node-channel-policies-title'
    >
      <h3 id='node-channel-policies-title' className='font-semibold'>
        {t('Node channel policies')}
      </h3>
      <p className='text-muted-foreground text-sm'>
        {t(
          'All domains handled by the same node share its policy. Exclusions follow the processing node, not the request Host.'
        )}
      </p>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Admin overrides replace environment exclusions. An empty selection excludes nothing; turning off the override restores the environment. Policies are saved independently of API addresses.'
        )}
      </p>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Changes are not immediate: settings sync defaults to 60 seconds and node heartbeats to about 30 seconds. Verify the reported policy after synchronization.'
        )}
      </p>
      {parsed === null && (
        <ErrorState
          title={t(
            'Invalid node channel policies; reload settings before editing.'
          )}
          className='min-h-0 py-3'
        />
      )}
      {node ? (
        <fieldset
          disabled={update.isPending || parsed === null}
          className='space-y-4'
        >
          <Label htmlFor='policy-node'>{t('Policy node')}</Label>
          <Select
            value={node}
            items={nodeNames.map((name) => ({ value: name, label: name }))}
            onValueChange={(value) => {
              if (value) setSelectedNode(value)
            }}
          >
            <SelectTrigger id='policy-node'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {nodeNames.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <SettingsSwitchField
            controlId='node-channel-policy-override'
            label={t('Override environment exclusions')}
            checked={overridden}
            onCheckedChange={(checked) => {
              setSelectedNode(node)
              if (checked) {
                setDraft({ ...policies, [node]: [] })
                return
              }
              const next = { ...policies }
              delete next[node]
              setDraft(next)
            }}
          />
          {overridden ? (
            <NodeChannelSelector
              selected={policies[node]}
              disabled={update.isPending || parsed === null}
              onChange={(ids) => setDraft({ ...policies, [node]: ids })}
            />
          ) : (
            <p className='text-muted-foreground text-sm'>
              {t('Environment fallback')}
            </p>
          )}
          {overridden && policies[node].length === 0 && (
            <p className='text-sm'>{t('No channels excluded')}</p>
          )}
          <ChannelPolicyReport
            instance={instance}
            unavailable={instances.isError}
            expected={{
              ids:
                saved && Object.hasOwn(saved, node) ? saved[node] : undefined,
              heartbeatBeforeSave: Object.hasOwn(heartbeats, node)
                ? heartbeats[node]
                : undefined,
            }}
          />
          {draft !== null && (
            <p className='text-muted-foreground text-sm'>
              {t('Unsaved changes are not included in synchronization status.')}
            </p>
          )}
          <Button
            type='button'
            onClick={() => {
              void save()
            }}
            disabled={draft === null || update.isPending || parsed === null}
          >
            {update.isPending ? t('Saving...') : t('Save node policies')}
          </Button>
        </fieldset>
      ) : (
        <p className='text-muted-foreground text-sm'>
          {t('No current or saved nodes')}
        </p>
      )}
    </section>
  )
}
