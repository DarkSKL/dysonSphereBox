import {createApp} from 'vue'
import {VueQueryPlugin} from '@tanstack/vue-query'
import {queryClient} from './services/query'
import StudioApp from './studio/StudioApp.vue'
import './style.scss'
import './studio/studio.scss'

// 独立窗口不安装主程序路由。设计器状态只属于本进程中已核验的账号。
document.title = '戴森球盒子 · 主题设计器'
createApp(StudioApp).use(VueQueryPlugin, {queryClient}).mount('#app')
