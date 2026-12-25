// 每个 Worker 只初始化一次本地引擎。由 WASM 回调领取下一颗种子，搜索期间不生成完整星系。
import {callFindStars, ensureEngineLoaded, installFoundCallback, validateRawFoundResult} from './engine'
import {validateSearchRule, type SearchRule} from './search-plan'
import type {SeedParams} from './types'

function fail(error: unknown): void {
  self.postMessage({error: String(error)})
}

self.addEventListener('unhandledrejection', event => fail(event.reason))

self.onmessage = async ({data}: MessageEvent<{rule: SearchRule; params: SeedParams; seed: number}>) => {
  try {
    const {params} = data
    const rule = validateSearchRule(data.rule)
    let seed = data.seed
    await ensureEngineLoaded()
    installFoundCallback(async raw => {
      try {
        const result = validateRawFoundResult(raw, seed, params.starCount)
        return await new Promise<number>(resolve => {
          self.onmessage = ({data: next}: MessageEvent<number>) => {
            seed = next
            resolve(next)
          }
          self.postMessage(result)
        })
      } catch (error) {
        fail(error)
        return null
      }
    })
    callFindStars({...params, seed}, rule)
  } catch (error) {
    fail(error)
  }
}
