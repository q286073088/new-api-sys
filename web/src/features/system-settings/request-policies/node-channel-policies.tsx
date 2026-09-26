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
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ErrorState } from '@/components/error-state'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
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
import { handleServerError } from '@/lib/handle-server-error'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsSection } from '../components/settings-section'
import { patchNodeChannelPolicies, type NodeChannelPolicyGap } from './api'
import { NodeChannelSelector } from './node-channel-selector'

type Props = { value: string }

export function NodeChannelPolicies(props: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const instances = useSystemInstances()
  // The draft remembers the policies it started from, so only nodes edited
  // here are sent even if another administrator saved in the meantime.
  const [draft, setDraft] = useState<{
    base: Policies
    value: Policies
  } | null>(null)
  const [saving, setSaving] = useState(false)
  const [gaps, setGaps] = useState<NodeChannelPolicyGap[]>([])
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
  const policies = draft?.value ?? saved ?? {}
  const edit = (value: Policies) => {
    // Warnings describe the last saved policy, not the new draft.
    setGaps([])
    setDraft({ base: draft?.base ?? saved ?? {}, value })
  }
  const nodeNames = [
    ...new Set([
      ...(instances.data ?? []).map((instance) => instance.node_name),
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
  const hostnameNamed = instance?.info?.node?.manually_configured === false

  const save = async () => {
    if (!draft) return
    // The server merges these node changes into the latest stored policies.
    const base = draft.base
    const edited = draft.value
    // Collect entries, not assignments: a node may be named `__proto__`.
    const changedEntries: Array<[string, number[] | null]> = []
    for (const name of new Set([
      ...Object.keys(base),
      ...Object.keys(edited),
    ])) {
      if (!Object.hasOwn(edited, name)) {
        if (Object.hasOwn(base, name)) changedEntries.push([name, null])
        continue
      }
      const savedIds = new Set(Object.hasOwn(base, name) ? base[name] : [])
      const unchanged =
        Object.hasOwn(base, name) &&
        new Set(edited[name]).size === savedIds.size &&
        edited[name].every((id) => savedIds.has(id))
      if (!unchanged) changedEntries.push([name, edited[name]])
    }
    const changes = Object.fromEntries(changedEntries)
    const beforeSave = Object.fromEntries(
      nodeNames.map((name) => [
        name,
        instances.data?.find((item) => item.node_name === name)?.last_seen_at ??
          0,
      ])
    )
    setSaving(true)
    try {
      const update =
        changedEntries.length > 0
          ? await patchNodeChannelPolicies(changes)
          : { policies: saved ?? {}, gaps: [] }
      setAcknowledged({ input: props.value, value: update.policies })
      setGaps(update.gaps)
      setDraft(null)
      setHeartbeats(beforeSave)
      toast.success(t('Setting updated successfully'))
      void queryClient.invalidateQueries({ queryKey: ['system-options'] })
      void instances.refetch()
    } catch (error) {
      // Keep the complete draft for retry.
      handleServerError(error, t('Failed to update setting'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <SettingsSection title={t('Node channel policies')}>
      <div className='space-y-4'>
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
        {instances.isError && (
          <ErrorState
            title={t('We could not load instances.')}
            onRetry={() => {
              void instances.refetch()
            }}
            className='min-h-0 py-3'
          />
        )}
        {parsed === null && (
          <ErrorState
            title={t(
              'Invalid node channel policies; reload settings before editing.'
            )}
            className='min-h-0 py-3'
          />
        )}
        {node ? (
          <fieldset disabled={saving || parsed === null} className='space-y-4'>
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
            {hostnameNamed && (
              <Alert variant='destructive'>
                <AlertTitle>
                  {t('Node name comes from the hostname')}
                </AlertTitle>
                <AlertDescription>
                  {t(
                    'Set a fixed NODE_NAME for this node. A container recreate changes the hostname, and the policy then silently stops applying.'
                  )}
                </AlertDescription>
              </Alert>
            )}
            <SettingsSwitchField
              controlId='node-channel-policy-override'
              label={t('Override environment exclusions')}
              checked={overridden}
              onCheckedChange={(checked) => {
                setSelectedNode(node)
                if (checked) {
                  edit({ ...policies, [node]: [] })
                  return
                }
                const next = { ...policies }
                delete next[node]
                edit(next)
              }}
            />
            {overridden ? (
              <NodeChannelSelector
                selected={policies[node]}
                disabled={saving || parsed === null}
                onChange={(ids) => edit({ ...policies, [node]: ids })}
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
                {t(
                  'Unsaved changes are not included in synchronization status.'
                )}
              </p>
            )}
            {gaps.length > 0 && (
              <Alert variant='destructive'>
                <AlertTitle>
                  {t('These models have no available channel on the node')}
                </AlertTitle>
                <AlertDescription>
                  <ul className='list-disc pl-4'>
                    {gaps.map((gap) => (
                      <li key={`${gap.node}/${gap.group}/${gap.model}`}>
                        {gap.node} · {gap.group} · {gap.model}
                      </li>
                    ))}
                  </ul>
                </AlertDescription>
              </Alert>
            )}
            <Button
              type='button'
              onClick={() => {
                void save()
              }}
              disabled={draft === null || saving || parsed === null}
            >
              {saving ? t('Saving...') : t('Save node policies')}
            </Button>
          </fieldset>
        ) : (
          <p className='text-muted-foreground text-sm'>
            {t('No current or saved nodes')}
          </p>
        )}
      </div>
    </SettingsSection>
  )
}
