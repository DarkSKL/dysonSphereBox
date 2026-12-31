// 文件职责：维护星图 WebGL 资源、线性 HDR 输出和设备降级。
// 使用：每次重建上下文时创建独立图层，复用戴森球场景的 UnrealBloomPass 管线。
// 边界：无浮点帧缓冲或着色器链接失败时，由场景切到独立的二维画布；两种画布不混用上下文。

import {Scene, WebGLRenderer} from 'three'
import {PostProcess} from '../../../../packages/dyson-sphere/src/layers/postprocess'
import type {StarCatalog} from './catalog'
import type {Orbit} from './orbit'
import {PlanetLayer} from './planet-layer'
import type {PlanetarySystem} from './planetary-system'
import {SkyLayer} from './sky'
import {StarLayer} from './stars'
import type {StarmapProps} from './types'

// =============== 高动态范围管线 ===============
// 说明：透明天体从远到近预乘混合，亮度阈值以上才进入泛光。浅色模式与空星图跳过模糊链。
export class ChartRenderer {
  private readonly scene = new Scene()
  private readonly sky = new SkyLayer()
  private readonly stars = new StarLayer()
  private readonly planets = new PlanetLayer()
  private readonly post: PostProcess
  private shaderError = ''

  private constructor(private readonly renderer: WebGLRenderer, private readonly orbit: Orbit) {
    this.scene.add(this.sky.group, this.stars.mesh, this.planets.group)
    this.post = new PostProcess(renderer, this.scene, orbit.camera)
    renderer.debug.onShaderError = (gl, program, vertex, fragment) => {
      this.shaderError = gl.getProgramInfoLog(program) || gl.getShaderInfoLog(vertex)
        || gl.getShaderInfoLog(fragment) || '星图着色器链接失败'
    }
  }

  static create(canvas: HTMLCanvasElement, orbit: Orbit): ChartRenderer | null {
    const gl = canvas.getContext('webgl2', {alpha: false, antialias: false})
    if (!gl || gl.isContextLost() || !(gl.getExtension('EXT_color_buffer_float') || gl.getExtension('EXT_color_buffer_half_float'))) {
      return null
    }
    const renderer = new WebGLRenderer({canvas, context: gl, alpha: false, antialias: false})
    try {
      return new ChartRenderer(renderer, orbit)
    } catch (error) {
      renderer.dispose()
      throw error
    }
  }

  resize(width: number, height: number, ratio: number): void {
    this.renderer.setDrawingBufferSize(width, height, ratio)
    this.post.setSize(width, height, ratio)
  }

  render(catalog: StarCatalog, props: StarmapProps, time: number, day: number,
    system: PlanetarySystem | null, wheelMix: number): void {
    const {orbit, renderer, post} = this
    this.sky.update(orbit, props, renderer.getPixelRatio(), time, day, wheelMix)
    this.stars.update(catalog.stars, orbit.width, orbit.height, time, day, props.loading, system, orbit.systemMix)
    this.planets.update(system, orbit, day, renderer.getPixelRatio(), props.showLinks)
    post.setEnabled(day < .99 && catalog.stars.length > 0)
    post.setViewScale(Math.max(.32, Math.min(1, orbit.scale)))
    post.setBloom(.15 * (1 - day), 1.03)
    post.render()
    if (this.shaderError) throw new Error(this.shaderError)
  }

  dispose(): void {
    this.planets.dispose()
    this.stars.dispose()
    this.sky.dispose()
    this.scene.clear()
    this.post.dispose()
    this.renderer.dispose()
  }
}
