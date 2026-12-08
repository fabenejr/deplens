import { useMemo, useState } from 'react'
import { Background, Controls, Handle, MarkerType, Position, ReactFlow, type Edge, type Node, type NodeProps } from '@xyflow/react'
import { navigate } from '../route'
import { NODE_HEIGHT, trace, type GraphData, type Role } from './graphModel'
import type { Kind } from './kinds'

type DepNode = Node<{ label: string; role: Role; name: string; version?: string }, 'dep'>

const STROKES: Record<Kind, { color: string; dash?: string }> = {
  prod: { color: 'var(--k-prod)' },
  dev: { color: 'var(--k-dev)', dash: '7 4' },
  peer: { color: 'var(--k-peer)' },
  optional: { color: 'var(--k-optional)', dash: '2 4' },
  build: { color: 'var(--k-build)', dash: '10 3 2 3' },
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

/** The flat view: pointing at a node keeps only the paths that go through it. */
export function ChainGraph({ graph }: { graph: GraphData }) {
  const [pointed, setPointed] = useState<string | null>(null)
  const lit = useMemo(() => (pointed ? trace(graph, pointed) : null), [graph, pointed])

  const nodes: DepNode[] = graph.nodes.map((n) => ({
    id: n.id,
    type: 'dep',
    position: { x: n.x - n.width / 2, y: n.y - NODE_HEIGHT / 2 },
    width: n.width,
    height: NODE_HEIGHT,
    className: lit && !lit.nodes.has(n.id) ? 'dimmed' : undefined,
    data: { label: n.label, role: n.role, name: n.name, version: n.version },
  }))
  const edges: Edge[] = graph.edges.map((e) => {
    const s = STROKES[e.kind]
    const off = lit !== null && !lit.edges.has(e.id)
    return {
      id: e.id,
      source: e.from,
      target: e.to,
      style: { stroke: s.color, strokeWidth: lit && !off ? 2.4 : 1.6, strokeDasharray: s.dash, opacity: off ? 0.12 : 1 },
      markerEnd: { type: MarkerType.ArrowClosed, color: s.color, width: 14, height: 14 },
    }
  })

  return (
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
      fitViewOptions={{ minZoom: 0.8, maxZoom: 1.4 }}
      proOptions={{ hideAttribution: true }}
      onNodeMouseEnter={(_, n) => setPointed(n.id)}
      onNodeMouseLeave={() => setPointed(null)}
      onNodeClick={(_, n) => {
        const d = (n as DepNode).data
        if (d.role === 'dependency' || d.role === 'package') navigate({ view: 'package', name: d.name, version: d.version })
      }}
    >
      <Background gap={24} size={1} />
      <Controls showInteractive={false} />
    </ReactFlow>
  )
}
