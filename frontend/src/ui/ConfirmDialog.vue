<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import Modal from "./Modal.vue";
import Icon from "./Icon.vue";

const prompt = ref<{ title: string; detail: string; action: string }>();
let resolve: ((accepted: boolean) => void) | undefined;
function ask(title: string, detail: string, action: string) {
  if (prompt.value) return Promise.resolve(false);
  prompt.value = { title, detail, action };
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
      <h2><Icon name="alert" :size="22" />{{ prompt.title }}</h2>
      <p class="muted">{{ prompt.detail }}</p>
      <footer>
        <button class="button" autofocus @click="finish(false)">取消</button>
        <button class="button danger" @click="finish(true)">{{ prompt.action }}</button>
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
footer {
  justify-content: flex-end;
}
</style>
