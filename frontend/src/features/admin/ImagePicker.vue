<script setup lang="ts">
import { computed, ref, useId } from "vue";
import Icon from "../../ui/Icon.vue";

const props = defineProps<{
  label: string;
  custom: boolean;
  pending: boolean;
  uploading: boolean;
  error?: string;
}>();
const emit = defineEmits<{ change: [file: File]; reset: []; invalid: [message: string] }>();
const id = useId();
const input = ref<HTMLInputElement>();
const hovering = ref(false);
const title = computed(() => (props.custom ? "更换" : "上传") + props.label);

function select(event: Event) {
  const field = event.target as HTMLInputElement;
  const file = field.files?.[0];
  field.value = "";
  if (file) emit("change", file);
}
function drag(event: DragEvent) {
  if (!event.dataTransfer?.types.includes("Files")) return;
  event.dataTransfer.dropEffect = "copy";
  hovering.value = true;
}
function drop(event: DragEvent) {
  hovering.value = false;
  const files = event.dataTransfer?.files;
  if (!files?.length) return;
  if (files.length > 1) emit("invalid", "一次只能上传一张图片");
  else emit("change", files[0]);
}
</script>

<template>
  <div
    class="image-picker"
    :class="{ hovering, pending, invalid: error }"
    @dragover.prevent="drag"
    @dragleave.self="hovering = false"
    @drop.prevent="drop"
  >
    <input
      ref="input"
      type="file"
      hidden
      :aria-label="'选择' + label"
      accept="image/jpeg,image/png,image/webp"
      @input.stop
      @change="select"
    />
    <div class="image-preview">
      <slot />
      <span class="image-badge">
        <Icon :name="uploading ? 'reset' : hovering ? 'upload' : 'camera'" :size="16" />
      </span>
    </div>
    <div class="image-copy">
      <div class="image-title">
        <button type="button" :aria-describedby="id" :disabled="uploading" @click="input?.click()">
          {{ hovering ? "松开以上传" : uploading ? "上传中…" : title }}
        </button>
        <button
          v-if="custom && !uploading && !hovering"
          class="image-reset"
          type="button"
          :aria-label="'恢复默认' + label"
          @click="emit('reset')"
        >
          <Icon name="reset" :size="14" />恢复默认
        </button>
      </div>
      <p v-if="error && !hovering" class="error" role="alert">{{ error }}</p>
      <p v-else-if="pending && !hovering && !uploading" class="image-ready" role="status">
        <Icon name="check" :size="15" />已上传，保存后生效
      </p>
      <p v-else class="image-hint">{{ hovering ? "将替换当前" + label : "点击选择或拖入图片" }}</p>
      <p :id="id" class="image-format">PNG / JPG / WebP · 最大 5 MB</p>
    </div>
  </div>
</template>

<style scoped>
.image-picker {
  --preview-size: 88px;
  --icon-size: 60px;
  position: relative;
  isolation: isolate;
  display: flex;
  align-items: center;
  gap: 24px;
  min-height: 128px;
  padding: 20px;
  border: 1px dashed var(--control);
  border-radius: 10px;
  color: var(--fg);
  background: var(--sheet);
  transition:
    background-color var(--ease),
    border-color var(--ease);
}
.image-picker::before {
  content: "";
  position: absolute;
  inset: 0;
  z-index: -1;
  border-radius: inherit;
  background-image: radial-gradient(circle, var(--edge) 1px, transparent 1px);
  background-size: 12px 12px;
  mask-image: linear-gradient(90deg, #0009, transparent 60%);
}
.image-preview {
  position: relative;
  flex: none;
  display: grid;
  place-items: center;
  width: var(--preview-size);
  height: var(--preview-size);
  border-radius: 18%;
  background: var(--raised);
  box-shadow:
    0 0 0 1px var(--edge),
    0 6px 16px #0004;
}
.image-preview :slotted(img) {
  width: 100%;
  height: 100%;
  border-radius: inherit;
  object-fit: cover;
}
.image-preview :slotted(img.project-icon) {
  object-fit: contain;
  padding: 8px;
}
.image-badge {
  position: absolute;
  inset: auto -6px -6px auto;
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  border: 2px solid var(--sheet);
  border-radius: 50%;
  background: var(--fg);
  color: var(--page);
  transition:
    transform var(--ease),
    background-color var(--ease);
}
.image-copy {
  color: var(--muted);
  font-size: 13px;
}
.image-title,
.image-reset,
.image-ready {
  display: flex;
  align-items: center;
  gap: 4px;
}
.image-title {
  gap: 14px;
  min-height: 32px;
}
.image-title > button:first-child {
  color: var(--fg);
  font-weight: 600;
  font-size: 16px;
}
.image-title > button:first-child::after {
  content: "";
  position: absolute;
  inset: 0;
  border-radius: 10px;
}
.image-title > button:first-child:is(:active, :focus-visible) {
  transform: none;
  outline: none;
}
.image-title > button:first-child:focus-visible::after {
  outline: 2px solid var(--fg);
  outline-offset: 3px;
}
.image-reset {
  position: relative;
  min-height: 32px;
  white-space: nowrap;
}
.image-reset:hover {
  color: var(--strong);
}
.image-format {
  margin-top: 4px;
  font-size: 12px;
}
.image-picker.invalid {
  border-color: var(--error);
}
.image-picker:has(.image-title > button:first-child:hover) {
  border-color: var(--muted);
  background-color: var(--raised);
}
.image-picker:has(.image-title > button:first-child:hover) .image-badge {
  transform: translateY(-2px);
}
.image-picker.hovering {
  border-color: var(--success);
  background: color-mix(in srgb, var(--success) 10%, var(--sheet));
}
.image-picker.hovering > * {
  pointer-events: none;
}
.image-ready,
.hovering .image-title button {
  color: var(--success);
}
.hovering .image-badge,
.pending .image-badge {
  background: var(--success);
}
.image-badge [data-icon="reset"] {
  animation: turn 700ms linear infinite;
}
@media (max-width: 740px) {
  .image-picker {
    --preview-size: 72px;
    --icon-size: 48px;
    min-height: 112px;
    padding: 12px 16px;
    gap: 20px;
  }
  .image-title {
    gap: 12px;
  }
  .image-reset {
    min-height: 40px;
  }
}
@media (max-width: 380px) {
  .image-picker {
    --preview-size: 60px;
    --icon-size: 40px;
    gap: 16px;
    padding-inline: 12px;
  }
  .image-title {
    gap: 8px;
  }
}
</style>
