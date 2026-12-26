<script setup lang="ts">
// 说明：条件集与星系统计共用连接符和添加入口；单行内容交给调用方。
const props = defineProps<{rows: readonly number[]; disabled: boolean; atLimit: boolean}>()
const emit = defineEmits<{(event: 'add-and'): void; (event: 'add-or', row: number): void}>()
</script>

<template>
  <!-- ~ 两层规则列表 -->
  <!-- * 说明：块之间为且，块内为或；只有当前块底部的按钮能向该块添加行 -->
  <div class="logic-rows">
    <template v-for="(size, row) in props.rows" :key="row">
      <span v-if="row > 0" class="logic-connector">与</span>
      <div class="logic-block">
        <template v-for="entry in size" :key="entry">
          <span v-if="entry > 1" class="logic-connector">或</span>
          <slot :row="row" :column="entry - 1" />
        </template>
        <n-button size="tiny" :disabled="props.disabled || props.atLimit" @click="emit('add-or', row)">添加或规则</n-button>
      </div>
    </template>
    <n-button size="tiny" :disabled="props.disabled || props.atLimit" @click="emit('add-and')">
      添加与规则
    </n-button>
  </div>
</template>

<style scoped lang="scss">
.logic-rows, .logic-block { display: grid; gap: 8px; min-width: 0; }
.logic-block { padding: 10px; border: 1px solid var(--ds-border-subtle); border-radius: 4px; background: var(--ds-bg-panel); }
.logic-rows > :deep(.n-button), .logic-block > :deep(.n-button) { justify-self: start; }
.logic-connector { color: var(--ds-text-secondary); font-size: 12px; }
.logic-rows > .logic-connector { padding-inline-start: 10px; }
</style>
