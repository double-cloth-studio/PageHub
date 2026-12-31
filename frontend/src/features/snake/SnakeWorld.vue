<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from "vue";
import type { HeartProgress } from "./effects";
import { automaticSpeed, SnakeEngine, type Direction } from "./engine";
import { createSnakeRenderer } from "./renderer";

const props = defineProps<{ active: boolean; backgrounds?: string[] }>();
const emit = defineEmits<{
  change: [mode: string, score: number, speed: number];
  hearts: [progress: HeartProgress];
  layout: [];
}>();
const host = ref<HTMLDivElement>();
let engine: SnakeEngine;
let renderer: ReturnType<typeof createSnakeRenderer>;
let observer: ResizeObserver;
let resizeFrame = 0;
let boardWidth = 0;
let boardHeight = 0;
let timer = 0;
let interval = 0;
let due = 0;
let remaining = 1;
let swipe: Touch | undefined;
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
const coarsePointer = matchMedia("(pointer: coarse)");

function report() {
  emit("change", engine.mode, engine.score, engine.speed);
}
function resize() {
  if (!host.value) return;
  const width = host.value.clientWidth;
  const height = host.value.clientHeight;
  if (width < 1 || height < 1 || (boardWidth === width && boardHeight === height)) return;
  const landscape = width > height;
  const rotating =
    coarsePointer.matches &&
    boardWidth > 0 &&
    width !== boardWidth &&
    landscape !== boardWidth > boardHeight;
  let targetCell = Math.max(
    width < 768 || coarsePointer.matches ? 19 : 20,
    Math.sqrt((width * height) / 2200),
  );
  const opening = !engine && props.active && !document.hidden;
  if (engine) {
    const points = engine.food ? [...engine.cells, engine.food] : engine.cells;
    const xs = points.map((point) => point.x);
    const ys = points.map((point) => point.y);
    const spanX = Math.max(...xs) - Math.min(...xs) + 1;
    const spanY = Math.max(...ys) - Math.min(...ys) + 1;
    const horizontal = rotating ? spanY : spanX;
    const vertical = rotating ? spanX : spanY;
    // 缩窄窗口时等比缩小网格，确保整条蛇仍在合法棋盘内。
    targetCell = Math.min(targetCell, width / (horizontal + (horizontal % 2)), height / vertical);
  }
  const columns = Math.max(4, Math.floor(width / targetCell / 2) * 2);
  const rows = Math.max(4, Math.floor(height / targetCell));
  if (!engine) {
    engine = new SnakeEngine(columns, rows);
    renderer = createSnakeRenderer(host.value, engine, reducedMotion, (progress) => emit("hearts", progress));
    renderer?.setBackgrounds(props.backgrounds);
  } else if (rotating || engine.columns !== columns || engine.rows !== rows) {
    const rotation = landscape ? "clockwise" : "counterclockwise";
    engine.resize(columns, rows, rotating ? rotation : undefined);
  }

  boardWidth = width;
  boardHeight = height;
  // 手动模式只等比收起画面，给上下操作区留空，切换时保持棋盘和寻路状态。
  host.value.style.setProperty("--game-scale", String(Math.max(0.25, 1 - 120 / height)));
  renderer?.resize(width, height, opening);
  report();
  emit("layout");
  syncClock();
}

// 按下一格的截止时间调度，绘制特效或切换页面样式不会重启移动计时。
function schedule() {
  // 新局先展示完整的占用格，再走第一步。接管和普通移动仍沿用原截止时间。
  if (renderer) due = Math.max(due, renderer.readyAt);
  timer = window.setTimeout(step, Math.max(0, due - performance.now()));
}
function step() {
  const now = performance.now();
  due += interval;
  if (due <= now) due = now + interval;
  const previousMode = engine.mode;
  const previousScore = engine.score;
  const previousFood = engine.food;
  engine.tick();
  if (previousMode === "dead" || previousMode === "won") {
    if (engine.mode === "auto") renderer?.spawn(now);
  } else if (engine.mode !== "dead") {
    renderer?.step(now, engine.score > previousScore ? previousFood : null);
  }
  if (engine.mode !== previousMode || engine.score !== previousScore) report();
  if (!engine.isAutomatic && engine.mode !== "manual") syncClock();
  else schedule();
  // 先停下手动步进，再单独播放一次撞击。自动重开前的等待步不重复触发。
  if (engine.mode === "dead" && previousMode !== "dead") renderer?.crash(now);
}

// 调速、暂停或交接控制权时保留当前一步的剩余比例。
function syncClock() {
  const active =
    !!engine &&
    props.active &&
    !document.hidden &&
    (engine.isAutomatic || engine.mode === "manual");
  if (!active || engine.isAutomatic) swipe = undefined;
  const next = active ? 1000 / (engine.isAutomatic ? automaticSpeed : engine.speed) : 0;
  if (interval === next) {
    if (engine?.mode === "dead" && (!props.active || document.hidden)) renderer?.stop();
    return;
  }
  const now = performance.now();
  if (interval) {
    clearTimeout(timer);
    remaining = Math.min(1, Math.max(0, (due - now) / interval));
  }
  interval = next;
  if (!interval) return renderer?.stop();
  due = now + remaining * interval;
  schedule();
}
function interact(x: number, y: number) {
  if (interval) renderer?.interact(x, y);
}
function startSwipe(event: TouchEvent) {
  if (!engine || engine.isAutomatic) return;
  // 阻止触屏合成点击，避免抬手后又按落点相对蛇头的位置转向。
  if (event.cancelable) event.preventDefault();
  swipe = engine.mode === "manual" && event.touches.length === 1 ? event.touches[0] : undefined;
}
function moveSwipe(event: TouchEvent) {
  if (event.touches.length > 1) {
    swipe = undefined;
    return;
  }
  const from = swipe;
  const to = event.changedTouches[0];
  if (event.type === "touchend") swipe = undefined;
  if (!from || !to || from.identifier !== to.identifier) return;
  const dx = to.clientX - from.clientX;
  const dy = to.clientY - from.clientY;
  if (Math.max(Math.abs(dx), Math.abs(dy)) < 16) return;
  engine.turnToward(dx, dy);
  // 从本次转向处重新计量，手指不离开棋盘也可以连续拐弯。
  if (event.type === "touchmove") swipe = to;
}
function ripple(event: PointerEvent) {
  if (interval) renderer?.ripple(event);
}
function start(direction?: Direction) {
  engine.manual(direction);
  renderer?.draw();
  syncClock();
  report();
}
function turn(direction: Direction) {
  engine?.turn(direction);
}
function speed(delta: number) {
  engine.speed = Math.max(5, Math.min(16, engine.speed + delta));
  syncClock();
  report();
}
function pause() {
  if (engine.mode !== "manual" && engine.mode !== "paused") return;
  engine.mode = engine.mode === "paused" ? "manual" : "paused";
  syncClock();
  report();
}

function reset(manual = false) {
  engine.reset(manual ? "manual" : "auto");
  remaining = 1;
  renderer?.spawn();
  syncClock();
  report();
}
function automatic() {
  engine.automatic();
  renderer?.draw();
  syncClock();
}

defineExpose({
  interact,
  start,
  turn,
  speed,
  pause,
  reset,
  automatic,
  sources: (count: number, bounds: DOMRectReadOnly) => renderer?.sources(count, bounds) ?? [],
  restoreSources: () => renderer?.restoreSources(),
});
watch(() => props.active, syncClock);
watch(() => props.backgrounds, (paths) => {
  if (paths) renderer?.setBackgrounds(paths);
});
onMounted(() => {
  observer = new ResizeObserver(() => {
    cancelAnimationFrame(resizeFrame);
    resizeFrame = requestAnimationFrame(resize);
  });
  observer.observe(host.value!);
  resize();
  document.addEventListener("visibilitychange", syncClock);
  window.addEventListener("pointermove", ripple, { passive: true });
});
onUnmounted(() => {
  cancelAnimationFrame(resizeFrame);
  observer?.disconnect();
  document.removeEventListener("visibilitychange", syncClock);
  window.removeEventListener("pointermove", ripple);
  clearTimeout(timer);
  renderer?.dispose();
});
</script>
<template>
  <div
    ref="host"
    class="snake-world static-grid"
    aria-hidden="true"
    @touchstart="startSwipe"
    @touchmove.passive="moveSwipe"
    @touchend.passive="moveSwipe"
    @touchcancel="swipe = undefined"
  ></div>
</template>
