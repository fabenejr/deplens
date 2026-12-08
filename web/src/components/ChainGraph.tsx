import { useMemo } from 'react'
import dagre from '@dagrejs/dagre'
import { Background, Controls, Handle, MarkerType, Position, ReactFlow, type Edge, type Node, type NodeProps } from '@xyflow/react'
import type { PackageDetail } from '../api/types'
import { navigate } from '../route'
import type { Kind } from './kinds'

type Role = 'workspace' | 'package' | 'target' | 'dependency'
type DepNode = Node<{ label: string; role: Role; name: string; version?: string }, 'dep'>

const STROKES: Record<Kind, { color: string; dash?: string }> = {
  prod: { color: 'var(--k-prod)' },
  dev: { color: 'var(--k-dev)', dash: '7 4' },
  peer: { color: 'var(--k-peer)' },
  optional: { color: 'var(--k-optional)', dash: '2 4' },
}

const NODE_HEIGHT = 34

function nodeWidth(label: string) {
  return Math.max(88, Math.round(label.length * 7.3) + 30)
}

function DepNodeView({ data }: NodeProps<DepNode>) {
  return (
    <div className={`node node-${data.role}`} title={data.role === 'workspace' ? `workspace ${data.label}` : data.label}>
      <Handle type="target" position={Position.Left} isConnectable={false} />
      {data.label}
      <Handle type="source" position={Position.Right} isConnectable={false} />
    </div>
  )
}

const nodeTypes = { dep: DepNodeView }

/**
 * Lays out, left to right: workspaces → … → the focused package → its direct
 * dependencies. Only chains whose every hop has an enabled kind are drawn.
 */
export function ChainGraph({ detail, enabled }: { detail: PackageDetail; enabled: Set<Kind> }) {
  const { nodes, edges, hidden, height } = useMemo(() => build(detail, enabled), [detail, enabled])
  if (nodes.length === 0) {
    return <p className="graph-empty">No chain uses only the selected dependency types. Turn more types on above.</p>
  }
  return (
    <div className="graph" style={{ height }} aria-label={`Dependency chains for ${detail.name}`}>
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        forceColorMode={window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'}
        nodesDraggable={false}
        nodesConnectable={false}
        elementsSelectable={false}
        minZoom={0.2}
        // Readability first: never shrink labels below ~10px; pan for the rest.
        fitView
        fitViewOptions={{ minZoom: 0.8, maxZoom: 1 }}
        proOptions={{ hideAttribution: true }}
        onNodeClick={(_, n) => {
          const d = (n as DepNode).data
          if (d.role === 'dependency' || d.role === 'package') navigate({ view: 'package', name: d.name, version: d.version })
        }}
      >
        <Background gap={24} size={1} />
        <Controls showInteractive={false} />
      </ReactFlow>
      {hidden > 0 && <p className="graph-note">{hidden} chain{hidden === 1 ? '' : 's'} hidden by the type filter.</p>}
    </div>
  )
}

function build(detail: PackageDetail, enabled: Set<Kind>) {
  const targets = new Set(detail.instances)
  const roles = new Map<string, Role>()
  const edgeMap = new Map<string, Edge>()
  let hidden = 0

  const addEdge = (from: string, to: string, kind: Kind) => {
    const id = `${from}|${to}|${kind}`
    if (edgeMap.has(id)) return
    const s = STROKES[kind]
    edgeMap.set(id, {
      id,
      source: from,
      target: to,
      style: { stroke: s.color, strokeWidth: 1.6, strokeDasharray: s.dash },
      markerEnd: { type: MarkerType.ArrowClosed, color: s.color, width: 14, height: 14 },
    })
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
  for (const id of roles.keys()) {
    g.setNode(id, { width: nodeWidth(detail.nodes[id]?.label ?? id), height: NODE_HEIGHT })
  }
  for (const e of edgeMap.values()) g.setEdge(e.source, e.target)
  dagre.layout(g)

  const nodes: DepNode[] = [...roles.entries()].map(([id, role]) => {
    const ref = detail.nodes[id]!
    const pos = g.node(id)
    const width = nodeWidth(ref.label)
    return {
      id,
      type: 'dep',
      position: { x: pos.x - width / 2, y: pos.y - NODE_HEIGHT / 2 },
      width,
      height: NODE_HEIGHT,
      data: { label: ref.label, role, name: ref.name, version: ref.version },
    }
  })
  // Only as tall as the chains need, within reason: pan for the rest.
  const height = Math.min(560, Math.max(240, (g.graph().height ?? 0) + 96))
  return { nodes, edges: [...edgeMap.values()], hidden, height }
}
