<script setup lang="ts">
import { computed, ref, useId } from "vue";
import { assetUrl, defaultBackgrounds, maxBackgrounds } from "../../models/presentation";
import Icon from "../../ui/Icon.vue";
import { bitesPerSlide, secondsWithoutFood } from "../snake/background";

const props = defineProps<{
  paths: string[];
  preview: (path: string) => string | undefined;
  uploading: boolean;
  error?: string;
}>();
const emit = defineEmits<{ change: [paths: string[]]; upload: [files: File[]] }>();
const input = ref<HTMLInputElement>();
const hintId = useId();
const hovering = ref(false);
const images = computed(() => props.paths.length ? props.paths : defaultBackgrounds);

function select() {
  const field = input.value!;
  emit("upload", Array.from(field.files ?? []));
  field.value = "";
}
function drop(event: DragEvent) {
  hovering.value = false;
  if (event.dataTransfer) emit("upload", Array.from(event.dataTransfer.files));
}
function move(from: number, step: number) {
  const paths = [...props.paths];
  paths.splice(from + step, 0, ...paths.splice(from, 1));
  emit("change", paths);
}
</script>

<template>
  <section class="gallery" aria-label="首页背景图集" :class="{ hovering }"
    @dragover.prevent="hovering = !!$event.dataTransfer?.types.includes('Files')"
    @dragleave.self="hovering = false" @drop.prevent="drop">
    <div class="heading">
      <h3>首页背景</h3>
      <span v-if="paths.length" class="source">自定义 {{ paths.length }} / {{ maxBackgrounds }}</span>
      <span v-else class="source built-in"><Icon name="layers" :size="14" />默认图集</span>
      <p class="rule muted">
        {{ images.length === 1 ? "单张固定显示" :
          `小蛇进食 ${bitesPerSlide} 次或连续 ${secondsWithoutFood} 秒未进食时换图` }}
      </p>
      <button v-if="paths.length" class="text-button" type="button" aria-label="恢复默认背景图集"
        @click="emit('change', [])"><Icon name="reset" :size="14" />恢复默认</button>
      <button v-else class="button" type="button" :aria-describedby="hintId" title="多选或拖入图片，替换默认图集"
        @click="input?.click()">
        <Icon name="upload" :size="16" />{{ uploading ? "上传中…" : hovering ? "松开上传" : "上传图集" }}
      </button>
    </div>
    <div class="strip" :class="{ defaults: !paths.length }">
      <div v-for="(path, i) in images" :key="path" class="photo">
        <img :src="assetUrl(preview(path) || '') || undefined" :alt="`${paths.length ? '自定义' : '默认'}背景图 ${i + 1}`" />
        <div v-if="paths.length" class="actions">
          <button type="button" :aria-label="`前移第 ${i + 1} 张背景图`" :disabled="i === 0"
            @click="move(i,-1)"><Icon name="back" :size="15" /></button>
          <button type="button" :aria-label="`后移第 ${i + 1} 张背景图`" :disabled="i === paths.length - 1"
            @click="move(i,1)"><Icon name="arrow" :size="15" /></button>
          <button type="button" :aria-label="`移除第 ${i + 1} 张背景图`"
            @click="emit('change', paths.filter(p => p !== path))"><Icon name="trash" :size="15" /></button>
        </div>
      </div>
      <input ref="input" type="file" hidden multiple aria-label="选择背景图" accept="image/jpeg,image/png,image/webp"
        @input.stop @change="select" />
      <button v-if="paths.length && paths.length < maxBackgrounds" type="button" class="add"
        :aria-describedby="hintId" @click="input?.click()">
        <Icon name="plus" :size="20" />
        {{ uploading ? "上传中…" : hovering ? "松开上传" : "添加图片" }}
      </button>
    </div>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p :id="hintId" class="hint muted">
      <span>可拖入 PNG / JPG / WebP · 最多 {{ maxBackgrounds }} 张 · 每张 ≤ 5 MB</span>
      <span><Icon name="eye" :size="14" />保存后公开黑白缩略图</span>
    </p>
  </section>
</template>

<style scoped>
.gallery {
  grid-column: 1 / -1;
  min-width: 0;
  padding-top: 16px;
  border-top: 1px solid var(--line);
  font-size: 13px;
}
.heading, .source, .actions, .hint, .hint span { display: flex; align-items: center; }
.heading { gap: 4px 12px; flex-wrap: wrap; }
.source {
  gap: 5px;
  padding: 2px 8px;
  border-radius: 6px;
  background: var(--raised);
  color: var(--fg);
  font-weight: 500;
  font-size: 12px;
}
.built-in {
  color: var(--success);
  background: color-mix(in srgb, var(--success) 12%, var(--sheet));
}
.heading button { margin-left: auto; padding-inline: 10px; }
.strip { display: flex; flex-wrap: wrap; gap: 12px; margin: 12px 0; }
.defaults {
  display: grid;
  grid-template-columns: repeat(8, minmax(0, 1fr));
  gap: 4px;
  overflow: hidden;
  border-radius: var(--radius);
}
.defaults .photo { width: 100%; border: 0; border-radius: 0; }
.photo, .add {
  width: 120px;
  overflow: hidden;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 8px;
}
.photo img {
  display: block;
  width: 100%;
  aspect-ratio: 1.6;
  object-fit: cover;
  filter: grayscale(1);
}
.actions button {
  display: grid;
  place-items: center;
  flex: 1;
  min-height: 36px;
  color: var(--muted);
}
.actions button:enabled:hover { color: var(--fg); background: var(--hover); }
.actions button:last-child:hover { color: var(--error); }
.add {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  border: 1px dashed var(--control);
  color: var(--muted);
  min-height: 76px;
}
.add:hover, .hovering :is(.add, .button) { color: var(--fg); border-color: var(--muted); background: var(--raised); }
.hovering > * { pointer-events: none; }
.hint { justify-content: space-between; flex-wrap: wrap; gap: 4px 16px; font-size: 12px; }
.hint span { gap: 6px; text-wrap: balance; }
.error { margin-bottom: 6px; }
@container (max-width: 840px) {
  .defaults { grid-template-columns: repeat(4, minmax(0, 1fr)); }
}
@container (max-width: 640px) {
  .heading { column-gap: 8px; }
  .rule { order: 1; flex-basis: 100%; }
}
@container (max-width: 490px) {
  .strip:not(.defaults) { gap: 8px; }
  .photo, .add { width: calc((100% - 8px) / 2); }
  .actions button { min-height: 44px; }
}
@container (max-width: 340px) {
  .heading button svg { display: none; }
}
</style>
