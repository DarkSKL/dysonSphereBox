<script setup lang="ts">
import {computed} from 'vue'
import type {ContextEntry} from '../../../services/agent-context'
import {amount, projectUsage} from '../../../services/context-usage'

// =============== 当前请求的授权指标 ===============
// 仅投影本轮数字。缓存不是另一份输入，供应商计费和代理额外内容无法从本机 JSON 推断。
const props = defineProps<{entry: ContextEntry}>()
const emit = defineEmits<{back: []}>()
const usage = computed(() => projectUsage(props.entry.body))
</script>

<template>
  <!-- ~ 单轮诊断 -->
  <div class="row">
    <n-button size="small" @click="emit('back')">返回列表</n-button>
    <h3>主控用量{{ usage?.round !== undefined ? ' · 第 ' + amount(usage.round) + ' 轮' : '' }}</h3>
  </div>
  <p v-if="!usage">此记录缺少可识别的用量数据。请刷新或查看另一轮请求。</p>
  <section v-else class="usage">
    <!-- ~ 供应商回报 -->
    <p v-if="usage.reason" role="alert">请求异常 · {{ usage.reason }}</p>
    <h4>模型回报 · Token</h4>
    <dl class="numbers">
      <div><dt>总输入</dt><dd>{{ amount(usage.input) }}</dd></div>
      <div><dt>缓存命中</dt><dd>{{ amount(usage.cached) }}</dd></div>
      <div><dt>非缓存输入</dt><dd>{{ amount(usage.uncached) }}</dd></div>
      <div><dt>输出</dt><dd>{{ amount(usage.output) }}</dd></div>
    </dl>
    <p>非缓存输入 = 总输入 − 缓存命中。模型未返回计量时显示“未知”。</p>

    <!-- ~ 请求体与本地组装 -->
    <div class="meter">
      <h3>请求体</h3>
      <strong>{{ amount(usage.request) }}{{ usage.request === undefined ? '' : ' B' }}</strong>
    </div>
    <h4>请求分项估算 · 字节（B）</h4>
    <dl class="parts">
      <div><dt>消息合计</dt><dd>{{ amount(usage.messages) }}</dd></div>
      <div><dt>工具定义</dt><dd>{{ amount(usage.tools) }}</dd></div>
      <template v-if="usage.hasSplit">
        <div v-for="item in usage.split" :key="item.label"><dt>{{ item.label }}</dt><dd>{{ amount(item.bytes) }}</dd></div>
      </template>
    </dl>
    <p v-if="!usage.hasSplit">此记录没有消息明细。</p>
    <p>消息细项已计入合计。字节不能直接换算成 Token，网关额外注入的内容未知。</p>
    <div class="meter">
      <p class="copy">工具候选 {{ amount(usage.candidates) }} · 选中 {{ amount(usage.chosen) }} · 淘汰 {{ amount(usage.dropped) }}</p>
      <p>选择 {{ amount(usage.selection) }}{{ usage.selection === undefined ? '' : ' ms' }} · 请求 {{ amount(usage.duration) }}{{ usage.duration === undefined ? '' : ' ms' }}</p>
    </div>
  </section>
</template>

<style scoped>
.usage { font-size: 13px; font-variant-numeric: tabular-nums; }
h4 { margin: 11px 0 5px; font-size: 13px; }
.meter { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 12px; padding: 6px 0; border-top: 1px solid var(--ds-border-subtle); }
.meter strong { font-size: 15px; }
dl { display: grid; margin: 0; gap: 4px 18px; }
.numbers { grid-template-columns: repeat(4, minmax(0, 1fr)); }
dt { color: var(--ds-text-secondary); font-size: 12px; }
dd { margin: 0; }
.numbers dd { font-size: 18px; font-weight: 600; }
.parts { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.parts div { display: flex; justify-content: space-between; gap: 8px; padding: 2px 0; }
@container (max-width: 410px) {
  .numbers { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .parts { grid-template-columns: 1fr; gap: 0; }
}
</style>
