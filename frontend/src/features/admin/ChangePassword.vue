<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import { ApiError, isExample, request, sessionExpired } from "../../api/client";
import Icon from "../../ui/Icon.vue";
import Modal from "../../ui/Modal.vue";
import PasswordField from "../../ui/PasswordField.vue";

const props = defineProps<{ token: string }>();
const emit = defineEmits<{ close: []; changed: []; expired: [] }>();
const current = ref("");
const next = ref("");
const repeat = ref("");
const busy = ref(false);
const currentError = ref("");
const nextError = ref("");
const repeatError = ref("");
const saveError = ref("");
const controller = new AbortController();
onBeforeUnmount(() => controller.abort());

async function submit() {
  if (busy.value) return;
  saveError.value = "";
  currentError.value = nextError.value = repeatError.value = "";
  const bytes = new TextEncoder().encode(next.value).length;
  if (!current.value.trim()) currentError.value = "请输入当前密码";
  else if (bytes < 12 || bytes > 256) nextError.value = "新密码长度须为 12–256 字节";
  else if (next.value.trim() !== next.value) nextError.value = "新密码首尾不能有空白";
  else if (current.value.trim() === next.value) nextError.value = "请设置与当前密码不同的新密码";
  else if (next.value !== repeat.value) repeatError.value = "两次输入的新密码不一致";
  else {
    busy.value = true;
    try {
      await request("/admin/api/password", props.token, "POST", controller.signal, {
        currentPassword: current.value.trim(), newPassword: next.value,
      });
      emit("changed");
    } catch (cause) {
      if (controller.signal.aborted) return;
      if (sessionExpired(cause)) return emit("expired");
      if (cause instanceof ApiError && cause.status === 400) currentError.value = cause.message;
      else saveError.value = cause instanceof Error ? cause.message : "密码修改失败，请重试";
    } finally {
      busy.value = false;
    }
  }
}
</script>

<template>
  <Modal label="修改密码" @close="!busy && emit('close')">
    <div class="panel-heading">
      <h2>修改密码</h2>
      <button type="button" class="icon-button" aria-label="关闭修改密码" :disabled="busy" @click="emit('close')">
        <Icon name="close" />
      </button>
    </div>
    <p class="muted">{{ isExample ? "演示不会保存密码。输入 0000 可模拟当前密码错误。" : "密码更新后，所有设备都需要重新登录。" }}</p>
    <form autocomplete="off" @submit.prevent="submit">
      <PasswordField id="current-password" v-model="current" label="当前密码" placeholder="请输入当前密码"
        autofocus :busy="busy" :error="currentError" @update:model-value="currentError = ''; nextError = ''" />
      <PasswordField id="new-password" v-model="next" label="新密码" placeholder="请输入新密码"
        hint="12–256 字节，不能与当前密码相同" :busy="busy" :error="nextError" @update:model-value="nextError = ''; repeatError = ''" />
      <PasswordField id="repeat-password" v-model="repeat" label="确认新密码" placeholder="请再次输入新密码"
        :busy="busy" :error="repeatError" @update:model-value="repeatError = ''" />
      <p v-if="saveError" class="message error" role="alert">{{ saveError }}</p>
      <footer>
        <button type="button" class="button" :disabled="busy" @click="emit('close')">取消</button>
        <button class="button primary" :disabled="busy || !current || !next || !repeat" :aria-busy="busy">
          {{ busy ? "保存中…" : "保存新密码" }}
        </button>
      </footer>
    </form>
  </Modal>
</template>

<style scoped>
.panel-heading { margin-bottom: 8px; }
form { margin-top: 24px; display: grid; gap: 8px; }
footer { display: flex; justify-content: flex-end; gap: 12px; }
</style>
