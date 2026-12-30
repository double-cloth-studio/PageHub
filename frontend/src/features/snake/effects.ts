type Tile = { x: number; y: number; width: number; height: number };
type Color = (name: string) => string;
const stepTime = 30;
const travelTime = 32 * stepTime;
const highlightTime = 240;
export const reactionDuration = travelTime + highlightTime;
export const placementDuration = 420;
export const rippleDuration = 440;

// 鼠标经过的格子先亮，周围格子延迟亮起并保持较低的亮度。
export function rippleOpacity(age: number, direct: boolean) {
  if (age <= 0 || age >= rippleDuration) return 0;
  const t = age / rippleDuration;
  return (direct ? 0.2 : 0.08) * Math.min(1, t * 11) * (1 - t) ** 2;
}

// 每节延迟固定，强度随传播距离衰减，长蛇也不会整条同时闪亮。
export function wave(age: number, offset: number) {
  const distance = Math.abs(offset);
  const t = (age - distance * stepTime) / highlightTime;
  if (t <= 0 || t >= 1 || distance * stepTime >= travelTime) return 0;
  return (Math.sin(Math.PI * t) * (1 - (distance * stepTime) / travelTime)) ** 2;
}

export function fillTile(ctx: CanvasRenderingContext2D, tile: Tile, scale: number) {
  const dx = (tile.width * (scale - 1)) / 2;
  const dy = (tile.height * (scale - 1)) / 2;
  ctx.fillRect(tile.x - dx, tile.y - dy, tile.width + 2 * dx, tile.height + 2 * dy);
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

const heart = ["0110110", "1111111", "1111111", "0111110", "0011100", "0001000"];

export function drawHeart(ctx: CanvasRenderingContext2D, tile: Tile, age: number, color: Color) {
  const t = age / reactionDuration;
  const unit = Math.max(1, Math.round(Math.min(tile.width, tile.height) / 7));
  const x = Math.round(tile.x + (tile.width - 7 * unit) / 2);
  // 靠近上边界时向下飘，保证爱心完整可见。
  const rise = tile.height * (1 + 1.8 * (1 - (1 - t) ** 2));
  const y = Math.round(tile.y + (tile.y < 3 * tile.height ? rise : -rise));
  ctx.globalAlpha *= 1 - t ** 3;
  for (const [row, line] of heart.entries()) {
    for (let col = 0; col < line.length; col++) {
      if (line[col] === "0") continue;
      ctx.fillStyle = color(row === 1 && col === 1 ? "manual-head" : "brand");
      ctx.fillRect(x + col * unit, y + row * unit, unit, unit);
    }
  }
}
