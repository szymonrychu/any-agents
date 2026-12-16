import type { Session, SessionNode } from './types'

/** Builds the session tree by parentId. A child whose parent is missing becomes a root. */
export function buildSessionTree(sessions: Session[]): SessionNode[] {
  const nodes = new Map<string, SessionNode>()
  for (const s of sessions) nodes.set(s.id, { session: s, children: [] })
  const roots: SessionNode[] = []
  for (const s of sessions) {
    const node = nodes.get(s.id)!
    const parent = s.parentId ? nodes.get(s.parentId) : undefined
    if (parent && parent !== node) parent.children.push(node)
    else roots.push(node)
  }
  return roots
}

/** All descendants of a session, depth first. */
export function descendants(sessions: Session[], id: string): Session[] {
  const out: Session[] = []
  const walk = (parent: string) => {
    for (const s of sessions) {
      if (s.parentId === parent) {
        out.push(s)
        walk(s.id)
      }
    }
  }
  walk(id)
  return out
}

/** Descendants that still run, or wait, and stop together with the session. */
export function runningChildrenOf(sessions: Session[], id: string): number {
  return descendants(sessions, id).filter((s) => ['working', 'needs_you', 'queued'].includes(s.state)).length
}
