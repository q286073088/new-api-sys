import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

export type PolicyConfig = {
  options: Record<string, string>
}
export type PolicyDecision = { action: string; reason: string; source: string }
export type PolicyEvent = {
  attempt: number
  channel_id?: number
  group?: string
  rule?: string
  status?: number
  error_code?: string
  error_source?: string
  elapsed_ms: number
  decision: PolicyDecision
  health?: string
}
type Response<T> = { success: boolean; message?: string; data: T }
export async function getPolicyConfig() {
  const response = await api.get<Response<PolicyConfig>>(
    '/api/option/request_policy'
  )
  return requireServerSuccess(response.data).data
}
export async function savePolicyConfig(options: Record<string, string>) {
  const response = await api.patch<Response<PolicyConfig>>(
    '/api/option/request_policy',
    { options }
  )
  return requireServerSuccess(response.data).data
}

export type NodeChannelPolicyGap = {
  node: string
  group: string
  model: string
}
export type NodeChannelPolicyUpdate = {
  policies: Record<string, number[]>
  gaps: NodeChannelPolicyGap[]
}
/** `null` removes a node override and restores its environment fallback. */
export async function patchNodeChannelPolicies(
  changes: Record<string, number[] | null>
) {
  const response = await api.patch<Response<NodeChannelPolicyUpdate>>(
    '/api/option/node_channel_policies',
    { changes }
  )
  return requireServerSuccess(response.data).data
}
