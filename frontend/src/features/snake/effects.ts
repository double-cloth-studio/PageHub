type Tile = { x: number; y: number; width: number; height: number };
type Color = (name: string) => string;
const stepTime = 30;
const reactionRange = 32;
const highlightTime = 240;
export const reactionDuration = reactionRange * stepTime + highlightTime;
const crashRange = 40;
const crashStep = 10;
const shockTime = 200;
export const crashDuration = crashRange * crashStep + shockTime;
const growTime = 180;
const shrinkTime = 150;
const exitSpread = 210;
export const exitDuration = exitSpread + shrinkTime;
export const placementDuration = 420;
export const rippleDuration = 340;

// 与食物绘制共用扣除格缝、对齐设备像素后的边界。
export function slideOrigin(food: Tile | null) {
  return food ? `${food.x + food.width / 2}px ${food.y + food.height / 2}px` : "50% 50%";
}

// 鼠标经过的格子先亮，周围格子延迟亮起并保持较低的亮度。
export function rippleOpacity(age: number, direct: boolean) {
  if (age <= 0 || age >= rippleDuration) return 0;
  const t = age / rippleDuration;
  return (direct ? 0.2 : 0.08) * Math.min(1, t * 11) * (1 - t) ** 2;
}

// 进食、抚摸和撞击共用同一条衰减曲线，传播距离只由格数决定。
function waveStrength(t: number, distance: number, range: number) {
  if (t <= 0 || t >= 1 || distance >= range) return 0;
  return (Math.sin(Math.PI * t) * (1 - distance / range)) ** 2;
}

export function wave(age: number, offset: number) {
  const distance = Math.abs(offset);
  const t = (age - distance * stepTime) / highlightTime;
  return waveStrength(t, distance, reactionRange);
}

export function crashWave(age: number, index: number) {
  // 波纹耗尽后，剩余蛇身只淡入结算底色，不再闪红或收缩。
  const start = Math.min(index, crashRange) * crashStep;
  const progress = Math.max(0, Math.min(1, (age - start) / shockTime));
  const strength = waveStrength(progress, index, crashRange);
  // 波纹退去时，蛇头后的四节保留渐淡的红色。
  const tint = 0.09 * Math.max(0, 5 - index) * progress;
  return { progress, strength, red: strength + (1 - strength) * tint };
}

// 先露出蛇头，随后沿实际蛇身展开。长蛇压缩逐节间隔，短蛇不用等满整段时间。
function spawnDelay(index: number, length: number) {
  return index === 0 ? 0 : 60 + index * Math.min(36, 340 / (length - 1));
}

// 只有开新局时才排退场。快速重开先让撞击收尾，在结算页等待的时间不抵扣退场时间。
export function spawnTiming(now: number, length: number, crashedAt?: number) {
  const exitAt = crashedAt === undefined ? now : Math.max(now, crashedAt + crashDuration);
  const spawnAt = crashedAt === undefined ? now : exitAt + exitDuration;
  return { exitAt, spawnAt, readyAt: spawnAt + spawnDelay(length - 1, length) + growTime };
}

export function spawnWave(age: number, index: number, length: number) {
  const t = Math.max(0, Math.min(1, (age - spawnDelay(index, length)) / growTime));
  // 从格心长起，轻微越过原尺寸再回落。
  const scale = 1 + (1 - t) ** 2 * (2.6 * t - 1);
  return { scale, opacity: Math.min(1, 2 * t), shine: (4 * t * (1 - t)) ** 2 };
}

// 退场从重开时单独计时。按全长分配间隔，长蛇也能在同一时长内从尾部收回。
export function exitScale(age: number, index: number, length: number) {
  const start = exitSpread * (1 - index / Math.max(1, length - 1));
  const t = Math.max(0, Math.min(1, (age - start) / shrinkTime));
  return 1 - t * t * (3 - 2 * t);
}

export function scaledTile(tile: Tile, scale: number) {
  if (scale === 1) return tile;
  const width = tile.width * scale;
  const height = tile.height * scale;
  return {
    x: tile.x + (tile.width - width) / 2,
    y: tile.y + (tile.height - height) / 2,
    width, height,
  };
}

export function fillTile(ctx: CanvasRenderingContext2D, tile: Tile, scale: number) {
  const rect = scaledTile(tile, scale);
  ctx.fillRect(rect.x, rect.y, rect.width, rect.height);
}

// 四角的像素在出生时聚向蛇头，退场时从最后一格散开。
export function drawHeadPixels(
  ctx: CanvasRenderingContext2D, tile: Tile, age: number, exiting: boolean, color: Color,
) {
  const t = exiting ? (age - exitSpread) / shrinkTime : age / growTime;
  if (t <= 0 || t >= 1) return;
  const side = Math.min(tile.width, tile.height);
  const alpha = ctx.globalAlpha;
  const radius = side * (exiting ? 0.25 + t : 0.45 + (1 - t) ** 2);
  const size = Math.max(1, Math.round(side * 0.18 * (1 - t * 0.6)));
  ctx.fillStyle = color(exiting ? "error" : "manual-head");
  ctx.globalAlpha *= 4 * t * (1 - t);
  for (const dx of [-1, 1]) {
    for (const dy of [-1, 1]) {
      const x = Math.round(tile.x + (tile.width - size) / 2 + dx * radius);
      const y = Math.round(tile.y + (tile.height - size) / 2 + dy * radius);
      ctx.fillRect(x, y, size, size);
    }
  }
  ctx.globalAlpha = alpha;
}

// 先贴着撞击面压扁，再沿来路弹回。两段在起止点减速，眼睛和蛇头共用变形后的矩形。
export function impactHead(tile: Tile, age: number, horizontal: boolean, sign: number) {
  const crush = age < 150 ? Math.sin(Math.PI * age / 150) ** 2 : 0;
  const recoil = age > 75 && age < 315 ? Math.sin(Math.PI * (age - 75) / 240) ** 2 : 0;
  const length = 1 - 0.48 * crush + 0.08 * recoil;
  const breadth = 1 + 0.28 * crush - 0.06 * recoil;
  const shift = sign * (0.24 * crush - 0.15 * recoil);
  const width = tile.width * (horizontal ? length : breadth);
  const height = tile.height * (horizontal ? breadth : length);
  return {
    x: tile.x + (tile.width - width) / 2 + (horizontal ? shift * tile.width : 0),
    y: tile.y + (tile.height - height) / 2 + (horizontal ? 0 : shift * tile.height),
    width, height,
  };
}

// 睁眼、眨眼和撞击回弹后的叉眼共用眼位，始终朝向蛇头前缘。
export function drawFace(
  ctx: CanvasRenderingContext2D, tile: Tile, horizontal: boolean, sign: number,
  expression: "open" | "blink" | "cross", color: Color,
) {
  const { x, y, width, height } = tile;
  const side = Math.min(width, height);
  const front = sign < 0 ? 0.28 : 0.72;
  const crossed = expression === "cross";
  const unit = crossed ? Math.min(side / 9, Math.max(1, Math.round(side / 10))) : 0;
  const size = crossed ? 3 * unit : Math.max(1, Math.round(0.16 * side));
  const eyeWidth = expression === "blink" && horizontal ? Math.ceil(size / 3) : size;
  const eyeHeight = expression === "blink" && !horizontal ? Math.ceil(size / 3) : size;
  if (crossed) {
    const alpha = ctx.globalAlpha;
    ctx.fillStyle = color("manual-head");
    ctx.globalAlpha = alpha * 0.4;
    ctx.fillRect(x, y, width, unit);
    ctx.globalAlpha = alpha;
    ctx.fillStyle = color("brand");
    ctx.fillRect(x, y + height - unit, width, unit);
  }
  ctx.fillStyle = color("page");
  for (const eye of [0.3, 0.7]) {
    let left = x + width * (horizontal ? front : eye) - eyeWidth / 2;
    let top = y + height * (horizontal ? eye : front) - eyeHeight / 2;
    if (!crossed || side >= 9) {
      left = Math.round(left);
      top = Math.round(top);
    }
    if (!crossed) {
      ctx.fillRect(left, top, eyeWidth, eyeHeight);
      continue;
    }
    for (let i = 0; i < 3; i++) {
      ctx.fillRect(left + i * unit, top + i * unit, unit, unit);
      if (i !== 1) ctx.fillRect(left + i * unit, top + (2 - i) * unit, unit, unit);
    }
  }
}

// 碎片从蛇头前缘向后散开，撞在棋盘边界时也能看到完整的冲击方向。
export function drawCrash(
  ctx: CanvasRenderingContext2D, tile: Tile, age: number,
  horizontal: boolean, sign: number, color: Color,
) {
  if (age >= 480) return;
  const side = Math.min(tile.width, tile.height);
  const edge = (horizontal ? tile.width : tile.height) / 2;
  const alpha = ctx.globalAlpha;
  // 前缘短暂亮起，随后两批像素沿撞击面的两侧飞出，避开正后方的蛇身。
  if (age < 130) {
    const length = side * (1 + 1.6 * age / 130);
    const thickness = Math.max(1, Math.round(side * 0.16));
    const along = sign * (edge - thickness / 2);
    ctx.fillStyle = color("manual-head");
    ctx.globalAlpha = alpha * (1 - age / 130);
    const w = horizontal ? thickness : length;
    const h = horizontal ? length : thickness;
    ctx.fillRect(tile.x + (tile.width - w) / 2 + (horizontal ? along : 0),
      tile.y + (tile.height - h) / 2 + (horizontal ? 0 : along), w, h);
  }
  for (let i = 0; i < 12; i++) {
    const outer = i % 2 === 0;
    const t = outer ? (age - 25) / 455 : (age - 65) / 300;
    if (t <= 0 || t >= 1) continue;
    const angle = 0.38 + (i % 6) * 0.2;
    const radius = side * (outer ? 3.4 : 2.1) * (1 - (1 - t) ** 3);
    const along = sign * (edge - Math.cos(angle) * radius);
    const across = (i < 6 ? -1 : 1) * (side * 0.3 + Math.sin(angle) * radius);
    const size = Math.max(1, Math.round(side * (outer ? 0.26 : 0.2) * (1 - t * t)));
    const x = tile.x + (tile.width - size) / 2 + (horizontal ? along : across);
    const y = tile.y + (tile.height - size) / 2 + (horizontal ? across : along);
    ctx.globalAlpha = alpha * (1 - t * t);
    ctx.fillStyle = color(i % 3 === 0 ? "manual-head" : outer ? "brand" : "error");
    ctx.fillRect(Math.round(x), Math.round(y), size, size);
  }
  ctx.globalAlpha = alpha;
}

// 投喂时四角向内收拢，食物略微放大后回弹到原来的格子。
export function drawFood(
  ctx: CanvasRenderingContext2D,
  tile: Tile,
  age: number,
  placed: boolean,
  color: Color,
) {
  const t = Math.min(1, age / 280);
  const scale = 1 + (1 - t) ** 2 * (2.8 * t - 0.8);
  ctx.fillStyle = color("brand");
  fillTile(ctx, tile, scale);
  if (!placed || age >= placementDuration) return;
  const progress = age / placementDuration;
  const side = Math.min(tile.width, tile.height);
  const unit = Math.max(1, Math.round(side / 10));
  const radius = side * (0.75 + 0.8 * (1 - progress) ** 3);
  ctx.fillStyle = color("error");
  ctx.globalAlpha *= 1 - progress ** 2;
  for (const dx of [-1, 1]) {
    for (const dy of [-1, 1]) {
      const x = Math.round(tile.x + tile.width / 2 + dx * radius);
      const y = Math.round(tile.y + tile.height / 2 + dy * radius);
      ctx.fillRect(x, y, -dx * unit * 3, -dy * unit);
      ctx.fillRect(x, y, -dx * unit, -dy * unit * 3);
    }
  }
}

export function drawBite(ctx: CanvasRenderingContext2D, tile: Tile, age: number, color: Color) {
  if (age >= 600) return;
  const side = Math.min(tile.width, tile.height);
  const x = tile.x + tile.width / 2;
  const y = tile.y + tile.height / 2;
  const t = age / 600;
  const alpha = ctx.globalAlpha;
  const glow = ctx.createRadialGradient(x, y, 0, x, y, side * (1.6 + 2 * t));
  glow.addColorStop(0, color("brand"));
  glow.addColorStop(1, "transparent");
  ctx.globalAlpha = alpha * 0.58 * (1 - t) ** 2;
  ctx.fillStyle = glow;
  ctx.fillRect(x - 4 * side, y - 4 * side, 8 * side, 8 * side);

  // 大小两层碎屑以不同速度弹出，亮色的十字星比红色方块稍晚消失。
  for (let i = 0; i < 16; i++) {
    const star = i % 4 === 0;
    const p = Math.min(1, t * (star ? 1 : 1.15 + (i % 3) * 0.14));
    if (p >= 1) continue;
    const angle = (i * Math.PI) / 8 + 0.28;
    const radius = side * (0.52 + (i % 2 ? 1.45 : 2.35) * (1 - (1 - p) ** 3));
    const px = Math.round(x + Math.cos(angle) * radius);
    const py = Math.round(y + Math.sin(angle) * radius + side * (p ** 2 - 0.6 * p));
    const size = Math.max(1, Math.round(side * (star ? 0.14 : 0.26) * (1 - p ** 2)));
    ctx.globalAlpha = alpha * (1 - p ** 2);
    ctx.fillStyle = color(star ? "manual-head" : i % 3 ? "brand" : "error");
    ctx.fillRect(px - Math.floor(size / 2), py - Math.floor(size / 2), size, size);
    if (star) {
      ctx.fillRect(px - size * 2, py - Math.floor(size / 2), 4 * size, size);
      ctx.fillRect(px - Math.floor(size / 2), py - size * 2, size, 4 * size);
    }
  }
}

// 两侧共用同一张像素图，沿中间的折线分开后仍保留左侧高光。
const heart = [" LL RR ", "LLLRRRR", "LLLLRRR", " LLRRR ", "  LLR  ", "   L   "];
type HeartHalf = "left" | "right";

// 手动接管时棋盘会等比收起，按进食这一帧的实际画布位置换算起点。
export function heartOrigin(tile: Tile, bounds: Tile, width: number, height: number) {
  const sx = bounds.width / width;
  const sy = bounds.height / height;
  return {
    x: bounds.x + (tile.x + tile.width / 2) * sx,
    y: bounds.y + (tile.y + tile.height / 2) * sy,
    size: Math.min(tile.width * sx, tile.height * sy),
  };
}

export type HeartProgress = { bites: number; from?: ReturnType<typeof heartOrigin> };

const heartSpeed = 1280; // 每秒移动的 CSS 像素数

// 沿圆弧匀速转动，分别把水平、竖直投影归一化给 GSAP。限制转角以免飞出起终点之间的区域。
export function heartFlight(dx: number, dy: number) {
  const chord = Math.hypot(dx, dy);
  const angle = Math.atan2(Math.abs(dy), Math.abs(dx));
  const bend = 0.8 * Math.min(angle, Math.PI / 2 - angle);
  const straight = bend < 0.001;
  const length = straight ? chord : chord * bend / Math.sin(bend);
  // 只限制飞行段，短途留足辨识时间，长途避免等待太久。
  const duration = Math.max(0.24, Math.min(0.9, length / heartSpeed));
  if (straight) {
    const linear = (t: number) => t;
    return { length, duration, easeX: linear, easeY: linear };
  }
  const start = angle + bend;
  const projection = (fn: (angle: number) => number) => {
    const origin = fn(start);
    const span = fn(angle - bend) - origin;
    return (t: number) => (fn(start - 2 * bend * t) - origin) / span;
  };
  return { length, duration, easeX: projection(Math.sin), easeY: projection(Math.cos) };
}

export function drawPixelHeart(ctx: CanvasRenderingContext2D, color: Color, half?: HeartHalf) {
  const red = color("brand");
  const shine = color("manual-head");
  const side = half === "left" ? "L" : half === "right" ? "R" : undefined;
  for (const [row, line] of heart.entries()) {
    for (let col = 0; col < line.length; col++) {
      if (line[col] === " " || (side && line[col] !== side)) continue;
      ctx.fillStyle = row === 1 && col === 1 ? shine : red;
      ctx.fillRect(col, row, 1, 1);
    }
  }
}

export function appendPixelHeart(container: HTMLElement, half?: HeartHalf) {
  const canvas = document.createElement("canvas");
  canvas.width = 7;
  canvas.height = 6;
  const colors = getComputedStyle(container);
  const ctx = canvas.getContext("2d");
  if (ctx) drawPixelHeart(ctx, (name) => colors.getPropertyValue("--" + name).trim(), half);
  container.append(canvas);
  return canvas;
}
