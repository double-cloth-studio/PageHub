export interface ProjectSource {
  x: number;
  y: number;
  width: number;
  height: number;
  color: string;
}

// 松手前短时间内的实际位移决定惯性。停住再松手或触边时避免长滑行。
export function glide(samples: { x: number; y: number; time: number }[], release: number) {
  const last = samples.at(-1);
  if (!last || release - last.time >= 90) return;
  const first = samples.find((point) => last.time - point.time <= 100);
  if (!first || first === last) return;
  const dx = last.x - first.x;
  const dy = last.y - first.y;
  const distance = Math.hypot(dx, dy);
  const speed = Math.min(2.4, distance / Math.max(16, last.time - first.time)) *
    (1 - Math.max(0, release - last.time) / 90);
  if (speed < 0.08) return;
  // 三次缓出曲线的起始速度是平均速度的三倍。延长常速滑行，快速甩动最多滑行 520px。
  const duration = Math.min(0.65, 0.36 + speed * 0.15);
  const factor = (speed * duration * 1000) / (3 * distance);
  return { x: dx * factor, y: dy * factor, duration };
}

export function projectLayout(
  count: number,
  width: number,
  height: number,
  inset = { top: width < 600 ? 128 : 100, bottom: 68 },
  viewportHeight = height,
) {
  const compact = width < 600 || height < 340;
  const gap = compact ? 12 : 20;
  const availableWidth = Math.max(1, width - (compact ? 32 : 64));
  const availableHeight = Math.max(1, height - inset.top - inset.bottom - 16);
  const centerY = inset.top + availableHeight / 2 + 8;
  const minSize = compact ? 136 : 176;
  const capacity = (space: number) => Math.max(1, Math.floor((space + gap) / (minSize + gap)));
  const maxColumns = capacity(availableWidth);
  const maxRows = capacity(availableHeight);
  const initialCount = Math.min(count, maxColumns * maxRows);
  // 枚举可读的矩形。优先完整行，余数均摊到各行，不把少量项目拉成一长排。
  const ratio = Math.max(0.75, Math.min(1.65, availableWidth / availableHeight));
  let columns = 1;
  let rows = 1;
  let best = Infinity;
  for (let c = 1; c <= Math.min(initialCount, maxColumns); c++) {
    const r = Math.ceil(initialCount / c);
    if (r > maxRows) continue;
    const vacancies = c * r - initialCount;
    const score = Math.abs(Math.log(c / r / ratio)) + vacancies * 0.24;
    if (score < best) {
      best = score;
      columns = c;
      rows = r;
    }
  }
  const size = Math.floor(
    Math.max(
      1,
      Math.min(260, (availableWidth + gap) / columns - gap, (availableHeight + gap) / rows - gap),
    ),
  );
  const pitch = size + gap;
  const points: { x: number; y: number }[] = [];
  for (let row = 0; row < rows; row++) {
    const length = Math.floor(initialCount / rows) + Number(row < initialCount % rows);
    for (let col = 0; col < length; col++) {
      points.push({ x: (col - (length - 1) / 2) * pitch, y: (row - (rows - 1) / 2) * pitch });
    }
  }
  // 首屏容量随视口变化，其余项目按确定顺序在外围扩展。
  let ring = 1;
  while (points.length < count) {
    const radiusX = width / 2 + pitch * (ring - 0.2);
    // 画布可延伸到工具栏下方，外围项目须从整个视口之外开始。
    const radiusY = Math.max(viewportHeight / 2, pitch * 2) + pitch * (ring - 0.2);
    for (let side = 0; side < 4 && points.length < count; side++) {
      for (let step = -ring; step <= ring && points.length < count; step++) {
        points.push(
          side % 2 === 0
            ? { x: side === 0 ? radiusX : -radiusX, y: step * pitch }
            : { x: step * pitch, y: side === 1 ? radiusY : -radiusY },
        );
      }
    }
    ring++;
  }
  return { size, points, initialCount, centerY, inset };
}

export function limitProjectPan(
  x: number,
  y: number,
  scale: number,
  width: number,
  height: number,
  layout: ReturnType<typeof projectLayout>,
  { coasting, offsets }: { coasting?: boolean; offsets?: { x: number; y: number }[] } = {},
) {
  const size = layout.size * scale;
  const visible = Math.min(size * 0.75, 88, width / 2, height / 2);
  const top = Math.min(layout.inset.top, height / 2);
  const bottom = Math.max(top + visible, height - layout.inset.bottom);
  let closest = { x: 0, y: 0 };
  let distance = Infinity;
  for (const [index, point] of layout.points.entries()) {
    const offset = offsets?.[index];
    const left = (width / 2 + point.x + (offset?.x ?? 0)) * scale - size / 2;
    const upper = (layout.centerY + point.y + (offset?.y ?? 0)) * scale - size / 2;
    const nextX = Math.max(visible - left - size, Math.min(x, width - visible - left));
    const nextY = Math.max(top + visible - upper - size, Math.min(y, bottom - visible - upper));
    const delta = (nextX - x) ** 2 + (nextY - y) ** 2;
    if (!delta) return { x, y };
    if (delta < distance) {
      closest = { x: nextX, y: nextY };
      distance = delta;
    }
  }
  if (distance === Infinity || !visible) return closest;
  if (coasting) {
    // 只反射撞墙方向的剩余行程，另一轴继续滑行。回弹随撞击强度增加，最大不超过四分之一张卡。
    const limit = Math.min(48, size / 4);
    closest.x -= limit * Math.tanh(0.38 * (x - closest.x) / limit);
    closest.y -= limit * Math.tanh(0.38 * (y - closest.y) / limit);
  } else if (offsets) {
    // 卡片可能追过已停下的镜头。保留少量越界回弹空间，整组修正以免破坏碰撞间距。
    const give = visible / 3;
    closest.x += give * Math.tanh((x - closest.x) / give);
    closest.y += give * Math.tanh((y - closest.y) / give);
  }
  return closest;
}
