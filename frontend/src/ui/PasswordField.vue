<script setup lang="ts">
import { ref, watch } from "vue";
import Icon from "./Icon.vue";

const props = defineProps<{
  id: string;
  label: string;
  placeholder: string;
  busy: boolean;
  error?: string;
  hint?: string;
  autofocus?: boolean;
}>();
const value = defineModel<string>({ required: true });
const input = ref<HTMLInputElement>();
const visible = ref(false);

function focus() {
  input.value?.focus();
}
watch(() => props.error, (message) => {
  if (!message) return;
  visible.value = false;
  focus();
  input.value?.select();
}, { flush: "post" });
defineExpose({ focus });
</script>

<template>
  <div class="password-field">
    <div class="field-title">
      <label :for="id">{{ label }}</label>
      <slot />
    </div>
    <div class="password-input" :class="{ invalid: error }">
      <Icon name="lock" :size="18" />
      <input
        :id="id" ref="input" v-model="value"
        :type="visible ? 'text' : 'password'" :placeholder="placeholder"
        :readonly="busy" :autofocus="autofocus" autocomplete="off" autocapitalize="off"
        :spellcheck="false" :aria-invalid="!!error" :aria-describedby="id + '-feedback'" required
      />
      <button type="button" class="icon-button" :disabled="busy"
        :aria-label="(visible ? '隐藏' : '显示') + label" :title="visible ? '隐藏密码' : '显示密码'"
        @mousedown.prevent @click="visible = !visible">
        <Icon :name="visible ? 'hidden' : 'eye'" :size="18" />
      </button>
    </div>
    <div :id="id + '-feedback'" class="field-feedback">
      <p v-if="error" role="alert" class="error"><Icon name="alert" :size="15" />{{ error }}</p>
      <span v-else>{{ hint }}</span>
    </div>
  </div>
</template>

<style scoped>
.field-title, .password-input, .field-feedback p {
  display: flex;
  align-items: center;
  gap: 8px;
}
.field-title { justify-content: space-between; margin-bottom: 8px; font-weight: 500; }
.password-input {
  min-height: 48px;
  padding: 0 2px 0 14px;
  border-radius: var(--radius);
  border: 1px solid var(--control);
  background: var(--page);
  color: var(--muted);
  transition: border-color var(--ease), box-shadow var(--ease), background var(--ease);
}
.password-input:focus-within {
  border-color: var(--fg);
  box-shadow: 0 0 0 3px #ffffff14;
  color: var(--fg);
}
.password-input.invalid {
  color: var(--error);
  border-color: var(--error);
  background: color-mix(in srgb, var(--error-bg) 42%, var(--page));
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--error) 12%, transparent);
}
.password-input input {
  padding-inline: 2px;
  border: none;
  background: transparent;
  color: var(--fg);
  outline: none;
}
.password-input input:focus-visible { box-shadow: none; }
input[type="password"]:not(:placeholder-shown) { letter-spacing: 0.14em; }
input::-ms-reveal { display: none; }
.field-feedback {
  padding-top: 6px;
  min-height: 28px;
  font-size: 13px;
  color: var(--muted);
}
.field-feedback p { gap: 6px; animation: reveal var(--ease); }
@media (forced-colors: active) {
  .password-input:focus-within { outline: 2px solid Highlight; }
}
</style>
