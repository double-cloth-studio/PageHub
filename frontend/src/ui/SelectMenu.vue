<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId } from "vue";
import Icon from "./Icon.vue";

const props = defineProps<{
  label: string;
  options: readonly { title: string; value: string; icon: string }[];
  icon?: string;
  disabled?: boolean;
  placeholder?: string;
}>();
const value = defineModel<string>({ required: true });
const selected = computed(() => props.options.findIndex((item) => item.value === value.value));
const id = useId();
const field = ref<HTMLElement>();
const active = ref(-1);
const menu = ref<HTMLElement>();
function positionMenu() {
  if (!open.value || !menu.value || !field.value) return;
  const box = field.value.getBoundingClientRect();
  const list = menu.value;
  const bounds = field.value.closest(".registration-scroll")?.getBoundingClientRect();
  const below = (bounds?.bottom ?? window.innerHeight) - box.bottom - 12;
  const above = box.top - (bounds?.top ?? 0) - 12;
  const upward = below < Math.min(340, list.scrollHeight) && above > below;
  list.style.top = upward ? "auto" : "calc(100% + 6px)";
  list.style.bottom = upward ? "calc(100% + 6px)" : "auto";
  list.style.maxHeight = Math.max(44, Math.min(440, upward ? above : below)) + "px";
  list.style.maxWidth = (bounds?.width ?? window.innerWidth) - 24 + "px";
  list.style.right = Math.min(0, box.right - list.offsetWidth - (bounds?.left ?? 0) - 12) + "px";
}
const open = computed(() => active.value >= 0);
function highlight(index: number) {
  if (!props.options.length || props.disabled) return;
  active.value = (index + props.options.length) % props.options.length;
  nextTick(() => {
    positionMenu();
    const option = document.getElementById(id + "-" + active.value);
    const list = menu.value;
    if (!list || !option) return;
    if (option.offsetTop < list.scrollTop) list.scrollTop = option.offsetTop;
    else if (option.offsetTop + option.offsetHeight > list.scrollTop + list.clientHeight)
      list.scrollTop = option.offsetTop + option.offsetHeight - list.clientHeight;
  });
}
function choose(index: number) {
  value.value = props.options[index]!.value;
  active.value = -1;
}
function keyboard(event: KeyboardEvent) {
  if (event.altKey || event.ctrlKey || event.metaKey || event.isComposing) return;
  switch (event.key) {
    case "ArrowDown":
    case "ArrowUp":
      highlight(open.value ? active.value + (event.key === "ArrowDown" ? 1 : -1) : Math.max(0, selected.value));
      break;
    case "Home":
      highlight(0);
      break;
    case "End":
      highlight(props.options.length - 1);
      break;
    case "Escape":
      if (!open.value) return;
      active.value = -1;
      break;
    case "Enter":
    case " ":
      if (open.value) choose(active.value);
      else highlight(Math.max(0, selected.value));
      break;
    default:
      return;
  }
  event.preventDefault();
  event.stopPropagation();
}
function outside(event: PointerEvent) {
  if (!field.value?.contains(event.target as Node)) active.value = -1;
}
let container: Element | null | undefined;
onMounted(() => {
  container = field.value?.closest(".registration-scroll");
  container?.addEventListener("scroll", positionMenu, { passive: true });
  document.addEventListener("pointerdown", outside);
  window.addEventListener("resize", positionMenu);
});
onBeforeUnmount(() => {
  container?.removeEventListener("scroll", positionMenu);
  document.removeEventListener("pointerdown", outside);
  window.removeEventListener("resize", positionMenu);
});
</script>
<template>
  <div ref="field" class="select-field">
    <button
      type="button"
      :disabled="disabled || !options.length"
      class="select-trigger"
      role="combobox"
      aria-haspopup="listbox"
      :aria-label="label"
      :aria-expanded="open"
      :aria-controls="id"
      :aria-activedescendant="open ? id + '-' + active : undefined"
      @keydown="keyboard"
      @blur="active = -1"
      @click="open ? (active = -1) : highlight(Math.max(0, selected))"
    >
      <Icon :name="icon || options[selected]?.icon || 'grid'" :size="17" />
      <span>{{ options[selected]?.title || placeholder || '请选择' }}</span>
      <Icon name="down" :size="16" />
    </button>
    <ul ref="menu" v-show="open" :id="id" role="listbox" :aria-label="label" @mousedown.prevent>
      <li
        v-for="(item, index) in options"
        :id="id + '-' + index"
        :key="item.value"
        role="option"
        :aria-selected="value === item.value"
        :class="{ highlighted: active === index }"
        @pointermove="active = index"
        @click="choose(index)"
      >
        <Icon :name="item.icon" :size="17" /><span>{{ item.title }}</span>
        <Icon v-if="value === item.value" name="check" :size="16" />
      </li>
    </ul>
  </div>
</template>
<style scoped>
.select-field {
  position: relative;
  min-width: 0;
}
.select-trigger,
li {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  width: 100%;
  min-height: 42px;
  border-radius: var(--radius);
  white-space: nowrap;
  cursor: pointer;
}
.select-trigger {
  background: var(--surface);
  border: 1px solid var(--control);
  box-shadow: var(--inset);
}
.select-trigger span {
  overflow: hidden;
  text-overflow: ellipsis;
}
.select-trigger:is(:hover, [aria-expanded="true"]) {
  border-color: var(--muted);
  background: var(--raised);
}
.select-trigger svg:last-child,
li [data-icon="check"] {
  margin-left: auto;
  transition: transform var(--ease);
}
[aria-expanded="true"] svg:last-child {
  transform: rotate(180deg);
}
ul {
  position: absolute;
  z-index: 4;
  inset: calc(100% + 6px) 0 auto auto;
  width: max-content;
  min-width: 100%;
  max-width: calc(100vw - 24px);
  overflow-y: auto;
  overscroll-behavior: contain;
  max-height: min(320px, 50dvh);
  background: var(--surface);
  border: 1px solid var(--edge);
  box-shadow: var(--shadow);
  border-radius: 12px;
  padding: 4px;
  animation: reveal var(--panel);
}
li {
  color: var(--muted);
}
li span { white-space: normal; overflow-wrap: anywhere; }
li.highlighted {
  color: var(--fg);
  background: var(--hover);
}
li[aria-selected="true"] {
  color: var(--strong);
}
li [data-icon="check"] {
  color: var(--success);
}
@media (pointer: coarse), (max-width: 767px) {
  .select-trigger,
  li {
    min-height: 44px;
    gap: 6px;
    padding-inline: 8px;
  }
}
</style>
