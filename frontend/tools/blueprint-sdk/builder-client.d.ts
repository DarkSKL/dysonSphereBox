import type {BuilderClient} from '../../src/packages/blueprint-builder/api/contract'
export type * from '../../src/packages/blueprint-builder/api/contract'
export declare function connectBuilder(
  frame: HTMLIFrameElement,
  options?: {
    /** 等待加载与握手的毫秒数，默认 30000。 */
    timeout?: number
    /** 等待调用结果的毫秒数，默认 120000。超时不等同于取消命令。 */
    callTimeout?: number
  },
): Promise<BuilderClient>
