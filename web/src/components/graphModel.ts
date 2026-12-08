import dagre from '@dagrejs/dagre'
import type { PackageDetail } from '../api/types'
import type { Kind } from './kinds'

export type Role = 'workspace' | 'package' | 'target' | 'dependency'

export type GraphNode = {
  id: string
  label: string
  name: string
  version?: string
  role: Role
  /** Center of the node in the left-to-right layout. */
  x: number
  y: number
  width: number
}

export type GraphEdge = { id: string; from: string; to: string; kind: Kind }

export type GraphData = { nodes: GraphNode[]; edges: GraphEdge[]; hidden: number; width: number; height: number }

export const NODE_HEIGHT = 34

function nodeWidth(label: string) {
  return Math.max(88, Math.round(label.length * 7.3) + 30)
}

/**
 * Lays out, left to right: workspaces → … → the focused package → its direct
 * dependencies. Only chains whose every hop has an enabled kind are included.
 */
export function buildGraph(detail: PackageDetail, enabled: Set<Kind>): GraphData {
  const targets = new Set(detail.instances)
  const roles = new Map<string, Role>()
  const edges = new Map<string, GraphEdge>()
  let hidden = 0

  const addEdge = (from: string, to: string, kind: Kind) => {
    const id = `${from}|${to}|${kind}`
    edges.set(id, { id, from, to, kind })
  }
  const setRole = (id: string, role: Role) => {
    const node = detail.nodes[id]
    if (!node) return
    if (targets.has(id)) role = 'target'
    else if (node.kind === 'workspace') role = 'workspace'
    if (!roles.has(id) || roles.get(id) === 'dependency') roles.set(id, role)
  }

  for (const chain of detail.chains) {
    if (!chain.hops.every((h) => enabled.has(h.kind))) {
      hidden++
      continue
    }
    setRole(chain.workspace, 'workspace')
    for (const h of chain.hops) {
      setRole(h.from, 'package')
      setRole(h.to, 'package')
      addEdge(h.from, h.to, h.kind)
    }
  }
  if (roles.size > 0) {
    for (const d of detail.dependencies) {
      if (!enabled.has(d.kind)) continue
      setRole(d.from, 'target')
      setRole(d.to, 'dependency')
      addEdge(d.from, d.to, d.kind)
    }
  }

  const g = new dagre.graphlib.Graph().setDefaultEdgeLabel(() => ({}))
  g.setGraph({ rankdir: 'LR', nodesep: 10, ranksep: 44, marginx: 8, marginy: 8 })
  for (const id of roles.keys()) g.setNode(id, { width: nodeWidth(detail.nodes[id]?.label ?? id), height: NODE_HEIGHT })
  for (const e of edges.values()) g.setEdge(e.from, e.to)
  dagre.layout(g)

  const nodes = [...roles.entries()].map(([id, role]) => {
    const ref = detail.nodes[id]!
    const pos = g.node(id)
    return { id, role, label: ref.label, name: ref.name, version: ref.version, x: pos.x, y: pos.y, width: nodeWidth(ref.label) }
  })
  return { nodes, edges: [...edges.values()], hidden, width: g.graph().width ?? 0, height: g.graph().height ?? 0 }
}

/** Everything on a path through one node: what leads to it and what it leads to. */
export function trace(graph: GraphData, id: string): { nodes: Set<string>; edges: Set<string> } {
  const nodes = new Set([id])
  const edges = new Set<string>()
  const walk = (from: 'from' | 'to', next: 'from' | 'to') => {
    const queue = [id]
    const seen = new Set(queue)
    while (queue.length > 0) {
      const current = queue.pop()
      for (const e of graph.edges) {
        if (e[from] !== current) continue
        edges.add(e.id)
        nodes.add(e[next])
        if (!seen.has(e[next])) {
          seen.add(e[next])
          queue.push(e[next])
        }
      }
    }
  }
  walk('to', 'from')
  walk('from', 'to')
  return { nodes, edges }
}
