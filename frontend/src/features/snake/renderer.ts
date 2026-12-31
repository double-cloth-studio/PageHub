import { gsap } from "gsap";
import { assetUrl, defaultBackgrounds, landscapeFocus } from "../../models/presentation";
import { createSlideClock, sampleBackground, tileShade } from "./background";
import type { Cell, SnakeEngine } from "./engine";
import {
  crashDuration,
  crashWave,
  drawBite,
  drawCrash,
  drawFace,
  drawFood,
  drawHeadPixels,
  exitDuration,
  exitScale,
  fillTile,
  heartOrigin,
  type HeartProgress,
  impactHead,
  placementDuration,
  reactionDuration,
  rippleDuration,
  rippleOpacity,
  scaledTile,
  slideOrigin,
  spawnTiming,
  spawnWave,
  wave,
} from "./effects";

// 背景只在图片、尺寸、配色、操控模式或被项目取走的格子发生变化时重画。前景移步时单独清除。
export function createSnakeRenderer(
  host: HTMLElement,
  engine: SnakeEngine,
  reducedMotion: MediaQueryList,
  onHearts: (progress: HeartProgress) => void,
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
  let shadowRadiusX = 1;
  let shadowRadiusY = 1;

  let lastDraw = 0;
  let frame = 0;
  let colorPhase = 0;
  const liftedCells = new Set<number>();
  const trail = new Map<number, Cell & { start: number; direct: boolean }>();
  let lastHover = -1;
  type Reaction = { index: number; start: number } & ({ type: "bite"; point: Cell } | { type: "pet" });
  let reactions: Reaction[] = [];
  let foodStart = -Infinity;
  let opening: ReturnType<typeof spawnTiming> | undefined;
  let collision: ReturnType<typeof collisionFrame> | undefined;
  let placed = false;

  // reset 会替换整个数组。保留旧引用，快速重开时也能画完上一局，且不复制棋盘。
  function collisionFrame(start: number) {
    const { cells, direction, food, isAutomatic } = engine;
    return { start, cells, direction, food, isAutomatic };
  }

  function clearInteractions() {
    cancelAnimationFrame(frame);
    frame = 0;
    trail.clear();
    lastHover = -1;
    reactions.length = 0;
    foodStart = -Infinity;
  }

  function clearEffects() {
    clearInteractions();
    opening = undefined;
    collision = undefined;
  }

  function interact(clientX: number, clientY: number) {
    if (collision && engine.isAutomatic) return;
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
        reactions.push({ ...result, start });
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
      trail.set(key, { x: x + dx, y: y + dy, start: now + (direct ? 0 : 40), direct });
      if (trail.size > 48) trail.delete(trail.keys().next().value!);
    }
    requestEffect();
  }

  const palette = getComputedStyle(host);
  const tokens = new Map<string, string>();
  function color(name: string) {
    if (!tokens.has(name)) tokens.set(name, palette.getPropertyValue("--" + name).trim());
    return tokens.get(name)!;
  }
  const snap = (value: number) => Math.round(value * density) / density;
  // 共用物理像素端点，Canvas 与项目卡片从相同的格子边界起步。
  function tileBounds({ x, y }: Cell) {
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

  const colors = { tile: color("grid"), snake: color("tail"), detail: 1 };
  // 细分只影响明暗，移动、碰撞、悬停和项目展开仍共用原来的方格。
  const samples = 3;
  let paths: string[] = [];
  let pictures: { image: HTMLImageElement; focus?: number }[] = [];
  let index = 0;
  let levels: Uint8Array | undefined;
  let clock = createSlideClock();
  let transition: gsap.core.Tween | undefined;

  function sample() {
    const picture = pictures[index];
    levels = undefined;
    if (!picture) return;
    try {
      levels = sampleBackground(
        picture.image, engine.columns * samples, engine.rows * samples, picture.focus,
      );
    } catch {
      // 浏览器禁止读取画布像素时仍可使用原有渐变棋盘。
    }
  }

  function samePaths(list: string[]) {
    return paths.length === list.length && paths.every((path, i) => path === list[i]);
  }

  async function setBackgrounds(selection: string[] = []): Promise<void> {
    const next = [...(selection.length ? selection : defaultBackgrounds)];
    if (samePaths(next)) return;
    paths = next;
    transition?.kill();
    clock = createSlideClock();
    onHearts({ bites: 0 });
    pictures = [];
    index = 0;
    // 首张就绪即展示，之后按顺序预载其余缩略图，跳过损坏的文件。
    for (const path of next) {
      const image = new Image();
      image.src = assetUrl(path);
      const loaded = await image.decode().then(() => true, () => false);
      if (paths !== next) return;
      if (!loaded) continue;
      pictures.push({ image, focus: landscapeFocus[path] });
      if (pictures.length === 1) {
        sample();
        drawGrid();
        freezeGrid();
      }
    }
    if (!pictures.length) {
      if (!samePaths(defaultBackgrounds)) return setBackgrounds();
      sample();
      drawGrid();
      freezeGrid();
    }
  }

  // 仅过渡时保留旧棋盘的快照，扩散原点固定在被吃掉的食物或画面中心。
  function nextSlide(bite: Cell | null) {
    transition?.kill();
    const old = !reducedMotion.matches && levels && document.createElement("canvas").getContext("2d");
    if (old) {
      old.canvas.width = background.canvas.width;
      old.canvas.height = background.canvas.height;
      old.fillStyle = color("page");
      old.fillRect(0, 0, old.canvas.width, old.canvas.height);
      old.drawImage(background.canvas, 0, 0);
      context.canvas.before(old.canvas);
      const origin = slideOrigin(bite && box(bite.x, bite.y));
      const gradient = `radial-gradient(circle farthest-corner at ${origin}`;
      const fade = { edge: -65 };
      const remove = () => {
        old.canvas.remove();
        transition = undefined;
      };
      transition = gsap.to(fade, {
        edge: 100,
        duration: 1.8,
        ease: "sine.inOut",
        onUpdate() {
          old.canvas.style.maskImage = `${gradient},transparent ${fade.edge}%,black ${fade.edge + 65}%)`;
        },
        onComplete: remove,
        onInterrupt: remove,
      });
    }
    index = (index + 1) % pictures.length;
    sample();
    drawGrid();
  }

  function gap() {
    const side = Math.min(cellWidth, cellHeight);
    return Math.min(side / 3, Math.max(1, side * 0.045));
  }

  function resize(width: number, height: number, firstRound = false) {
    clearInteractions();
    // 旋转后沿用当前动画进度，已重开的旧局坐标不能再用于新棋盘。
    if (collision) collision = engine.mode === "dead" ? collisionFrame(collision.start) : undefined;
    onHearts({ bites: clock.bites });
    transition?.kill();
    cellWidth = width / engine.columns;
    cellHeight = height / engine.rows;

    boardWidth = width;
    boardHeight = height;
    // 阴影横向覆盖姓名，窄屏留出渐变余量，纵向限制在资料附近。
    shadowRadiusX = Math.min(680, Math.max(340, width * 0.48));
    shadowRadiusY = Math.min(320, height * 0.46);
    sample();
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
    if (firstRound) spawn();
    else draw();
  }

  function distance(x: number, y: number) {
    const dx = (x + 0.5) / engine.columns - 0.5;
    const dy = (y + 0.5) / engine.rows - 0.5;
    return 6 * dx * dx + 3 * dy * dy;
  }
  const shades = new Map<number, string>();
  let shadeProfile = engine.isAutomatic;

  function shadowDistanceSquared(x: number, y: number) {
    const dx = ((x + 0.5) * cellWidth / samples - boardWidth / 2) / shadowRadiusX;
    const dy = ((y + 0.5) * cellHeight / samples - boardHeight / 2) / shadowRadiusY;
    return dx * dx + dy * dy;
  }

  function tileColor(x: number, y: number, dx = 1, dy = 1) {
    const sx = x * samples + dx;
    const sy = y * samples + dy;
    const level = levels?.[sy * engine.columns * samples + sx];
    const shade = tileShade(shadeProfile ? shadowDistanceSquared(sx, sy) : null, level, colors.detail);
    if (!shades.has(shade))
      shades.set(shade, gsap.utils.interpolate(colors.tile, color("page"), shade / 32));
    return shades.get(shade)!;
  }
  function drawGrid() {
    host.classList.remove("frozen");
    shades.clear();
    background.clearRect(0, 0, boardWidth, boardHeight);
    const margin = snap(gap());
    for (let y = 0; y < engine.rows; y++) {
      for (let x = 0; x < engine.columns; x++) {
        if (liftedCells.size && liftedCells.has(y * engine.columns + x)) continue;
        const rect = box(x, y);
        background.fillStyle = tileColor(x, y);
        if (!levels) {
          background.fillRect(rect.x, rect.y, rect.width, rect.height);
          continue;
        }
        // 格缝只透出少量本格的颜色，在小屏上也能看清连续的山脊。
        background.globalAlpha = 0.4;
        background.fillRect(rect.x, rect.y, rect.width + margin, rect.height + margin);
        background.globalAlpha = 1;
        const w = snap(rect.width / samples);
        const h = snap(rect.height / samples);
        const xs = [0, w, rect.width - w, rect.width];
        const ys = [0, h, rect.height - h, rect.height];
        for (let dy = 0; dy < samples; dy++) {
          for (let dx = 0; dx < samples; dx++) {
            background.fillStyle = tileColor(x, y, dx, dy);
            background.fillRect(rect.x + xs[dx], rect.y + ys[dy], xs[dx + 1] - xs[dx], ys[dy + 1] - ys[dy]);
          }
        }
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
    if (shadeProfile !== auto) {
      // 切换控制权时移除带旧明暗效果的轮播快照，复用当前图片的取样。
      transition?.kill();
      shadeProfile = auto;
      drawGrid();
    }
    if (reducedMotion.matches) clearEffects();
    if (opening && now >= opening.readyAt) opening = undefined;
    // 结算时保留最后一帧，切回前台也不重播撞击。只有重开才会安排退场。
    if (engine.mode === "dead") collision ??= collisionFrame(-Infinity);
    else if (!opening || now >= opening.spawnAt) collision = undefined;
    if (!auto && trail.size) {
      trail.clear();
      lastHover = -1;
    }
    if (auto && trail.size) {
      ctx.fillStyle = color("strong");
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

    if (collision || !opening || now >= opening.spawnAt) drawPieces(now);
    ctx.globalAlpha = 1;
    const crashing = collision && now - collision.start < crashDuration;
    if (crashing || opening || trail.size || reactions.length || now - foodStart < placementDuration)
      requestEffect();
  }

  function drawPieces(now: number) {
    const ctx = context;
    const { cells, direction, food, isAutomatic: auto } = collision ?? engine;
    const opacity = (point: Cell) =>
      auto ? Math.min(1, 0.54 + distance(point.x, point.y) * 1.15) : 1;
    const start = auto ? colors.snake : color("body");
    const end = color(auto ? "nose" : "manual-head");
    if (tail !== start || headColor !== end || ramp.length !== cells.length) {
      tail = start;
      headColor = end;
      const mix = gsap.utils.interpolate(tail, headColor);
      ramp = cells.map((_, i) => mix((1 - i / cells.length) ** 3));
    }
    const head = cells[0]!;
    const horizontal = direction === "left" || direction === "right";
    const sign = direction === "left" || direction === "up" ? -1 : 1;
    const age = collision ? now - collision.start : Infinity;
    const dead = !!collision;
    const crashing = age < crashDuration;
    const exitAge = opening ? now - opening.exitAt : -Infinity;
    const exiting = dead && exitAge >= 0;
    const spawning = !dead && !!opening;
    const birth = opening ? now - opening.spawnAt : Infinity;
    const tile = mark(head, crashing ? 4 : spawning || exiting ? 2 : 0.15);
    let face = crashing ? impactHead(tile, age, horizontal, sign) : tile;
    let faceAlpha = 0;
    for (const [index, point] of cells.entries()) {
      const grow = spawning ? spawnWave(birth, index, cells.length) : undefined;
      const shrink = exiting ? exitScale(exitAge, index, cells.length) : 1;
      const alpha = opacity(point) * (grow?.opacity ?? shrink);
      if (!alpha) continue;
      const rect = scaledTile(index ? mark(point) : face, grow?.scale ?? shrink);
      if (index === 0) {
        face = rect;
        faceAlpha = alpha;
      }
      ctx.globalAlpha = alpha;
      ctx.fillStyle = ramp[index]!;
      if (dead && index === 0) ctx.fillStyle = color("error");
      if (dead && index > 0) {
        // 波纹退去时蛇身逐节褪成灰色，靠近撞击点的几节保留余红。
        const { progress, strength, red } = crashWave(age, index);
        const scale = 1 - 0.3 * strength - 0.1 * progress;
        if (progress < 1) {
          ctx.globalAlpha *= 1 - progress;
          fillTile(ctx, rect, scale);
        }
        ctx.globalAlpha = alpha * progress * (0.8 - 0.3 * index / cells.length);
        ctx.fillStyle = color("muted");
        fillTile(ctx, rect, scale);
        if (red > 0) {
          ctx.globalAlpha = alpha * red;
          ctx.fillStyle = color("error");
          fillTile(ctx, rect, scale);
        }
      } else ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
      if (grow?.shine && index) {
        ctx.globalAlpha = alpha * grow.shine * 0.7;
        ctx.fillStyle = color("manual-head");
        fillTile(ctx, rect, 1);
      }
      for (const reaction of reactions) {
        const strength = wave(now - reaction.start, index - reaction.index);
        if (!strength) continue;
        ctx.globalAlpha = alpha * strength;
        ctx.fillStyle = color(reaction.type === "bite" ? "error" : "manual-head");
        fillTile(ctx, rect, 1 + strength * 0.18);
      }
    }
    for (const reaction of reactions) {
      if (reaction.type !== "bite") continue;
      const { point, start } = reaction;
      ctx.globalAlpha = opacity(point);
      drawBite(ctx, mark(point, 4), now - start, color);
    }
    ctx.globalAlpha = opacity(head);
    if (crashing) drawCrash(ctx, tile, age, horizontal, sign, color);
    if (spawning || exiting) drawHeadPixels(ctx, tile, exiting ? exitAge : birth, exiting, color);
    const blink = dead || birth < 110 || reactions.some(({ start }) => now - start < 125);
    const expression = dead && age >= 150 ? "cross" : blink ? "blink" : "open";
    ctx.globalAlpha = faceAlpha;
    if (faceAlpha > 0) drawFace(ctx, face, horizontal, sign, expression, color);
    if (food) {
      const fade = exiting ? 1 - exitAge / exitDuration : 1;
      ctx.globalAlpha = dead ? fade * (1 - 0.7 * Math.min(1, age / crashDuration)) : Math.max(0.8, opacity(food));
      const foodAge = dead ? Infinity : Math.min(birth, now - foodStart);
      drawFood(ctx, scaledTile(mark(food, 2), fade), foodAge, !dead && placed, color);
    }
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
  function crash(now: number) {
    clearEffects();
    if (!reducedMotion.matches) collision = collisionFrame(now);
    draw(now);
  }
  function spawn(now = performance.now()) {
    clearInteractions();
    if (!reducedMotion.matches) {
      opening = spawnTiming(now, engine.cells.length, collision?.start);
      placed = false;
    }
    draw(now);
  }
  function step(now: number, bite: Cell | null) {
    const change = clock.tick(now, !!bite);
    if (engine.mode === "won") clearEffects();
    if (bite) {
      const from = reducedMotion.matches || engine.mode === "won" ? undefined :
        heartOrigin(box(bite.x, bite.y), context.canvas.getBoundingClientRect(), boardWidth, boardHeight);
      onHearts({ bites: clock.bites, from });
      if (from) {
        reactions.push({ type: "bite", point: bite, index: 0, start: now });
        foodStart = now;
        placed = false;
      }
    }

    if (change && pictures.length > 1) nextSlide(bite);
    if (engine.colorPhase !== colorPhase) {
      transition?.kill();
      colorPhase = engine.colorPhase;
      gsap.to(colors, {
        tile: color(colorPhase ? "tail" : "grid"),
        snake: color(colorPhase ? "grid" : "tail"),
        detail: colorPhase ? 0.1 : 1,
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
    clock.pause();
    onHearts({ bites: clock.bites });
    transition?.kill();
    if (gsap.isTweening(colors)) {
      gsap.killTweensOf(colors);
      colors.tile = color(colorPhase ? "tail" : "grid");
      colors.snake = color(colorPhase ? "grid" : "tail");
      colors.detail = colorPhase ? 0.1 : 1;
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
    transition?.kill();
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
    setBackgrounds,
    resize,
    interact,
    ripple,
    draw,
    crash,
    spawn,
    get readyAt() { return opening?.readyAt ?? 0; },
    step,
    stop,
    sources,
    restoreSources,
    dispose() {
      paths = [];
      transition?.kill();
      clearEffects();
      gsap.killTweensOf(colors);
    },
  };
}
