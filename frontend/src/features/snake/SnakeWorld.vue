<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from "vue";
import { gsap } from "gsap";
import { SnakeEngine, type Cell, type Direction } from "./engine";
import {
  drawBite,
  drawFood,
  drawHeart,
  fillTile,
  placementDuration,
  reactionDuration,
  wave,
} from "./effects";

const props = defineProps<{ active: boolean }>();
const emit = defineEmits<{
  change: [mode: string, score: number, speed: number];
  layout: [];
}>();
const host = ref<HTMLDivElement>();
let engine: SnakeEngine;
let context: CanvasRenderingContext2D | null = null;
let background: CanvasRenderingContext2D | null = null;
let resizeFrame = 0;
let last = 0;
let accumulator = 0;
let cellWidth = 22;
let cellHeight = 22;
let boardWidth = 0;
let boardHeight = 0;
let pulse = 0;
let observer: ResizeObserver;
let colorPhase = 0;
const liftedCells = new Set<string>();
const trail = new Map<number, { x: number; y: number; start: number }>();
let lastHover = -1;
type Reaction = { type: "bite" | "pet"; point: Cell; index: number; start: number };
let reactions: Reaction[] = [];
let foodStart = -Infinity;
let placed = false;

function clearEffects() {
  trail.clear();
  lastHover = -1;
  reactions.length = 0;
  foodStart = -Infinity;
}

function interact(clientX: number, clientY: number) {
  if (!context || !engine || !props.active || document.hidden) return;
  const bounds = context.canvas.getBoundingClientRect();
  const point = {
    x: Math.floor(((clientX - bounds.left) * engine.columns) / bounds.width),
    y: Math.floor(((clientY - bounds.top) * engine.rows) / bounds.height),
  };
  const result = engine.interact(point);
  if (result && !reducedMotion.matches) {
    const start = performance.now();
    if (result.type === "pet") {
      reactions = reactions.filter((item) => item.type !== "pet");
      reactions.push({ ...result, point, start });
    } else {
      foodStart = start;
      placed = true;
    }
  }
  draw();
}

function ripple(event: PointerEvent) {
  if (
    !engine?.isAutomatic ||
    !props.active ||
    reducedMotion.matches ||
    event.pointerType !== "mouse"
  )
    return;
  const x = Math.floor(event.clientX / cellWidth);
  const y = Math.floor(event.clientY / cellHeight);
  const index = y * engine.columns + x;
  if (index === lastHover) return;
  lastHover = index;
  const now = performance.now();
  // 相邻格晚半拍亮起。同一格只记录最近一次经过，限制快速划动时的绘制量。
  for (const [dx, dy] of [
    [0, 0],
    [-1, 0],
    [1, 0],
    [0, 1],
    [0, -1],
  ] as const) {
    const key = (y + dy) * engine.columns + x + dx;
    if (x + dx < 0 || x + dx >= engine.columns || y + dy < 0 || y + dy >= engine.rows) continue;
    trail.delete(key);
    trail.set(key, { x: x + dx, y: y + dy, start: now + (dx || dy ? 65 : 0) });
    if (trail.size > 60) trail.delete(trail.keys().next().value!);
  }
}
const colors = { tile: "", snake: "" };
let palette: CSSStyleDeclaration;
const tokens = new Map<string, string>();
function color(name: string) {
  if (!tokens.has(name)) tokens.set(name, palette.getPropertyValue("--" + name).trim());
  return tokens.get(name)!;
}
let density = 1;
function box(x: number, y: number) {
  // 共用物理像素端点，Canvas 与项目卡片从相同的格子边界起步。
  const snap = (value: number) => Math.round(value * density) / density;
  const left = snap(x * cellWidth);
  const top = snap(y * cellHeight);
  const margin = snap(gap());
  return {
    x: left,
    y: top,
    width: snap((x + 1) * cellWidth) - left - margin,
    height: snap((y + 1) * cellHeight) - top - margin,
  };
}
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
const coarsePointer = matchMedia("(pointer: coarse)");
function gap() {
  const side = Math.min(cellWidth, cellHeight);
  return Math.min(side / 3, Math.max(1, side * 0.045));
}

function report() {
  emit("change", engine.mode, engine.score, engine.speed);
}
function resize() {
  if (!host.value) return;
  const width = host.value.clientWidth;
  const height = host.value.clientHeight;
  if (width < 1 || height < 1) return;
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
  if (!engine) engine = new SnakeEngine(columns, rows);
  else if (rotating || engine.columns !== columns || engine.rows !== rows) {
    clearEffects();
    const rotation = landscape ? "clockwise" : "counterclockwise";
    engine.resize(columns, rows, rotating ? rotation : undefined);
  }
  cellWidth = width / engine.columns;
  cellHeight = height / engine.rows;
  report();
  boardWidth = width;
  boardHeight = height;
  density = Math.min(devicePixelRatio, 3);
  for (const layer of [context, background]) {
    if (!layer) continue;
    layer.canvas.width = Math.round(width * density);
    layer.canvas.height = Math.round(height * density);
    layer.setTransform(layer.canvas.width / width, 0, 0, layer.canvas.height / height, 0, 0);
  }
  drawGrid();
  draw();
  emit("layout");
}

function tileGlow(x: number, y: number) {
  return pulse * (0.5 + 0.5 * Math.sin(x * 0.24 + y * 0.18));
}
function distance(x: number, y: number) {
  const dx = (x + 0.5) / engine.columns - 0.5;
  const dy = (y + 0.5) / engine.rows - 0.5;
  return 6 * dx * dx + 3 * dy * dy;
}
const shades = new Map<number, string>();
function tileColor(x: number, y: number) {
  const glow = Math.round(tileGlow(x, y) * 64);
  const quiet = engine.isAutomatic ? Math.round(Math.max(0, 1 - distance(x, y)) * 24) : 0;
  const key = glow * 32 + quiet;
  if (!shades.has(key)) {
    const base = gsap.utils.interpolate(colors.tile, color("grid-wash"), glow / 64);
    shades.set(key, gsap.utils.interpolate(base, color("page"), quiet / 25));
  }
  return shades.get(key)!;
}

function drawGrid() {
  if (!background || !engine) return;
  shades.clear();
  background.clearRect(0, 0, boardWidth, boardHeight);
  for (let y = 0; y < engine.rows; y++) {
    for (let x = 0; x < engine.columns; x++) {
      if (liftedCells.size && liftedCells.has(`${x},${y}`)) continue;
      const rect = box(x, y);
      background.fillStyle = tileColor(x, y);
      background.fillRect(rect.x, rect.y, rect.width, rect.height);
    }
  }
}
function draw() {
  if (!context || !background || !engine || !boardWidth) return;
  const ctx = context;
  ctx.clearRect(0, 0, boardWidth, boardHeight);
  ctx.drawImage(background.canvas, 0, 0, boardWidth, boardHeight);
  const auto = engine.isAutomatic;
  const now = performance.now();
  if (reducedMotion.matches) clearEffects();
  if (auto && trail.size) {
    ctx.fillStyle = color("nose");
    for (const [key, cell] of trail) {
      const t = (now - cell.start) / 600;
      if (t >= 1) {
        trail.delete(key);
        continue;
      }
      if (t < 0) continue;
      const rect = box(cell.x, cell.y);
      ctx.globalAlpha = (key === lastHover ? 0.36 : 0.14) * Math.min(1, t * 8) * (1 - t) ** 2;
      ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
    }
  }
  if (reactions.length)
    reactions = reactions.filter(({ start }) => now - start < reactionDuration);
  const opacity = (point: Cell) =>
    auto ? Math.max(0.15, Math.min(1, distance(point.x, point.y) * 2)) : 1;
  const headColor = color(auto ? "nose" : "manual-head");
  const body = gsap.utils.interpolate(auto ? colors.snake : color("body"), headColor);
  for (const [index, point] of engine.cells.entries()) {
    const rect = box(point.x, point.y);
    ctx.globalAlpha = opacity(point);
    ctx.fillStyle = body((1 - index / engine.cells.length) ** 3);
    if (index === 0 && engine.mode === "dead") ctx.fillStyle = color("error");
    ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
    for (const reaction of reactions) {
      const strength = wave(now - reaction.start, index - reaction.index, engine.cells.length);
      if (!strength) continue;
      ctx.globalAlpha = opacity(point) * strength;
      ctx.fillStyle = color(reaction.type === "bite" ? "error" : "manual-head");
      fillTile(ctx, rect, 1 + strength * 0.18);
    }
  }
  for (const { point, start, type } of reactions) {
    ctx.globalAlpha = opacity(point);
    const paint = type === "bite" ? drawBite : drawHeart;
    paint(ctx, box(point.x, point.y), now - start, color);
  }
  const head = engine.cells[0]!;
  ctx.globalAlpha = opacity(head);
  const rect = box(head.x, head.y);
  const horizontal = engine.direction === "left" || engine.direction === "right";
  const front = engine.direction === "left" || engine.direction === "up" ? 0.28 : 0.72;
  const side = Math.max(1, Math.round(0.16 * Math.min(rect.width, rect.height)));
  const blink = reactions.some(({ start }) => now - start < 125);
  const eyeWidth = blink && horizontal ? Math.ceil(side / 3) : side;
  const eyeHeight = blink && !horizontal ? Math.ceil(side / 3) : side;
  ctx.fillStyle = color("page");
  for (const eye of [0.3, 0.7]) {
    ctx.fillRect(
      Math.round(rect.x + rect.width * (horizontal ? front : eye) - eyeWidth / 2),
      Math.round(rect.y + rect.height * (horizontal ? eye : front) - eyeHeight / 2),
      eyeWidth,
      eyeHeight,
    );
  }
  if (engine.food) {
    const food = box(engine.food.x, engine.food.y);
    ctx.globalAlpha = (1 - pulse) * Math.max(0.18, opacity(engine.food));
    drawFood(ctx, food, now - foodStart, placed, color);
  }
  ctx.globalAlpha = 1;
}
function clock() {
  const now = performance.now();
  const elapsed = Math.min(now - last, 180);
  last = now;
  if (!engine || !props.active || document.hidden) {
    return;
  }
  accumulator += elapsed;
  const interval = 1000 / (engine.isAutomatic ? 12 : engine.speed);
  if (accumulator < interval) {
    if (trail.size || reactions.length || now - foodStart < placementDuration) draw();
    return;
  }
  accumulator %= interval;
  const previousMode = engine.mode;
  const previousScore = engine.score;
  engine.tick();
  if (engine.mode === "dead" || engine.mode === "won") clearEffects();
  else if (engine.score > previousScore && !reducedMotion.matches) {
    reactions.push({ type: "bite", point: engine.cells[0]!, index: 0, start: now });
    foodStart = now;
    placed = false;
  }
  const glow = reducedMotion.matches ? 0 : 0.04 * (1 - Math.cos(now / 2800));
  if (Math.abs(glow - pulse) >= 0.012 || (glow === 0 && pulse !== 0)) {
    pulse = glow;
    drawGrid();
  }
  if (engine.colorPhase !== colorPhase) {
    colorPhase = engine.colorPhase;
    gsap.to(colors, {
      tile: color(colorPhase ? "tail" : "grid"),
      snake: color(colorPhase ? "grid" : "tail"),
      duration: reducedMotion.matches ? 0 : 0.65,
      overwrite: true,
      onUpdate: () => {
        drawGrid();
        draw();
      },
    });
  }
  draw();
  if (engine.mode !== previousMode || engine.score !== previousScore) report();
  if (!engine.isAutomatic && engine.mode !== "manual") syncClock();
}

// 暂停、手动终局及页面不可见时解除逐帧回调，自动死亡仍需计时重开。
function syncClock() {
  gsap.ticker.remove(clock);
  clearEffects();
  if (!props.active || document.hidden || engine?.mode === "paused") {
    gsap.killTweensOf(colors);
    colors.tile = color(colorPhase ? "tail" : "grid");
    colors.snake = color(colorPhase ? "grid" : "tail");
    drawGrid();
    draw();
  }
  if (
    !engine ||
    !props.active ||
    document.hidden ||
    (!engine.isAutomatic && engine.mode !== "manual")
  )
    return;
  last = performance.now();
  gsap.ticker.add(clock);
}
function start(direction: Direction) {
  engine?.manual(direction);
  syncClock();
  drawGrid();
  draw();
  report();
}
function turn(direction: Direction) {
  engine?.turn(direction);
}
function speed(delta: number) {
  engine.speed = Math.max(5, Math.min(16, engine.speed + delta));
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
  syncClock();
  draw();
  report();
}
function automatic() {
  engine?.automatic();
  syncClock();
  drawGrid();
  draw();
  report();
}
function sources(count: number) {
  if (!engine) return [];
  const occupied = new Set(engine.cells.map((point) => `${point.x},${point.y}`));
  if (engine.food) occupied.add(`${engine.food.x},${engine.food.y}`);
  const rect = host.value!.getBoundingClientRect();
  const bounds = document.querySelector(".project-surface")?.getBoundingClientRect() ?? rect;
  const available = engine.route.filter(
    ({ x, y }) =>
      !occupied.has(`${x},${y}`) &&
      y * cellHeight >= bounds.top - rect.top &&
      (y + 1) * cellHeight <= bounds.bottom - rect.top,
  );
  liftedCells.clear();
  const selected = Array.from({ length: Math.min(count, available.length) }, () => {
    const point = available.splice(Math.floor(Math.random() * available.length), 1)[0]!;
    liftedCells.add(`${point.x},${point.y}`);
    const tile = box(point.x, point.y);
    return {
      ...tile,
      x: rect.left + tile.x - bounds.left,
      y: rect.top + tile.y - bounds.top,
      color: tileColor(point.x, point.y),
    };
  });
  drawGrid();
  draw();
  return selected;
}

function restoreSources() {
  liftedCells.clear();
  drawGrid();
  draw();
}

defineExpose({
  interact,
  start,
  turn,
  speed,
  pause,
  reset,
  automatic,
  sources,
  restoreSources,
});
watch(() => props.active, syncClock);
onMounted(() => {
  palette = getComputedStyle(host.value!);
  colors.tile = color("grid");
  colors.snake = color("tail");
  const canvas = document.createElement("canvas");
  context = canvas.getContext("2d");
  background = document.createElement("canvas").getContext("2d");
  if (context && background) {
    host.value!.classList.remove("static-grid");
    host.value!.appendChild(canvas);
  }
  observer = new ResizeObserver(() => {
    cancelAnimationFrame(resizeFrame);
    resizeFrame = requestAnimationFrame(resize);
  });
  observer.observe(host.value!);
  resize();
  document.addEventListener("visibilitychange", syncClock);
  window.addEventListener("pointermove", ripple, { passive: true });
  syncClock();
});
onUnmounted(() => {
  cancelAnimationFrame(resizeFrame);
  observer?.disconnect();
  document.removeEventListener("visibilitychange", syncClock);
  window.removeEventListener("pointermove", ripple);
  gsap.ticker.remove(clock);
  gsap.killTweensOf(colors);
});
</script>
<template>
  <div ref="host" class="snake-world static-grid" aria-hidden="true"></div>
</template>
