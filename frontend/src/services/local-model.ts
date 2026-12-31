import {useQuery} from '@tanstack/vue-query'
import {InstallLocalResource, LoadLocalModel, LocalModelStatus, SetLocalBackend, StopLocalModel} from '../../wailsjs/go/agent/AgentService'

// =============== 本地引擎状态与命令 ===============
// 说明：仅在管理页订阅期间回读进程与安装进度，连接凭据始终由 Go 持有。
export const localProviderId = 'dsbox-local'
export const localModel = {
  install: InstallLocalResource,
  load: LoadLocalModel,
  stop: StopLocalModel,
  setBackend: SetLocalBackend,
}
export function useLocalModelStatus() {
  return useQuery({
    queryKey: ['agent', 'local-model'],
    queryFn: () => LocalModelStatus(),
    refetchInterval: query => query.state.data?.busy ? 600 : 2500,
    retry: false,
  })
}
