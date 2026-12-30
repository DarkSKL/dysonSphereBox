import {createApp} from 'vue'
import BuilderWorkspace from './components/dysonSphere/builder/workspace.vue'
import {serveParent} from './packages/blueprint-builder/api/channel'
import './builder-preview.scss'

// 独立页面保留本地工程。作为嵌入内容时始终使用独立会话，不访问普通窗口的草稿、偏好或快捷栏。
const embed = new URLSearchParams(location.search).get('embed') === '1'
const isolated = embed || parent !== window
const instance = createApp(BuilderWorkspace, {standalone: true, isolated}).mount('#builder') as InstanceType<
  typeof BuilderWorkspace
>
const api = instance.api
window.DysonBlueprintBuilder = api
if (embed && parent !== window) serveParent(api)
window.dispatchEvent(new Event('dyson-blueprint-builder'))
