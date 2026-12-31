<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { select } from "d3-selection";
import { zoom, zoomIdentity, type D3ZoomEvent } from "d3-zoom";
import { gsap } from "gsap";
import type { AppEntry } from "../../models/app";
import Brand from "../../ui/Brand.vue";
import AppStatus from "../../ui/AppStatus.vue";
import SearchField from "../../ui/SearchField.vue";
import "./projects.css";
import Icon from "../../ui/Icon.vue";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import {
  glide, heldGlide, limitProjectPan, pinchCenter, projectContentFrames, projectLayout, type ProjectSource,
} from "./project-layout";
import { createDragMotion } from "./drag-motion";
import { searchProjects } from "./project-search";

const props = defineProps<{
  apps: AppEntry[];
  loading: boolean;
  failed: boolean;
  sources: ProjectSource[];
}>();
const emit = defineEmits<{
  close: [];
  ready: [];
  retry: [];
  prepare: [count: number, bounds: DOMRectReadOnly];
}>();
const homeUrl = import.meta.env.BASE_URL;
const root = ref<HTMLElement>();
const plane = ref<HTMLElement>();
const query = ref("");
const list = ref(false);
const search = ref<InstanceType<typeof SearchField>>();
const surface = ref<HTMLElement>();
const scale = ref(1);
const cardScale = ref(1);
const panning = ref(false);
const width = ref(window.innerWidth);
const height = ref(window.innerHeight);
const matches = computed(() => searchProjects(props.apps, query.value));
const layout = computed(() =>
  projectLayout(matches.value.length, width.value, height.value, { top: 0, bottom: 0 }),
);
const camera = { x: 0, y: 0, k: 1 };
let observer: ResizeObserver;
let animation: gsap.core.Timeline | undefined;
let cameraTween: gsap.core.Tween | undefined;
let zoomTarget: number | undefined;
let dragged = false;
let samples: { x: number; y: number; time: number }[] = [];
let start = { x: 0, y: 0 };
let startTransform = { x: 0, y: 0, k: 1 };
let opening = true;
let leaving = false;
const motion = matchMedia("(prefers-reduced-motion: reduce)");
let pull: ReturnType<typeof createDragMotion> | undefined;
let slots: HTMLElement[] = [];
let frame = 0;
let lastFrame = 0;
let grip: { x: number; y: number } | undefined;
let wheelGrip: { x: number; y: number } | undefined;
const edge = { x: 0, y: 0 };
let viewport: { left: number; right: number; top: number; bottom: number };

function clearPullStyles() {
  panning.value = false;
  for (const slot of slots) {
    if (!slot.classList.contains("moving")) continue;
    slot.classList.remove("moving");
    slot.style.removeProperty("transform");
  }
}

function stopPull() {
  cancelAnimationFrame(frame);
  frame = lastFrame = 0;
  edge.x = edge.y = 0;
  clearPullStyles();
  cardScale.value = camera.k;
  slots = [];
  pull = grip = wheelGrip = undefined;
}

// d3 只在第一指落下时派发 start。第二指加入时记录一次中点，后续移动沿用同一组弹簧。
function startPinch(event: TouchEvent) {
  const center = pinchCenter(event.touches);
  if (!center || opening || leaving || list.value || !matches.value.length) return;
  samples = [];
  edge.x = edge.y = 0;
  grip = center;
}

function grabCards(anchor?: { x: number; y: number } | "viewport", wheel = false) {
  const bounds = surface.value!.getBoundingClientRect();
  const cx = width.value / 2, cy = layout.value.centerY;
  const pointer = anchor === "viewport" ? { x: bounds.left + cx, y: bounds.top + cy } : anchor;
  wheelGrip = wheel ? pointer : undefined;
  const left = -bounds.left - cx, top = -bounds.top - cy;
  viewport = { left, top, right: left + window.innerWidth, bottom: top + window.innerHeight };
  if (!pull) {
    // 筛选重排也使用卡片的 transform，接管前先结束重排。
    if (animation && animation.progress() < 1) animation.progress(1);
    slots = tiles();
    pull = createDragMotion(
      layout.value.points, layout.value.size,
      camera.x + cx * (camera.k - 1), camera.y + cy * (camera.k - 1), camera.k,
    );
  }
  pull.grab(pointer ? {
    x: (pointer.x - bounds.left - camera.x) / camera.k - cx,
    y: (pointer.y - bounds.top - camera.y) / camera.k - cy,
  } : { x: 0, y: 0 });
}

function animatePull(time: number) {
  frame = 0;
  if (!pull) return;
  // d3 从左上角缩放，物理模拟以画布中心为原点。
  const baseX = width.value / 2 * (1 - camera.k);
  const baseY = layout.value.centerY * (1 - camera.k);
  const offsetX = camera.x - baseX;
  const offsetY = camera.y - baseY;
  const drift = heldGlide(samples, time);
  const moving = pull.step(
    lastFrame ? (time - lastFrame) / 1000 : 1 / 60,
    offsetX + edge.x + (drift?.x ?? 0),
    offsetY + edge.y + (drift?.y ?? 0),
    camera.k,
  );
  draw();
  lastFrame = moving ? time : 0;
  if (!moving && !edge.x && !edge.y) {
    clearPullStyles();
    return;
  }
  const correction = limitProjectPan(baseX, baseY, camera.k, width.value, height.value, layout.value, {
    offsets: pull.cards,
  });
  const shiftX = (correction.x - baseX) / camera.k;
  const shiftY = (correction.y - baseY) / camera.k;
  const panX = offsetX / camera.k, panY = offsetY / camera.k;
  // 连续缩放时按当前比例更新可见范围，无需再次读取元素布局。
  const margin = layout.value.size * 0.85;
  const left = viewport.left / camera.k - margin, top = viewport.top / camera.k - margin;
  const right = viewport.right / camera.k + margin, bottom = viewport.bottom / camera.k + margin;
  const nearViewport = (x: number, y: number) => x >= left && x <= right && y >= top && y <= bottom;
  const side = 1 + pull.pulse;
  pull.cards.forEach(({ origin, x, y, stretch, shear }, i) => {
    const slot = slots[i]!;
    const dx = x + shiftX;
    const dy = y + shiftY;
    // 原格与实际卡片都在屏外时只参与物理计算，保留已分配的图层直到本次拖动结束。
    if (!nearViewport(origin.x + dx, origin.y + dy) && !nearViewport(origin.x + panX, origin.y + panY)) {
      if (slot.style.transform) slot.style.removeProperty("transform");
      return;
    }
    // 合并位移和形变，避免更新继承变量时连带重算卡片内的图文与阴影。
    if (!slot.classList.contains("moving")) slot.classList.add("moving");
    slot.style.transform =
      `matrix(${side + stretch},${shear},${shear},${side - stretch},${dx - panX},${dy - panY})`;
  });
  if (moving) frame = requestAnimationFrame(animatePull);
}

const behavior = zoom<HTMLElement, unknown>()
  // 复用 ResizeObserver 的尺寸，避免补间逐帧读取布局。
  .extent((): [[number, number], [number, number]] => [[0, 0], [width.value, height.value]])
  .scaleExtent([0.6, 2.2])
  .clickDistance(8)
  .filter(
    (event) =>
      !opening &&
      !leaving &&
      !list.value &&
      matches.value.length > 0 &&
      (!event.button || event.type === "wheel"),
  )
  .constrain(({ x, y, k }) => {
    const position = constrained(x, y, k);
    // 继续向边缘外拖时，只有卡片弹性让位，镜头与松手速度仍按实际可移动距离计算。
    if (samples.length && k === camera.k && !motion.matches) {
      edge.x = 16 * Math.tanh((x - position.x) / 80);
      edge.y = 16 * Math.tanh((y - position.y) / 80);
    }
    return position;
  })
  .on("start", (event: D3ZoomEvent<HTMLElement, unknown>) => {
    const source = event.sourceEvent;
    if (!source) return;
    cameraTween?.kill();
    const pan = source.type === "mousedown" || source.touches?.length === 1;
    samples = pan ? [{ x: camera.x, y: camera.y, time: source.timeStamp }] : [];
    dragged = false;
    const pointer = source.touches?.[0] ?? source;
    start = { x: pointer.clientX, y: pointer.clientY };
    startTransform = { ...camera };
    if (!motion.matches && (pan || source.type === "wheel")) grip = start;
  })
  .on("zoom", (event: D3ZoomEvent<HTMLElement, unknown>) => {
    const position = event.transform;
    // 滚轮结束前调用 transform 时 d3 仍会附上旧事件，只让正在派发的输入打断回正。
    const source = event.sourceEvent?.currentTarget ? event.sourceEvent : undefined;
    if (source?.type === "wheel") {
      cameraTween?.kill();
      // 同一轮滚动保留卡片速度和延迟，指针换位或回正被打断时才重新抓取。
      if (!wheelGrip || wheelGrip.x !== source.clientX || wheelGrip.y !== source.clientY)
        grip = { x: source.clientX, y: source.clientY };
    }
    if (source?.touches?.length > 1) dragged = true;
    else if (source?.type === "mousemove" || source?.type === "touchmove") {
      // 捏合后剩余一指继续拖动时，从该指重新抓取，只用新轨迹估算惯性。
      if (!samples.length && source.touches?.length === 1) {
        grip = { x: source.touches[0].clientX, y: source.touches[0].clientY };
        startTransform = { ...camera };
      }
      samples.push({ x: position.x, y: position.y, time: source.timeStamp });
      if (samples.length > 24) samples.shift();
    }
    if (
      Math.abs(position.x - startTransform.x) + Math.abs(position.y - startTransform.y) > 8 ||
      Math.abs(position.k - startTransform.k) > 0.01
    )
      dragged = true;
    if (
      source?.clientX != null &&
      Math.hypot(source.clientX - start.x, source.clientY - start.y) > 8
    )
      dragged = true;
    if (motion.matches) {
      stopPull();
    } else if (grip && source) {
      grabCards(grip, source.type === "wheel");
      grip = undefined;
    }
    Object.assign(camera, { x: position.x, y: position.y, k: position.k });
    if (!pull) draw();
    else if (!frame) {
      panning.value = true;
      frame = requestAnimationFrame(animatePull);
    }
  })
  .on("end", (event: D3ZoomEvent<HTMLElement, unknown>) => {
    const source = event.sourceEvent;
    // 滚轮的延迟结束事件可能落在按钮补间中，镜头已经被接管时由补间负责排版。
    if (source && (source.type !== "wheel" || wheelGrip)) cardScale.value = camera.k;
    if (!["mouseup", "touchend", "touchcancel"].includes(source?.type)) return;
    grip = undefined;
    if (edge.x || edge.y) {
      edge.x = edge.y = 0;
      if (pull && !frame) frame = requestAnimationFrame(animatePull);
    }
    const drift = source.type === "touchcancel" ? undefined : glide(samples, source.timeStamp);
    samples = [];
    if (!drift || !dragged || leaving || list.value || motion.matches || camera.k !== startTransform.k) return;
    move(camera.x + drift.x, camera.y + drift.y, camera.k, drift.duration, "glide");
  });
function draw() {
  // 缩放中只变换画布，手势或补间结束再一次性更新字号和简介行数。
  scale.value = camera.k;
  if (!pull) cardScale.value = camera.k;
  if (plane.value)
    plane.value.style.transform = `translate(${camera.x}px, ${camera.y}px) scale(${camera.k})`;
}

// 只在排版切换前后各读一批局部坐标，避开画布和卡片本身的弹性变换。
watch(cardScale, async (next, previous) => {
  if (!pull || motion.matches || Math.min(next, previous) >= 1) return;
  const parts = slots.flatMap((slot) => {
    if (panning.value) {
      if (!slot.style.transform) return [];
    } else {
      // 双指停住后才松手时，弹簧已经收稳并清除了移动样式。
      const rect = slot.getBoundingClientRect();
      if (rect.right < 0 || rect.left > window.innerWidth || rect.bottom < 0 || rect.top > window.innerHeight)
        return [];
    }
    return Array.from(slot.querySelectorAll<HTMLElement>(".tile-content"));
  });
  const measure = (el: HTMLElement) => ({
    x: el.offsetLeft,
    y: el.offsetTop,
    width: el.offsetWidth,
    height: el.offsetHeight,
    size: el.classList.contains("tile-top") ? el.offsetHeight : parseFloat(getComputedStyle(el).fontSize),
  });
  const before = parts.map(measure);
  await nextTick();
  if (!pull || motion.matches) return;
  const after = parts.map(measure);
  parts.forEach((part, i) => {
    const frames = projectContentFrames(before[i], after[i], part.matches("h2, p"));
    if (!frames) return;
    const target = part.querySelector(".project-icon") ?? part;
    target.animate(frames, { duration: 160, easing: "ease-out" });
  });
});

function constrained(x: number, y: number, k: number, coasting = false) {
  const position = limitProjectPan(x, y, k, width.value, height.value, layout.value, { coasting });
  return zoomIdentity.translate(position.x, position.y).scale(k);
}
function move(x: number, y: number, k = camera.k, duration = 0.32, mode?: "glide" | "reset" | "zoom") {
  cameraTween?.kill();
  if (mode === "zoom" && !motion.matches) grabCards("viewport");
  else if (mode === "reset" && !motion.matches) grabCards();
  else if (mode !== "glide") stopPull();
  zoomTarget = mode === "zoom" ? k : undefined;
  // 补间使用独立对象，避免边界修正反过来修改补间目标。
  const to = { ...camera };
  cameraTween = gsap.to(to, {
    x,
    y,
    k,
    duration: motion.matches ? 0 : duration,
    // 回弹由卡片弹簧产生，镜头平滑起步并停在目标处。
    ease: mode === "reset" ? "sine.inOut" : mode === "zoom" ? "power3.out" : "power2.out",
    onComplete: () => {
      zoomTarget = undefined;
      cardScale.value = camera.k;
    },
    onInterrupt: () => { zoomTarget = undefined; },
    onUpdate: () => {
      if (surface.value)
        select(surface.value).call(behavior.transform, constrained(to.x, to.y, to.k, mode === "glide"));
    },
  });
}
function changeScale(delta: number) {
  // 连点按目标比例累加，镜头和卡片从当前帧继续运动。
  const next = Math.max(0.6, Math.min(2.2, (zoomTarget ?? camera.k) + delta));
  if (next === zoomTarget) return;
  const centerX = width.value / 2;
  const centerY = layout.value.centerY;
  move(
    centerX + ((camera.x - centerX) * next) / camera.k,
    centerY + ((camera.y - centerY) * next) / camera.k,
    next,
    0.24,
    "zoom",
  );
}
function resetView() {
  move(0, 0, 1, 0.46, "reset");
}
function visit(event: MouseEvent) {
  if (opening || (event.detail && dragged)) event.preventDefault();
}

function prepare() {
  if (leaving || !surface.value) return;
  emit("prepare", list.value ? 0 : layout.value.initialCount, surface.value.getBoundingClientRect());
}
function tiles() {
  return Array.from(plane.value?.querySelectorAll<HTMLElement>(".project-slot") ?? []);
}
// 进入和筛选重排时镜头已回中，边缘只露出一部分的卡片也要一起过渡。
function visibleTiles() {
  const { points, size, centerY } = layout.value;
  const midY = surface.value!.getBoundingClientRect().top + centerY;
  const maxX = (width.value + size) / 2;
  const top = -midY - size / 2;
  const bottom = window.innerHeight - midY + size / 2;
  return tiles().filter((_, index) => {
    const { x, y } = points[index]!;
    return Math.abs(x) < maxX && y > top && y < bottom;
  });
}
function finishOpening() {
  if (opening && !leaving) {
    opening = false;
    emit("ready");
  }
}
function finishMotion() {
  stopPull();
  animation?.progress(1);
  cameraTween?.progress(1);
}
function enter() {
  if (motion.matches || list.value || !matches.value.length) return finishOpening();
  const visible = visibleTiles();
  const timeline = gsap.timeline({ onComplete: finishOpening });
  const styles = getComputedStyle(root.value!);
  const token = (name: string) => styles.getPropertyValue("--" + name).trim();
  animation = timeline;
  visible.forEach((slot, index) => {
    const source = props.sources[index];
    const card = slot.firstElementChild!;
    const delay = Math.min(0.12, index * 0.02);
    const size = layout.value.size;
    const from = source
      ? {
          x: source.x - parseFloat(slot.style.left),
          y: source.y - parseFloat(slot.style.top),
          scaleX: source.width / size,
          scaleY: source.height / size,
        }
      : { scale: 0.1, opacity: 0 };
    timeline.from(
      slot,
      { ...from, ease: "power3.inOut", duration: 0.62, clearProps: "transform,opacity" },
      0.16 + delay,
    );
    timeline.fromTo(
      card,
      { backgroundColor: source?.color, borderColor: source?.color, borderRadius: 0 },
      { backgroundColor: token("control"), borderColor: token("control"), duration: 0.14 },
      delay,
    );
    timeline.to(
      card,
      {
        backgroundColor: token("raised"),
        borderColor: token("edge"),
        borderRadius: 10,
        duration: 0.46,
        clearProps: "backgroundColor,borderColor,borderRadius",
      },
      0.16 + delay,
    );
    timeline.from(
      slot.querySelectorAll(".tile-content"),
      {
        opacity: 0,
        y: 6,
        duration: 0.16,
        stagger: 0.04,
        clearProps: "opacity,transform",
      },
      0.5 + delay,
    );
  });
  if (!visible.length) finishOpening();
}
async function leave() {
  leaving = true;
  stopPull();
  animation?.kill();
  cameraTween?.kill();
  if (motion.matches || !plane.value) return;
  if (list.value || !matches.value.length) {
    await gsap.to(root.value!, { opacity: 0, duration: 0.18 });
    return;
  }
  // 保留当前镜头。用镜头的逆变换把屏幕上的原始格子映射到画布坐标。
  const all = tiles();
  await new Promise<void>((resolve) => {
    const timeline = gsap.timeline({ onComplete: resolve, onInterrupt: resolve });
    animation = timeline;
    all.forEach((slot, index) => {
      const source = props.sources[index];
      if (!source) {
        timeline.to(slot, { opacity: 0, duration: 0.14 }, 0);
        return;
      }
      timeline.to(slot.querySelectorAll(".tile-content"), { opacity: 0, duration: 0.1 }, 0);
      timeline.to(
        slot.firstElementChild,
        {
          backgroundColor: source.color,
          borderColor: source.color,
          borderRadius: 0,
          duration: 0.36,
        },
        0.1,
      );
      timeline.to(
        slot,
        {
          x: (source.x - camera.x) / camera.k - parseFloat(slot.style.left),
          y: (source.y - camera.y) / camera.k - parseFloat(slot.style.top),
          scaleX: source.width / (layout.value.size * camera.k),
          scaleY: source.height / (layout.value.size * camera.k),
          duration: 0.48,
          ease: "power3.inOut",
        },
        Math.min(0.12, index * 0.02),
      );
    });
    if (!all.length) resolve();
  });
}
defineExpose({ leave, prepare });
function transform(x = 0, y = 0, k = 1) {
  if (surface.value) select(surface.value).call(behavior.transform, constrained(x, y, k));
}
function bringIntoView(index: number) {
  const slot = tiles()[index];
  if (!slot || !slot.matches(":focus-within") || !slot.querySelector(":focus-visible")) return;
  const { x, y } = layout.value.points[index]!;
  const midX = width.value / 2;
  const midY = layout.value.centerY;
  const size = (layout.value.size * camera.k) / 2 + 6;
  const cx = camera.x + (midX + x) * camera.k;
  const cy = camera.y + (midY + y) * camera.k;
  if (cx < size || cy < size || cx > width.value - size || cy > height.value - size)
    move(camera.x + midX - cx, camera.y + midY - cy);
}
function keyboard(event: KeyboardEvent) {
  if (event.isComposing || event.altKey || leaving || document.querySelector("dialog[open]"))
    return;
  const typing = event.target instanceof HTMLInputElement;
  if (event.key === "Escape") {
    event.preventDefault();
    if (query.value) {
      query.value = "";
      search.value?.focus();
    } else emit("close");
    return;
  }
  if (
    (!typing && event.key === "/") ||
    ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k")
  ) {
    event.preventDefault();
    search.value?.focus();
    return;
  }
  if (event.ctrlKey || event.metaKey || !matches.value.length) return;
  const links = Array.from(
    root.value!.querySelectorAll<HTMLAnchorElement>(
      list.value ? ".project-list a" : ".project-tile",
    ),
  );
  const index = links.indexOf(document.activeElement as HTMLAnchorElement);
  if (typing && event.key === "Enter") {
    event.preventDefault();
    finishMotion();
    links[0]?.click();
  } else if ((typing || index >= 0) && ["ArrowDown", "ArrowUp"].includes(event.key)) {
    event.preventDefault();
    finishMotion();
    const next = index + (event.key === "ArrowDown" ? 1 : -1);
    if (next < 0) search.value?.focus();
    else links[next]?.focus({ preventScroll: !list.value });
  }
}
let revision = 0;
watch([query, list, () => matches.value.map((a) => a.id).join(",")], async () => {
  if (leaving || !root.value) return;
  const version = ++revision;
  finishMotion();
  const before = new Map(tiles().map((slot) => [slot.dataset.id, slot.getBoundingClientRect()]));
  transform();
  if (props.sources.length !== (list.value ? 0 : layout.value.initialCount)) prepare();
  await nextTick();
  if (!root.value || leaving || list.value || version !== revision || motion.matches) return;
  const timeline = gsap.timeline();
  animation = timeline;
  for (const slot of visibleTiles()) {
    const rect = slot.getBoundingClientRect();
    const prev = before.get(slot.dataset.id);
    const from = prev?.width
      ? { x: prev.x - rect.x, y: prev.y - rect.y, scale: prev.width / rect.width }
      : { opacity: 0, scale: 0.96 };
    timeline.from(
      slot,
      { ...from, duration: 0.3, ease: "power3.out", clearProps: "transform,opacity" },
      0,
    );
  }
});
onMounted(async () => {
  const el = surface.value!;
  select(el).call(behavior).on("dblclick.zoom", null);
  width.value = el.clientWidth;
  height.value = el.clientHeight;
  observer = new ResizeObserver(() => {
    if (width.value === el.clientWidth && height.value === el.clientHeight) return;
    finishMotion();
    width.value = el.clientWidth;
    height.value = el.clientHeight;
    prepare();
    transform(camera.x, camera.y, camera.k);
  });
  observer.observe(el);
  window.addEventListener("keydown", keyboard, true);
  motion.addEventListener("change", finishMotion);
  prepare();
  await nextTick();
  if (!root.value || leaving) return;
  root.value.focus({ preventScroll: true });
  enter();
  const { mountTileModel } = await import("./tile-renderer");
  if (surface.value && !leaving) void mountTileModel(el);
});
onBeforeUnmount(() => {
  stopPull();
  observer?.disconnect();
  window.removeEventListener("keydown", keyboard, true);
  motion.removeEventListener("change", finishMotion);
  animation?.kill();
  cameraTween?.kill();
  if (surface.value) select(surface.value).on(".zoom", null);
});
</script>

<template>
  <main ref="root" class="project-universe" aria-label="项目空间" tabindex="-1">
    <header class="universe-header">
      <a
        class="project-brand"
        :href="homeUrl"
        aria-label="PageHub 首页"
        @click.exact.prevent="emit('close')"
        ><Brand
      /></a>
      <button class="text-button back-button" aria-label="返回首页" @click="emit('close')">
        <Icon name="home" :size="16" />首页
      </button>
      <h1>
        项目空间
        <span class="mono" aria-live="polite"
          >{{ matches.length }}{{ query.trim() ? " / " + apps.length : "" }}</span
        >
      </h1>
      <SearchField ref="search" v-model="query" label="搜索项目" shortcut />
      <div class="view-mode" role="group" aria-label="浏览方式">
        <button
          class="icon-button"
          aria-label="画布视图"
          title="画布视图"
          :aria-pressed="!list"
          @click="list = false"
        >
          <Icon name="grid" />
        </button>
        <button
          class="icon-button"
          aria-label="列表视图"
          title="列表视图"
          :aria-pressed="list"
          @click="list = true"
        >
          <Icon name="list" />
        </button>
      </div>
    </header>
    <section
      ref="surface"
      class="project-surface"
      @touchstart.capture="startPinch"
      :class="{
        'as-list': list,
        panning,
        compact: layout.size < 190,
        tight: Math.min(layout.size, layout.size * cardScale) < 228,
        minimal: Math.min(layout.size, layout.size * cardScale) < 144,
      }"
      :style="{ '--tile': layout.size + 'px', '--scale': cardScale }"
      aria-label="项目搜索结果"
    >
      <div v-if="!matches.length" class="universe-empty" role="status">
        <Icon :name="failed ? 'alert' : 'grid'" :size="28" />
        <h2 v-if="loading && !apps.length">正在读取项目…</h2>
        <template v-else-if="failed && !apps.length"
          ><h2>项目清单加载失败</h2>
          <button class="button" @click="emit('retry')">重新加载</button></template
        >
        <template v-else-if="query.trim()"
          ><h2>没有匹配的项目</h2>
          <button
            class="button"
            @click="
              query = '';
              search?.focus();
            "
          >
            清空搜索
          </button>
        </template>
        <template v-else
          ><h2>暂未发布项目</h2>
          <button class="button" @click="emit('close')">返回首页</button></template
        >
      </div>
      <ul v-if="list && matches.length" class="project-list" aria-label="项目列表">
        <li
          v-for="(app, index) in matches"
          :key="app.id"
          :style="{ '--order': Math.min(index, 6) }"
        >
          <a :href="app.publicUrl || app.path" target="_blank" rel="noopener">
            <ProjectIcon :src="app.iconPath" :name="app.name" :id="app.id" />
            <div>
              <h2>{{ app.name }}</h2>
              <p>{{ app.description }}</p>
              <code>{{ app.path }}</code>
            </div>
            <AppStatus :state="app.state" /><Icon name="northeast" :size="18" />
          </a>
        </li>
      </ul>
      <div v-show="!list" ref="plane" class="project-plane">
        <div
          v-for="(app, index) in matches"
          :key="app.id"
          v-memo="[app, app.state, layout, width]"
          class="project-slot"
          :data-id="app.id"
          :style="{
            left: width / 2 + layout.points[index]!.x - layout.size / 2 + 'px',
            top: layout.centerY + layout.points[index]!.y - layout.size / 2 + 'px',
          }"
        >
          <a
            class="project-tile"
            :href="app.publicUrl || app.path"
            target="_blank"
            rel="noopener"
            :title="[app.name, app.description].filter(Boolean).join(' · ')"
            @click="visit"
            @dragstart.prevent
            @focus="bringIntoView(index)"
          >
            <div class="tile-face">
              <div class="tile-content tile-top">
                <ProjectIcon :src="app.iconPath" :name="app.name" :id="app.id" />
                <Icon class="visit-arrow" name="northeast" :size="19" />
              </div>
              <h2 class="tile-content">{{ app.name }}</h2>
              <p v-if="app.description" class="tile-content tile-description">
                {{ app.description }}
              </p>
              <AppStatus class="tile-content" :state="app.state" />
            </div>
          </a>
        </div>
      </div>
    </section>
    <div v-if="!list && matches.length" class="universe-bottom">
      <span class="pan-hint"
        ><Icon name="move" :size="17" />拖动探索<span v-if="matches.length > layout.initialCount">
          外围 {{ matches.length - layout.initialCount }} 项</span
        ></span
      >
      <div class="zoom-controls">
        <button
          class="icon-button"
          aria-label="缩小"
          :disabled="scale <= 0.601"
          @click="changeScale(-0.2)"
        >
          <Icon name="minus" :size="16" />
        </button>
        <button class="mono" aria-label="重置缩放并居中" title="重置缩放并居中" @click="resetView">
          <span>{{ Math.round(scale * 100) }}%</span>
        </button>
        <button
          class="icon-button"
          aria-label="放大"
          :disabled="scale >= 2.199"
          @click="changeScale(0.2)"
        >
          <Icon name="plus" :size="16" />
        </button>
        <button
          class="icon-button"
          aria-label="回到中心并恢复 100%"
          title="回到中心并恢复 100%"
          @click="resetView"
        >
          <Icon name="center" :size="18" />
        </button>
      </div>
    </div>
  </main>
</template>
