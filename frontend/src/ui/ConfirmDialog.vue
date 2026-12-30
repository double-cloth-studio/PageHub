<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import Modal from "./Modal.vue";
import Icon from "./Icon.vue";

type Target = { id: string; name: string };
const prompt = ref<{ title: string; detail: string; action: string; targets: Target[]; positive: boolean }>();
let resolve: ((accepted: boolean) => void) | undefined;
function ask(title: string, detail: string, action: string, targets: Target[] = [], positive = false) {
  if (prompt.value) return Promise.resolve(false);
  prompt.value = { title, detail, action, targets, positive };
  return new Promise<boolean>((done) => {
    resolve = done;
  });
}
function finish(accepted: boolean) {
  prompt.value = undefined;
  resolve?.(accepted);
  resolve = undefined;
}
onBeforeUnmount(() => finish(false));
defineExpose({ ask });
</script>
<template>
  <Teleport to="body">
    <Modal v-if="prompt" :label="prompt.title" @close="finish(false)">
      <h2><Icon :name="prompt.positive ? 'play' : 'alert'" :size="22" />{{ prompt.title }}</h2>
      <p class="muted">{{ prompt.detail }}</p>
      <ul v-if="prompt.targets.length" aria-label="操作范围" tabindex="0">
        <li v-for="item in prompt.targets" :key="item.id">
          <strong>{{ item.name }}</strong><code>{{ item.id }}</code>
        </li>
      </ul>
      <footer>
        <button class="button" autofocus @click="finish(false)">取消</button>
        <button class="button" :class="prompt.positive ? 'primary' : 'danger'" @click="finish(true)">{{ prompt.action }}</button>
      </footer>
    </Modal>
  </Teleport>
</template>
<style scoped>
h2,
footer {
  display: flex;
  align-items: center;
  gap: 12px;
}
svg {
  color: var(--warning);
}
p {
  margin: 16px 0 24px;
}
svg[data-icon="play"] { color: var(--success); }
ul { max-height: 32dvh; overflow: auto; margin: -6px 0 20px; border-block: 1px solid var(--line); }
li { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; padding: 10px 0; overflow-wrap: anywhere; }
li + li { border-top: 1px solid var(--line); }
code { color: var(--muted); text-align: right; }
footer {
  justify-content: flex-end;
}
</style>
