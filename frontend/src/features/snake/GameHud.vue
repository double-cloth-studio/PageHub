<script setup lang="ts">
import Icon from "../../ui/Icon.vue";
import BiteHearts from "./BiteHearts.vue";
import BrokenHeart from "./BrokenHeart.vue";
import type { HeartProgress } from "./effects";
defineProps<{ mode: string; score: number; progress: HeartProgress; speed: number; desktop: boolean }>();
const emit = defineEmits<{ close: []; pause: []; reset: [] }>();
</script>
<template>
  <section class="game-interface" aria-label="贪吃蛇">
    <div class="game-hud">
      <div>
        <BiteHearts :progress="progress" :score="score" :broken="mode === 'GAME_DEAD'" />
      </div>
      <div>
        <Icon name="speed" :size="16" />速度
        <strong :key="speed" class="mono">{{ speed }}</strong> 格/秒
      </div>
      <button
        class="text-button"
        :disabled="mode === 'GAME_DEAD' || mode === 'GAME_WON'"
        @click="emit('pause')"
      >
        <Icon :name="mode === 'GAME_PAUSED' ? 'play' : 'pause'" :size="16" />{{
          mode === "GAME_PAUSED" ? "继续" : "暂停"
        }}
      </button>
      <button class="icon-button" aria-label="退出游戏" title="退出游戏" @click="emit('close')">
        <Icon name="close" />
      </button>
    </div>
    <div
      v-if="mode !== 'GAME_RUNNING'"
      class="game-result"
      :class="{ collision: mode === 'GAME_DEAD' }"
    >
      <BrokenHeart v-if="mode === 'GAME_DEAD'" />
      <Icon v-else :name="mode === 'GAME_WON' ? 'trophy' : 'pause'" :size="32" />
      <h2 aria-live="polite">
        {{ mode === "GAME_DEAD" ? "游戏结束" : mode === "GAME_WON" ? "已通关" : "游戏暂停" }}
      </h2>
      <p>本局收集了 {{ score }} 颗爱心</p>
      <div>
        <button v-if="mode === 'GAME_PAUSED'" class="button primary" @click="emit('pause')">
          继续游戏<Icon name="play" :size="16" />
        </button>
        <button class="button" :class="{ primary: mode !== 'GAME_PAUSED' }" @click="emit('reset')">
          <Icon name="reset" :size="16" />重新开始
        </button>
        <button class="text-button" @click="emit('close')">
          <Icon name="home" :size="16" />返回首页
        </button>
      </div>
    </div>
    <p v-if="!desktop" class="game-help">在棋盘上滑动手指转向</p>
    <p v-else class="game-help">
      方向键或点击棋盘转向　 Shift + <Icon name="arrowUp" :size="16" /> /
      <Icon name="arrowDown" :size="16" /> 调速　 空格暂停　 Esc 退出
    </p>
  </section>
</template>
