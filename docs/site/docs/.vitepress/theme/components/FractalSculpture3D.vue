<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

const props = withDefaults(
  defineProps<{
    activeDepth?: number
    ambient?: boolean
  }>(),
  {
    activeDepth: 2,
    ambient: false,
  },
)

const canvasRef = ref<HTMLCanvasElement | null>(null)

interface Vec3 {
  x: number
  y: number
  z: number
}

interface Edge {
  a: Vec3
  b: Vec3
  level: number
  accent?: boolean
}

let rafId = 0
let resizeObserver: ResizeObserver | null = null
let removePointer: (() => void) | null = null

function rotateY(v: Vec3, angle: number): Vec3 {
  const c = Math.cos(angle)
  const s = Math.sin(angle)
  return { x: v.x * c + v.z * s, y: v.y, z: -v.x * s + v.z * c }
}

function rotateX(v: Vec3, angle: number): Vec3 {
  const c = Math.cos(angle)
  const s = Math.sin(angle)
  return { x: v.x, y: v.y * c - v.z * s, z: v.y * s + v.z * c }
}

function rotateZ(v: Vec3, angle: number): Vec3 {
  const c = Math.cos(angle)
  const s = Math.sin(angle)
  return { x: v.x * c - v.y * s, y: v.x * s + v.y * c, z: v.z }
}

function addCube(edges: Edge[], nodes: { v: Vec3; level: number; accent?: boolean }[], cx: number, cy: number, cz: number, r: number, rx: number, ry: number, rz: number, level: number, accent = false) {
  const corners: Vec3[] = []
  for (let i = 0; i < 8; i++) {
    let v: Vec3 = {
      x: i & 1 ? r : -r,
      y: i & 2 ? r : -r,
      z: i & 4 ? r : -r,
    }
    v = rotateX(v, rx)
    v = rotateY(v, ry)
    v = rotateZ(v, rz)
    v = { x: v.x + cx, y: v.y + cy, z: v.z + cz }
    corners.push(v)
    nodes.push({ v, level, accent })
  }
  const pairs = [
    [0, 1], [1, 3], [3, 2], [2, 0],
    [4, 5], [5, 7], [7, 6], [6, 4],
    [0, 4], [1, 5], [2, 6], [3, 7],
  ]
  for (const [i, j] of pairs) {
    edges.push({ a: corners[i], b: corners[j], level, accent })
  }
}

function addOctahedron(edges: Edge[], nodes: { v: Vec3; level: number; accent?: boolean }[], cx: number, cy: number, cz: number, r: number, rx: number, ry: number, level: number, accent = false) {
  const raw: Vec3[] = [
    { x: r, y: 0, z: 0 },
    { x: -r, y: 0, z: 0 },
    { x: 0, y: r, z: 0 },
    { x: 0, y: -r, z: 0 },
    { x: 0, y: 0, z: r },
    { x: 0, y: 0, z: -r },
  ]
  const pts = raw.map((p) => {
    const r1 = rotateX(p, rx)
    const r2 = rotateY(r1, ry)
    const out = { x: r2.x + cx, y: r2.y + cy, z: r2.z + cz }
    nodes.push({ v: out, level, accent })
    return out
  })
  const pairs = [
    [0, 2], [0, 3], [0, 4], [0, 5],
    [1, 2], [1, 3], [1, 4], [1, 5],
    [2, 4], [4, 3], [3, 5], [5, 2],
  ]
  for (const [i, j] of pairs) {
    edges.push({ a: pts[i], b: pts[j], level, accent })
  }
}

onMounted(() => {
  const canvas = canvasRef.value
  if (!canvas || typeof window === 'undefined') return
  const ctx = canvas.getContext('2d')
  if (!ctx) return

  const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches

  let width = 1200
  let height = 760
  let dpr = Math.min(window.devicePixelRatio || 1, 2)
  let pointerX = 0
  let pointerY = 0
  let targetPointerX = 0
  let targetPointerY = 0
  let smoothDepth = props.activeDepth

  function updateSize() {
    if (!canvas) return
    const rect = canvas.getBoundingClientRect()
    width = Math.max(rect.width, 320)
    height = Math.max(rect.height, 420)
    dpr = Math.min(window.devicePixelRatio || 1, 2)
    canvas.width = Math.floor(width * dpr)
    canvas.height = Math.floor(height * dpr)
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  }

  function renderFrame(timeMs: number) {
    const t = reduceMotion ? 1.2 : timeMs * 0.00032
    pointerX += (targetPointerX - pointerX) * 0.05
    pointerY += (targetPointerY - pointerY) * 0.05
    smoothDepth += (props.activeDepth - smoothDepth) * 0.075

    ctx.clearRect(0, 0, width, height)

    const cx = width * 0.5
    const cy = props.ambient ? height * 0.42 : height * 0.47
    const scale = Math.min(width, height) * (props.ambient ? 0.32 : 0.36)

    // Subtle studio architectural spotlight
    const halo = ctx.createRadialGradient(cx, cy, 10, cx, cy, scale * 1.9)
    halo.addColorStop(0, 'rgba(255, 255, 255, 0.075)')
    halo.addColorStop(0.38, 'rgba(125, 211, 252, 0.035)')
    halo.addColorStop(0.75, 'rgba(255, 255, 255, 0.01)')
    halo.addColorStop(1, 'rgba(0, 0, 0, 0)')
    ctx.fillStyle = halo
    ctx.fillRect(0, 0, width, height)

    // Subtle horizon ring grid
    ctx.save()
    ctx.translate(cx, cy)
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.045)'
    ctx.lineWidth = 1
    ctx.beginPath()
    ctx.ellipse(0, 0, scale * 1.45, scale * 0.38, -0.14, 0, Math.PI * 2)
    ctx.stroke()
    ctx.beginPath()
    ctx.ellipse(0, 0, scale * 1.05, scale * 0.27, 0.18, 0, Math.PI * 2)
    ctx.stroke()
    ctx.restore()

    // Build dynamic 3D recursive fractal geometry
    const edges: Edge[] = []
    const nodes: { v: Vec3; level: number; accent?: boolean }[] = []

    // Level 0: Central Crystal Core (always visible)
    addOctahedron(edges, nodes, 0, 0, 0, 0.42, t * 0.9, t * 1.2, 0, true)
    addCube(edges, nodes, 0, 0, 0, 0.28, -t * 0.6, t * 0.7, t * 0.3, 0, false)

    // Level 1: Team Tetra-Quad orbiting sub-clusters
    const l1Vis = Math.max(0, Math.min(1, smoothDepth + 0.35))
    if (l1Vis > 0.02) {
      const l1Positions: Vec3[] = [
        { x: 0.96, y: 0.56, z: 0.32 },
        { x: -0.96, y: -0.56, z: 0.32 },
        { x: -0.78, y: 0.72, z: -0.68 },
        { x: 0.78, y: -0.72, z: -0.68 },
      ]
      for (let i = 0; i < l1Positions.length; i++) {
        const p = l1Positions[i]
        const px = p.x * (0.72 + 0.28 * l1Vis)
        const py = p.y * (0.72 + 0.28 * l1Vis)
        const pz = p.z * (0.72 + 0.28 * l1Vis)
        addOctahedron(edges, nodes, px, py, pz, 0.22 * l1Vis, t * 1.1 + i, t * 0.8 - i, 1, i % 2 === 0)
        edges.push({ a: { x: 0, y: 0, z: 0 }, b: { x: px, y: py, z: pz }, level: 1, accent: i === 0 })
      }
    }

    // Level 2: Organization Outer Cubic Lattice
    const l2Vis = Math.max(0, Math.min(1, smoothDepth - 0.75))
    if (l2Vis > 0.02) {
      addCube(edges, nodes, 0, 0, 0, 1.32, 0.38 + t * 0.22, -0.45 + t * 0.3, 0.15, 2, false)
      addCube(edges, nodes, 0, 0, 0, 1.02, -0.3 + t * 0.25, 0.65 - t * 0.2, 0.45, 2, true)
    }

    // Level 3: Federation Recursive Satellite Constellation
    const l3Vis = Math.max(0, Math.min(1, smoothDepth - 1.85))
    if (l3Vis > 0.02) {
      const satCount = 8
      const satPts: Vec3[] = []
      for (let i = 0; i < satCount; i++) {
        const phi = (i / satCount) * Math.PI * 2 + t * 0.15
        const elev = (i % 2 === 0 ? 1 : -1) * 0.62
        const rad = 1.92
        const sx = Math.cos(phi) * rad
        const sy = elev
        const sz = Math.sin(phi) * rad
        const pt = { x: sx, y: sy, z: sz }
        satPts.push(pt)
        addCube(edges, nodes, sx, sy, sz, 0.16 * l3Vis, t + i, -t + i, 0, 3, i % 3 === 0)
        // Conduit inward toward L1/core
        edges.push({ a: pt, b: { x: sx * 0.45, y: sy * 0.45, z: sz * 0.45 }, level: 3, accent: i % 2 === 0 })
      }
      for (let i = 0; i < satCount; i++) {
        edges.push({ a: satPts[i], b: satPts[(i + 1) % satCount], level: 3, accent: false })
      }
    }

    // Camera projection with smooth pointer parallax
    const camYaw = t * 0.32 + pointerX * 0.36
    const camPitch = 0.22 + pointerY * 0.24
    const camDist = 5.4 - smoothDepth * 0.22

    const project = (v: Vec3) => {
      let r = rotateY(v, camYaw)
      r = rotateX(r, camPitch)
      const zCam = r.z + camDist
      const persp = 4.2 / Math.max(1.2, zCam)
      return {
        x: cx + r.x * scale * persp,
        y: cy + r.y * scale * persp,
        z: r.z,
        persp,
      }
    }

    const levelOpacity = (lvl: number) => {
      if (lvl === 0) return 1
      if (lvl === 1) return Math.max(0.18, Math.min(1, smoothDepth + 0.45))
      if (lvl === 2) return Math.max(0.08, Math.min(1, smoothDepth - 0.65))
      return Math.max(0.05, Math.min(1, smoothDepth - 1.75))
    }

    // Depth-sort edges back-to-front
    const projectedEdges = edges
      .map((e) => {
        const pa = project(e.a)
        const pb = project(e.b)
        const zAvg = (pa.z + pb.z) * 0.5
        return { pa, pb, zAvg, level: e.level, accent: e.accent }
      })
      .sort((a, b) => a.zAvg - b.zAvg)

    for (const e of projectedEdges) {
      const depthFade = Math.max(0.18, Math.min(1, (e.zAvg + 2.6) / 4.2))
      const lvlFade = levelOpacity(e.level)
      const alpha = (props.ambient ? 0.35 : 0.72) * depthFade * lvlFade * (e.level === 0 ? 0.95 : 0.58)
      if (alpha <= 0.015) continue

      ctx.beginPath()
      ctx.moveTo(e.pa.x, e.pa.y)
      ctx.lineTo(e.pb.x, e.pb.y)
      ctx.strokeStyle = e.accent
        ? `rgba(186, 230, 253, ${alpha})`
        : `rgba(245, 245, 247, ${alpha * 0.78})`
      ctx.lineWidth = e.level === 0 ? 1.25 : 0.85
      ctx.stroke()

      // Travelling light pulse along select conduits
      if (!reduceMotion && e.accent && e.level >= 1 && alpha > 0.14) {
        const pulseT = ((t * 1.4 + (e.level * 0.33)) % 1 + 1) % 1
        const px = e.pa.x + (e.pb.x - e.pa.x) * pulseT
        const py = e.pa.y + (e.pb.y - e.pa.y) * pulseT
        ctx.beginPath()
        ctx.arc(px, py, 1.8, 0, Math.PI * 2)
        ctx.fillStyle = `rgba(125, 211, 252, ${Math.min(0.9, alpha * 1.4)})`
        ctx.fill()
      }
    }

    // Luminous vertices
    for (const n of nodes) {
      const p = project(n.v)
      const depthFade = Math.max(0.15, Math.min(1, (p.z + 2.6) / 4.2))
      const lvlFade = levelOpacity(n.level)
      const alpha = (props.ambient ? 0.32 : 0.85) * depthFade * lvlFade
      if (alpha <= 0.03) continue

      ctx.beginPath()
      ctx.arc(p.x, p.y, n.level === 0 ? 1.8 : 1.25, 0, Math.PI * 2)
      ctx.fillStyle = n.accent
        ? `rgba(125, 211, 252, ${alpha})`
        : `rgba(255, 255, 255, ${alpha * 0.72})`
      ctx.fill()
    }

    // Central radiant core beacon
    const centerProj = project({ x: 0, y: 0, z: 0 })
    const coreGlow = ctx.createRadialGradient(centerProj.x, centerProj.y, 0, centerProj.x, centerProj.y, 18)
    coreGlow.addColorStop(0, 'rgba(255, 255, 255, 0.85)')
    coreGlow.addColorStop(0.35, 'rgba(125, 211, 252, 0.35)')
    coreGlow.addColorStop(1, 'rgba(0, 0, 0, 0)')
    ctx.fillStyle = coreGlow
    ctx.beginPath()
    ctx.arc(centerProj.x, centerProj.y, 18, 0, Math.PI * 2)
    ctx.fill()

    if (!reduceMotion) {
      rafId = window.requestAnimationFrame(renderFrame)
    }
  }

  updateSize()
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      updateSize()
      if (reduceMotion) renderFrame(0)
    })
    resizeObserver.observe(canvas)
  }

  const onPointerMove = (ev: PointerEvent) => {
    const rect = canvas.getBoundingClientRect()
    if (rect.width > 0 && rect.height > 0) {
      targetPointerX = ((ev.clientX - rect.left) / rect.width - 0.5) * 2
      targetPointerY = ((ev.clientY - rect.top) / rect.height - 0.5) * 2
    }
  }
  window.addEventListener('pointermove', onPointerMove, { passive: true })
  removePointer = () => window.removeEventListener('pointermove', onPointerMove)

  if (reduceMotion) {
    renderFrame(0)
  } else {
    rafId = window.requestAnimationFrame(renderFrame)
  }
})

onUnmounted(() => {
  if (rafId && typeof window !== 'undefined') {
    window.cancelAnimationFrame(rafId)
  }
  resizeObserver?.disconnect()
  removePointer?.()
})
</script>

<template>
  <canvas ref="canvasRef" class="fs-sculpture-canvas" aria-hidden="true" />
</template>

<style scoped>
.fs-sculpture-canvas {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: 0;
}
</style>
