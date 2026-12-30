import { gsap } from "gsap";
import type { Cell, SnakeEngine } from "./engine";
import {
  drawBite,
  drawFood,
  drawHeart,
  fillTile,
  placementDuration,
  reactionDuration,
  rippleDuration,
  rippleOpacity,
  wave,
} from "./effects";

// 背景只在尺寸、配色或被项目取走的格子发生变化时重画。前景单独清除，不复制整张棋盘。
export function createSnakeRenderer(
  host: HTMLElement,
  engine: SnakeEngine,
  reducedMotion: MediaQueryList,
) {
  const grid = document.createElement("canvas").getContext("2d");
  const front = document.createElement("canvas").getContext("2d");
  if (!front || !grid) return;
  const background = grid;
  const context = front;
  host.classList.remove("static-grid");
  host.append(background.canvas, context.canvas);

  let cellWidth = 22;
  let cellHeight = 22;
  let boardWidth = 0;
  let boardHeight = 0;

  let lastDraw = 0;
  let frame = 0;
  let colorPhase = 0;
  const liftedCells = new Set<number>();
  const trail = new Map<number, Cell & { start: number; direct: boolean }>();
  let lastHover = -1;
  type Reaction = { type: "bite" | "pet"; point: Cell; index: number; start: number };
  let reactions: Reaction[] = [];
  let foodStart = -Infinity;
  let placed = false;

  function clearEffects() {
    cancelAnimationFrame(frame);
    frame = 0;
    trail.clear();
    lastHover = -1;
    reactions.length = 0;
    foodStart = -Infinity;
  }

  function interact(clientX: number, clientY: number) {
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
    if (!engine.isAutomatic || reducedMotion.matches || event.pointerType !== "mouse") return;
    const x = Math.floor(event.clientX / cellWidth);
    const y = Math.floor(event.clientY / cellHeight);
    const index = y * engine.columns + x;
    if (index === lastHover) return;
    lastHover = index;
    const now = performance.now();
    // 快速划动时，邻格的延迟光效不能覆盖刚经过的轨迹。
    for (const [dx, dy] of [
      [0, 0],
      [-1, 0],
      [1, 0],
      [0, 1],
      [0, -1],
    ] as const) {
      const key = (y + dy) * engine.columns + x + dx;
      if (x + dx < 0 || x + dx >= engine.columns || y + dy < 0 || y + dy >= engine.rows) continue;
      const direct = dx === 0 && dy === 0;
      if (!direct && trail.get(key)?.direct) continue;
      trail.delete(key);
      trail.set(key, { x: x + dx, y: y + dy, start: now + (direct ? 0 : 50), direct });
      if (trail.size > 60) trail.delete(trail.keys().next().value!);
    }
    requestEffect();
  }

  const palette = getComputedStyle(host);
  const tokens = new Map<string, string>();
  function color(name: string) {
    if (!tokens.has(name)) tokens.set(name, palette.getPropertyValue("--" + name).trim());
    return tokens.get(name)!;
  }
  function tileBounds({ x, y }: Cell) {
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

  let density = 1;
  let tiles: ReturnType<typeof tileBounds>[] = [];
  const dirty: typeof tiles = [];
  const box = (x: number, y: number) => tiles[y * engine.columns + x]!;
  // 只清除上一帧实际绘制过的位置，额外留出光带、粒子和食物回弹的范围。
  function mark({ x, y }: Cell, padding = 0.15) {
    const tile = box(x, y);
    const margin = Math.ceil(Math.max(cellWidth, cellHeight) * padding);
    dirty.push({
      x: Math.floor(tile.x) - margin,
      y: Math.floor(tile.y) - margin,
      width: Math.ceil(cellWidth) + 2 * margin + 1,
      height: Math.ceil(cellHeight) + 2 * margin + 1,
    });
    return tile;
  }

  const colors = { tile: color("grid"), snake: color("tail") };
  function gap() {
    const side = Math.min(cellWidth, cellHeight);
    return Math.min(side / 3, Math.max(1, side * 0.045));
  }

  function resize(width: number, height: number) {
    clearEffects();
    cellWidth = width / engine.columns;
    cellHeight = height / engine.rows;

    boardWidth = width;
    boardHeight = height;
    density = Math.min(devicePixelRatio, 3);
    dirty.length = 0;
    tiles = new Array(engine.route.length);
    for (const cell of engine.route) tiles[cell.y * engine.columns + cell.x] = tileBounds(cell);
    for (const layer of [context, background]) {
      layer.canvas.width = Math.round(width * density);
      layer.canvas.height = Math.round(height * density);
      layer.setTransform(layer.canvas.width / width, 0, 0, layer.canvas.height / height, 0, 0);
    }
    drawGrid();
    draw();
  }

  function distance(x: number, y: number) {
    const dx = (x + 0.5) / engine.columns - 0.5;
    const dy = (y + 0.5) / engine.rows - 0.5;
    return 6 * dx * dx + 3 * dy * dy;
  }
  const shades = new Map<number, string>();

  function tileColor(x: number, y: number) {
    const shade = Math.round(Math.max(0, 1 - distance(x, y)) * 16);
    if (!shades.has(shade))
      shades.set(shade, gsap.utils.interpolate(colors.tile, color("page"), shade / 32));
    return shades.get(shade)!;
  }
  function drawGrid() {
    host.classList.remove("frozen");
    shades.clear();
    background.clearRect(0, 0, boardWidth, boardHeight);
    for (let y = 0; y < engine.rows; y++) {
      for (let x = 0; x < engine.columns; x++) {
        if (liftedCells.size && liftedCells.has(y * engine.columns + x)) continue;
        const rect = box(x, y);
        background.fillStyle = tileColor(x, y);
        background.fillRect(rect.x, rect.y, rect.width, rect.height);
      }
    }
  }

  let tail = "";
  let headColor = "";
  let ramp: string[] = [];
  function draw(now = performance.now()) {
    lastDraw = now;
    const ctx = context;
    for (const rect of dirty) ctx.clearRect(rect.x, rect.y, rect.width, rect.height);
    dirty.length = 0;
    const auto = engine.isAutomatic;
    if (reducedMotion.matches) clearEffects();
    if (!auto && trail.size) {
      trail.clear();
      lastHover = -1;
    }
    if (auto && trail.size) {
      ctx.fillStyle = color("nose");
      for (const [key, cell] of trail) {
        const age = now - cell.start;
        if (age >= rippleDuration) {
          trail.delete(key);
          continue;
        }
        if (age < 0) continue;
        const rect = mark(cell);
        ctx.globalAlpha = rippleOpacity(age, cell.direct);
        ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
      }
    }
    if (reactions.length)
      reactions = reactions.filter(({ start }) => now - start < reactionDuration);

    const opacity = (point: Cell) =>
      auto ? Math.min(1, 0.54 + distance(point.x, point.y) * 1.15) : 1;
    const start = auto ? colors.snake : color("body");
    const end = color(auto ? "nose" : "manual-head");
    if (tail !== start || headColor !== end || ramp.length !== engine.cells.length) {
      tail = start;
      headColor = end;
      const mix = gsap.utils.interpolate(tail, headColor);
      ramp = engine.cells.map((_, i) => mix((1 - i / engine.cells.length) ** 3));
    }
    for (const [index, point] of engine.cells.entries()) {
      const rect = mark(point);
      ctx.globalAlpha = opacity(point);
      ctx.fillStyle = ramp[index]!;
      if (index === 0 && engine.mode === "dead") ctx.fillStyle = color("error");
      ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
      for (const reaction of reactions) {
        const strength = wave(now - reaction.start, index - reaction.index);
        if (!strength) continue;
        ctx.globalAlpha = opacity(point) * strength;
        ctx.fillStyle = color(reaction.type === "bite" ? "error" : "manual-head");
        fillTile(ctx, rect, 1 + strength * 0.18);
      }
    }
    for (const { point, start, type } of reactions) {
      ctx.globalAlpha = opacity(point);
      const rect = mark(point, 4);
      if (type === "bite") {
        drawBite(ctx, rect, now - start, color);
        ctx.globalAlpha = opacity(point);
      }
      drawHeart(ctx, rect, now - start, color);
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
      const food = mark(engine.food, 2);
      ctx.globalAlpha = Math.max(0.8, opacity(engine.food));
      drawFood(ctx, food, now - foodStart, placed, color);
    }
    ctx.globalAlpha = 1;
    if (trail.size || reactions.length || now - foodStart < placementDuration) requestEffect();
  }

  function requestEffect() {
    if (frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      const now = performance.now();
      if (now - lastDraw < 1000 / 60 - 1) requestEffect();
      else draw(now);
    });
  }
  function step(now: number, ate: boolean) {
    if (engine.mode === "dead" || engine.mode === "won") clearEffects();
    else if (ate && !reducedMotion.matches) {
      reactions.push({ type: "bite", point: engine.cells[0]!, index: 0, start: now });
      foodStart = now;
      placed = false;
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
    draw(now);
  }
  function stop() {
    clearEffects();
    if (gsap.isTweening(colors)) {
      gsap.killTweensOf(colors);
      colors.tile = color(colorPhase ? "tail" : "grid");
      colors.snake = color(colorPhase ? "grid" : "tail");
      drawGrid();
    }
    draw();
  }

  // 项目画布下的棋盘已经暂停。把前景合到背景上只虚化一次，保留原前景以便返回首页。
  function freezeGrid() {
    if (!("filter" in background) || !liftedCells.size) return;
    const blur = parseFloat(palette.getPropertyValue("--board-blur"));
    if (!blur) return;
    background.save();
    background.resetTransform();
    background.drawImage(context.canvas, 0, 0);
    background.filter = `blur(${blur * density}px)`;
    background.globalCompositeOperation = "copy";
    background.drawImage(background.canvas, 0, 0);
    background.restore();
    host.classList.add("frozen");
  }

  function sources(count: number, bounds: DOMRectReadOnly) {
    if (!count) {
      restoreSources();
      return [];
    }
    const occupied = new Set(engine.cells.map((point) => point.y * engine.columns + point.x));
    if (engine.food) occupied.add(engine.food.y * engine.columns + engine.food.x);
    const rect = host.getBoundingClientRect();
    const available = engine.route.filter(
      ({ x, y }) =>
        !occupied.has(y * engine.columns + x) &&
        y * cellHeight >= bounds.top - rect.top &&
        (y + 1) * cellHeight <= bounds.bottom - rect.top,
    );
    liftedCells.clear();
    const selected = Array.from({ length: Math.min(count, available.length) }, () => {
      const point = available.splice(Math.floor(Math.random() * available.length), 1)[0]!;
      liftedCells.add(point.y * engine.columns + point.x);
      const tile = box(point.x, point.y);
      return {
        ...tile,
        x: rect.left + tile.x - bounds.left,
        y: rect.top + tile.y - bounds.top,
        color: tileColor(point.x, point.y),
      };
    });
    drawGrid();
    freezeGrid();
    return selected;
  }

  function restoreSources() {
    if (!liftedCells.size) return;
    liftedCells.clear();
    drawGrid();
  }

  return {
    resize,
    interact,
    ripple,
    draw,
    step,
    stop,
    sources,
    restoreSources,
    dispose() {
      clearEffects();
      gsap.killTweensOf(colors);
    },
  };
}
