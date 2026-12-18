import { approvalDecide, approvalGet, type Approval } from '../generated'
import { ApiError, type ForgeApproval, type ForgeDecision, type ForgeOption } from '../types'
import { ok } from './core'
import { toActor } from './map'

export interface ForgeApi {
  /** an approval of an agent's call to open or merge a pull request */
  getForgeApproval(id: string): Promise<ForgeApproval>
  /** approves or rejects; the agent repeats its call afterwards, so this never merges or opens anything */
  decideForge(id: string, input: ForgeDecision): Promise<ForgeApproval>
}

function optionsOf(f: object): ForgeOption[] {
  const raw = (f as { options?: unknown }).options
  if (!Array.isArray(raw)) return []
  return raw.flatMap((o: unknown) => {
    const x = o as { name?: unknown; value?: unknown } | null
    return x && typeof x.name === 'string' ? [{ name: x.name, value: typeof x.value === 'string' ? x.value : '' }] : []
  })
}

export function toForgeApproval(a: Approval): ForgeApproval {
  const f = a.forge
  if (!f) throw new ApiError({ code: 'not_found', message: 'This approval is not about a pull request.', status: 404 })
  return {
    id: a.id,
    sessionId: a.session_id || null,
    state: a.state,
    agent: f.agent.name,
    action: f.action,
    repository: f.repository,
    number: f.number || null,
    head: f.head || null,
    base: f.base || null,
    title: f.title ?? '',
    text: f.text ?? '',
    link: f.link || null,
    headSha: f.head_sha || null,
    approvable: f.approvable,
    checks: f.checks,
    note: f.note ?? '',
    options: optionsOf(f),
    expiresAt: f.expires_at ?? null,
    usedAt: f.used_at ?? null,
    changeId: a.change_id || null,
    decidedAt: a.decided_at ?? null,
    ...(a.decided_by ? { decidedBy: toActor(a.decided_by, a.decided_at ?? a.created_at) } : {}),
    comment: a.comment ?? '',
  }
}

export const forgeApi: ForgeApi = {
  async getForgeApproval(id) {
    const { data } = await approvalGet({ ...ok, path: { id } })
    return toForgeApproval(data)
  },

  async decideForge(id, input) {
    await approvalDecide({
      ...ok,
      path: { id },
      body: {
        decision: input.approve ? 'approve' : 'reject',
        ...(input.comment ? { comment: input.comment } : {}),
        ...(input.expectedHead ? { expected_head: input.expectedHead } : {}),
        ...(input.acknowledgeHidden ? { acknowledge_hidden: true } : {}),
      },
    })
    const { data } = await approvalGet({ ...ok, path: { id } })
    return toForgeApproval(data)
  },
}
