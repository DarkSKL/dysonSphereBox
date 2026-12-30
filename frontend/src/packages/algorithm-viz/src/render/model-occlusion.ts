import type {DetailRequest} from './model-detail'

// =============== 局部环境遮蔽 ===============
// 只在减面线程按型号烘焙一次。将不透明三角形沿固定方向投影，统计各顶点可见的半球面积。
// 顶点结果只占一个字节，贴图、动画和实例共用；视角、光源和重复放置均不触发重算。
export type OcclusionRequest = Omit<DetailRequest, 'uv'> & {normals: Float32Array}

export function occlusion({indices, positions, normals, groups}: OcclusionRequest): Uint8Array {
  const count = positions.length / 3
  const size = 112
  const depth = new Float32Array(size * size)
  const u = new Float32Array(count),
    v = new Float32Array(count),
    w = new Float32Array(count)
  const weight = new Float32Array(count),
    blocked = new Float32Array(count)
  let radius2 = 0,
    bottom = Infinity,
    top = -Infinity
  for (let i = 0; i < positions.length; i += 3) {
    bottom = Math.min(bottom, positions[i + 1])
    top = Math.max(top, positions[i + 1])
  }
  const center = (top + bottom) * 0.5
  for (let i = 0; i < positions.length; i += 3) {
    const x = positions[i],
      y = positions[i + 1] - center,
      z = positions[i + 2]
    radius2 = Math.max(radius2, x * x + y * y + z * z)
  }
  const scale = (size * 0.5 - 2) / Math.sqrt(Math.max(radius2, 1e-6))
  const views = 16
  for (let view = 0; view < views; view++) {
    const angle = 2.39996323 * view,
      a = Math.cos(angle),
      b = Math.sin(angle)
    const ny = ((view + 0.5) * 2) / views - 1,
      side = Math.sqrt(1 - ny * ny)
    const nx = side * a,
      nz = side * b
    depth.fill(-Infinity)
    for (let i = 0; i < count; i++) {
      const j = i * 3,
        x = positions[j],
        y = positions[j + 1] - center,
        z = positions[j + 2]
      u[i] = size * 0.5 + (b * x - a * z) * scale
      v[i] = size * 0.5 + (side * y - ny * (a * x + b * z)) * scale
      w[i] = (nx * x + ny * y + nz * z) * scale
    }
    for (const {start, count: length} of groups) {
      for (let j = start; j < start + length; j += 3) {
        const i = indices[j],
          k = indices[j + 1],
          l = indices[j + 2]
        const x = u[i],
          y = v[i],
          dx = u[k] - x,
          dy = v[k] - y,
          ex = u[l] - x,
          ey = v[l] - y
        const area = dx * ey - ex * dy
        if (Math.abs(area) < 0.01) continue
        const x0 = Math.ceil(Math.min(x, u[k], u[l])),
          x1 = Math.max(x, u[k], u[l])
        const y0 = Math.ceil(Math.min(y, v[k], v[l])),
          y1 = Math.max(y, v[k], v[l])
        for (let row = y0; row <= y1; row++)
          for (let col = x0; col <= x1; col++) {
            const s = ((col - x) * ey - (row - y) * ex) / area
            if (s < 0 || s > 1) continue
            const t = ((row - y) * dx - (col - x) * dy) / area
            if (t < 0 || s + t > 1) continue
            const at = row * size + col
            depth[at] = Math.max(depth[at], w[i] + (w[k] - w[i]) * s + (w[l] - w[i]) * t)
          }
      }
    }
    for (let i = 0; i < count; i++) {
      const j = i * 3
      const cos = nx * normals[j] + ny * normals[j + 1] + nz * normals[j + 2]
      if (cos < 0.08) continue
      const solidAngle = cos * (0.86 + 0.36 * ny)
      weight[i] += solidAngle
      // 掠射方向需要更大偏移，避免把共面的相邻三角形当作遮挡。
      const gap = depth[Math.round(v[i]) * size + Math.round(u[i])] - w[i]
      if (gap * cos > 0.83) blocked[i] += solidAngle
    }
  }
  const result = new Uint8Array(count)
  for (let i = 0; i < count; i++) if (weight[i]) result[i] = Math.round((255 * blocked[i]) / weight[i])
  return result
}
