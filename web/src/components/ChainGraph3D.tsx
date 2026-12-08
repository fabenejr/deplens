import { useEffect, useRef } from 'react'
import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { CSS2DObject, CSS2DRenderer } from 'three/addons/renderers/CSS2DRenderer.js'
import { navigate } from '../route'
import { trace, type GraphData, type GraphNode } from './graphModel'
import type { Kind } from './kinds'

// The scene sits on the indigo field in both themes, so it has its own colors.
const FIELD = 0x151d3d
const COLORS: Record<Kind, number> = { prod: 0x8aa0ff, dev: 0xe0ae4a, peer: 0xee7fbb, optional: 0x55c9ae, build: 0xa9b4c2 }
const DASHES: Partial<Record<Kind, [number, number]>> = { dev: [0.32, 0.2], optional: [0.08, 0.18], build: [0.5, 0.14] }
const PARTICLES_PER_EDGE = 3

/**
 * Places each column of the flat layout on a ring facing the next one: the
 * chains keep reading left to right and converge in space instead of crossing.
 */
function positions(graph: GraphData) {
  const columns = new Map<number, GraphNode[]>()
  for (const n of graph.nodes) {
    const key = Math.round(n.x / 10)
    columns.set(key, [...(columns.get(key) ?? []), n])
  }
  const ordered = [...columns.entries()].sort(([a], [b]) => a - b)
  const spacing = 5.2
  const out = new Map<string, THREE.Vector3>()
  ordered.forEach(([, nodes], column) => {
    const x = (column - (ordered.length - 1) / 2) * spacing
    const radius = nodes.length === 1 ? 0 : Math.max(1.5, nodes.length * 0.52)
    ;[...nodes]
      .sort((a, b) => a.y - b.y)
      .forEach((n, i) => {
        const angle = (i / nodes.length) * Math.PI * 2 + column * 0.6
        out.set(n.id, new THREE.Vector3(x, Math.cos(angle) * radius, Math.sin(angle) * radius))
      })
  })
  return out
}

function geometryFor(n: GraphNode): THREE.BufferGeometry {
  if (n.role === 'workspace') return new THREE.SphereGeometry(0.42, 32, 20)
  if (n.role === 'target') return new THREE.OctahedronGeometry(0.66)
  return new THREE.BoxGeometry(0.46, 0.46, 0.46)
}

const NODE_COLORS = { workspace: 0xf3f5ff, target: 0xff6f59, package: 0x8f9dd6, dependency: 0x5b69a6 }

export default function ChainGraph3D({ graph }: { graph: GraphData }) {
  const host = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = host.current
    if (!el) return
    // Throws where WebGL is unavailable: the panel's boundary explains it.
    const renderer = new THREE.WebGLRenderer({ antialias: true })
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2))
    const labels = new CSS2DRenderer()
    labels.domElement.className = 'labels-3d'
    el.append(renderer.domElement, labels.domElement)

    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    const scene = new THREE.Scene()
    scene.background = new THREE.Color(FIELD)
    const camera = new THREE.PerspectiveCamera(40, 1, 0.1, 400)
    scene.add(new THREE.AmbientLight(0xffffff, 1.4))
    const sun = new THREE.DirectionalLight(0xffffff, 2)
    sun.position.set(3, 6, 8)
    scene.add(sun)

    const disposables: { dispose: () => void }[] = []
    const keep = <T extends { dispose: () => void }>(thing: T) => {
      disposables.push(thing)
      return thing
    }

    // Everything lives in one group so that it can stand upright in a tall area.
    const world = new THREE.Group()
    scene.add(world)
    const tags: { tag: CSS2DObject; gap: number }[] = []

    const at = positions(graph)
    const box = new THREE.Box3()
    const meshes = new Map<string, { mesh: THREE.Mesh; material: THREE.MeshStandardMaterial; label: HTMLElement }>()

    let pointed: string | null = null
    for (const n of graph.nodes) {
      const color = NODE_COLORS[n.role]
      const material = keep(new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: n.role === 'target' ? 0.55 : 0.18, transparent: true, roughness: 0.45 }))
      const mesh = new THREE.Mesh(keep(geometryFor(n)), material)
      mesh.position.copy(at.get(n.id)!)
      box.expandByPoint(mesh.position)
      world.add(mesh)

      const opens = n.role === 'package' || n.role === 'dependency'
      const label = document.createElement(opens ? 'button' : 'span')
      label.className = `label-3d label-3d-${n.role}`
      label.textContent = n.label
      label.addEventListener('pointerenter', () => light(n.id))
      label.addEventListener('pointerleave', () => light(null))
      if (opens) {
        label.setAttribute('type', 'button')
        label.addEventListener('focus', () => light(n.id))
        label.addEventListener('blur', () => light(null))
        label.addEventListener('click', () => navigate({ view: 'package', name: n.name, version: n.version }))
      }
      const tag = new CSS2DObject(label)
      tags.push({ tag, gap: n.role === 'target' ? 1.1 : 0.78 })
      mesh.add(tag)
      meshes.set(n.id, { mesh, material, label })
    }

    const dot = keep(new THREE.SphereGeometry(0.075, 10, 8))
    const links = graph.edges.flatMap((e, index) => {
      const a = at.get(e.from)
      const b = at.get(e.to)
      if (!a || !b) return []
      const middle = a.clone().add(b).multiplyScalar(0.5)
      middle.y += a.distanceTo(b) * 0.14
      const curve = new THREE.QuadraticBezierCurve3(a, middle, b)
      const geometry = keep(new THREE.BufferGeometry().setFromPoints(curve.getPoints(48)))
      const dash = DASHES[e.kind]
      const material = keep(
        dash
          ? new THREE.LineDashedMaterial({ color: COLORS[e.kind], dashSize: dash[0], gapSize: dash[1], transparent: true })
          : new THREE.LineBasicMaterial({ color: COLORS[e.kind], transparent: true }),
      )
      const line = new THREE.Line(geometry, material)
      line.computeLineDistances()
      world.add(line)
      // Dots travel from who asks to what is pulled in.
      const dotMaterial = keep(new THREE.MeshBasicMaterial({ color: COLORS[e.kind], transparent: true }))
      const dots = Array.from({ length: PARTICLES_PER_EDGE }, (_, i) => {
        const mesh = new THREE.Mesh(dot, dotMaterial)
        const offset = (i / PARTICLES_PER_EDGE + index * 0.13) % 1
        mesh.position.copy(curve.getPoint(offset))
        world.add(mesh)
        return { mesh, offset }
      })
      return [{ id: e.id, curve, material, dotMaterial, dots }]
    })

    function light(id: string | null) {
      pointed = id
      const lit = id ? trace(graph, id) : null
      for (const [node, m] of meshes) {
        const off = lit !== null && !lit.nodes.has(node)
        m.material.opacity = off ? 0.15 : 1
        m.label.classList.toggle('dimmed', off)
      }
      for (const link of links) {
        const off = lit !== null && !lit.edges.has(link.id)
        link.material.opacity = off ? 0.08 : lit ? 1 : 0.6
        link.dotMaterial.opacity = off ? 0 : 1
      }
      if (reduced) draw()
    }

    const middle = box.getCenter(new THREE.Vector3())
    const center = middle.clone()
    const size = box.getSize(new THREE.Vector3())
    const controls = new OrbitControls(camera, labels.domElement)
    controls.enableDamping = true

    let swaying = !reduced
    controls.addEventListener('start', () => {
      swaying = false
    })

    let distance = 20
    const START_ANGLE = -0.32
    const place = (angle: number) => {
      camera.position.set(center.x + Math.sin(angle) * distance, center.y + distance * 0.16, center.z + Math.cos(angle) * distance)
      camera.lookAt(center)
    }

    function draw() {
      renderer.render(scene, camera)
      labels.render(scene, camera)
    }

    const fit = () => {
      const { clientWidth: width, clientHeight: height } = el
      if (width === 0 || height === 0) return
      renderer.setSize(width, height)
      labels.setSize(width, height)
      camera.aspect = width / height
      camera.updateProjectionMatrix()
      // A tall area reads the chains from top to bottom, with names still below their node.
      const upright = camera.aspect < 0.9
      world.rotation.z = upright ? -Math.PI / 2 : 0
      center.copy(middle).applyEuler(world.rotation)
      controls.target.copy(center)
      for (const { tag, gap } of tags) tag.position.set(upright ? gap : 0, upright ? 0 : -gap, 0)
      // Far enough for the whole graph, whichever side is the tight one.
      const half = Math.tan(THREE.MathUtils.degToRad(camera.fov / 2))
      const across = upright ? Math.max(size.y, size.z) : size.x
      const down = upright ? size.x : Math.max(size.y, size.z)
      const wide = (across / 2 + 2.4) / (half * camera.aspect)
      const tall = (down / 2 + 1.8) / half
      distance = Math.max(wide, tall) + size.z / 2
      place(START_ANGLE)
      controls.update()
      draw()
    }
    const resize = new ResizeObserver(fit)
    resize.observe(el)
    fit()
    light(pointed)

    const started = performance.now()
    if (reduced) {
      // Still picture: redraw only when the person moves it.
      controls.enableDamping = false
      controls.addEventListener('change', draw)
    } else {
      renderer.setAnimationLoop(() => {
        const seconds = (performance.now() - started) / 1000
        for (const link of links) {
          for (const d of link.dots) d.mesh.position.copy(link.curve.getPoint((d.offset + seconds * 0.22) % 1))
        }
        const target = meshes.get(graph.nodes.find((n) => n.role === 'target')?.id ?? '')
        if (target) target.mesh.rotation.y = seconds * 0.6
        if (swaying) place(START_ANGLE + Math.sin(seconds * 0.25) * 0.22)
        controls.update()
        draw()
      })
    }

    return () => {
      resize.disconnect()
      renderer.setAnimationLoop(null)
      controls.dispose()
      for (const d of disposables) d.dispose()
      renderer.dispose()
      renderer.forceContextLoss()
      renderer.domElement.remove()
      labels.domElement.remove()
    }
  }, [graph])

  return (
    <>
      <div ref={host} className="scene" />
      <p className="scene-hint">Drag to turn, scroll to zoom, point at a name to follow its path.</p>
    </>
  )
}
