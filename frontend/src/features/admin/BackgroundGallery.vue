<script setup lang="ts">
import { computed, ref } from "vue";
import { assetUrl, defaultBackgrounds, maxBackgrounds } from "../../models/presentation";
import Icon from "../../ui/Icon.vue";
import { bitesPerSlide, secondsPerSlide } from "../snake/background";

const props = defineProps<{
  paths: string[];
  preview: (path: string) => string | undefined;
  uploading: boolean;
  error?: string;
}>();
const emit = defineEmits<{ change: [paths: string[]]; upload: [files: File[]] }>();
const input = ref<HTMLInputElement>();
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
      <span class="muted">{{ paths.length ? paths.length + " / " + maxBackgrounds : "默认山水" }}</span>
      <button v-if="paths.length" class="text-button" type="button" aria-label="恢复默认背景图集"
        @click="emit('change', [])"><Icon name="reset" :size="14" />恢复默认</button>
      <button v-else class="button" type="button" @click="input?.click()">
        <Icon name="upload" :size="16" />{{ uploading ? "上传中…" : hovering ? "松开以上传" : "上传图集" }}
      </button>
    </div>
    <p class="muted">
      {{ images.length === 1 ? "单张固定显示，添加图片后自动轮播。" :
        `贪吃蛇每吃到 ${bitesPerSlide} 个食物或棋盘运行满 ${secondsPerSlide} 秒，切换到下一张。` }}
    </p>
    <div class="strip" :class="{ defaults: !paths.length }">
      <div v-for="(path, i) in images" :key="path" class="photo">
        <img :src="assetUrl(preview(path) || '') || undefined" :alt="`背景图 ${i + 1}`" />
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
      <button v-if="paths.length && paths.length < maxBackgrounds" type="button" class="add" @click="input?.click()">
        <Icon name="plus" :size="20" />
        {{ uploading ? "上传中…" : hovering ? "松开以上传" : "添加图片" }}
      </button>
    </div>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p class="muted">可多选或拖入最多 {{ maxBackgrounds }} 张 PNG、JPG 或 WebP，单张不超过 5 MB。彩色图片自动转为黑白，保存后公开缩略图。</p>
  </section>
</template>

<style scoped>
.gallery {
  grid-column: 1 / -1;
  min-width: 0;
  padding-top: 14px;
  border-top: 1px solid var(--line);
  font-size: 13px;
}
.heading, .strip, .actions { display: flex; align-items: center; }
.heading { min-height: 32px; gap: 12px; }
.heading h3 { font-size: 16px; font-weight: 600; }
.heading button { margin-left: auto; font-size: 13px; padding-inline: 10px; }
.strip { align-items: stretch; flex-wrap: wrap; gap: 12px; margin: 12px 0; }
.defaults { display: grid; grid-template-columns: repeat(8, minmax(0, 1fr)); }
.defaults .photo { width: 100%; }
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
.error { margin-bottom: 6px; }
@container (max-width: 840px) {
  .defaults { grid-template-columns: repeat(4, minmax(0, 1fr)); }
}
@container (max-width: 490px) {
  .strip { gap: 8px; }
  .photo, .add { width: calc((100% - 8px) / 2); }
  .actions button { min-height: 44px; }
}
</style>
