<script setup lang="ts">
import {useControlChat} from '../../../composables/useControlChat'
import {boxWorkspaceTarget, gameWorkspaceTarget} from '../../../services/control-navigation'

// 工作区只切换路由，不修改权限或中断后台工具。
const {assistantType, game} = useControlChat()
</script>

<template>
  <nav aria-label="助手工作区">
    <span v-if="assistantType === 'box'" aria-current="page">盒子助手</span>
    <router-link v-else :to="boxWorkspaceTarget()">盒子助手</router-link>
    <span v-if="assistantType === 'game'" aria-current="page">游戏助手</span>
    <router-link v-else :to="gameWorkspaceTarget()">{{ game.status.value?.threat?.active ? '黑雾警报' : '游戏助手' }}</router-link>
    <button v-if="assistantType === 'box' && (game.status.value?.threat?.active || ['auto','forbidden'].includes(game.stage.value))"
      type="button" @click="game.emergency">游戏急停</button>
  </nav>
</template>

<style scoped>
nav { display: flex; align-items: center; gap: 2px; pointer-events: auto; font-size: 13px; white-space: nowrap; }
span, a, button { padding: 5px 9px; border-radius: 5px; }
span { background: var(--ds-bg-panel); color: var(--ds-text-primary); font-weight: 700; }
a { color: var(--ds-text-secondary); text-decoration: none; }
a:hover { color: var(--ds-info); }
button { border: 0; background: transparent; color: var(--ds-error); cursor: pointer; }
@container (max-width: 700px) { span { display: none; } a { padding: 3px; } }
</style>
