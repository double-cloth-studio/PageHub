export interface ProjectSource {
  x: number;
  y: number;
  width: number;
  height: number;
  color: string;
}

type PanSample = { x: number; y: number; time: number };

export function pinchCenter(touches: TouchList) {
  if (touches.length !== 2) return;
  const [a, b] = touches;
  return { x: (a.clientX + b.clientX) / 2, y: (a.clientY + b.clientY) / 2 };
}

type ContentBox = { x: number; y: number; width: number; height: number; size: number };

// 新排版从原位置和字号开始过渡。恢复多行时逐渐露出新增文字，避免溢出卡片。
export function projectContentFrames(from: ContentBox, to: ContentBox, clipText: boolean): Keyframe[] | undefined {
  if (!to.height) return;
  if (!from.height) return [{ opacity: 0 }, { opacity: 1 }];
  const x = from.x - to.x, y = from.y - to.y;
  if (!x && !y && from.size === to.size) return;
  const ratio = from.size / to.size;
  const start: Keyframe = { transform: `translate(${x}px, ${y}px) scale(${ratio})` };
  const end: Keyframe = { transform: "translate(0) scale(1)" };
  if (clipText && ratio > 1) {
    const right = Math.max(0, to.width - from.width / ratio);
    const bottom = Math.max(0, to.height - from.height / ratio);
    start.clipPath = `inset(0 ${right}px ${bottom}px 0)`;
    end.clipPath = "inset(0)";
  }
  return [start, end];
}

// 只用镜头实际走过的距离估算速度，触边时不计入继续向外拖动的距离。
function panVelocity(samples: PanSample[], held = false) {
  const last = samples.at(-1);
  let first = samples.at(-2);
  if (!first || !last) return;
  // 反向前的位移不抵消最近一次甩动。停顿后仅收到一次移动时，只允许短滑行。
  if (!held && last.time - first.time > 100) return;
  for (let i = samples.length - 3; i >= 0; i--) {
    const point = samples[i]!;
    if (last.time - point.time > 100) break;
    if ((first.x - point.x) * (last.x - first.x) + (first.y - point.y) * (last.y - first.y) < 0) break;
    first = point;
  }
  const dx = last.x - first.x;
  const dy = last.y - first.y;
  const distance = Math.hypot(dx, dy);
  const speed = Math.min(2.4, distance / Math.max(16, Math.min(100, last.time - first.time)));
  if (speed < 0.08) return;
  return { x: dx / distance, y: dy / distance, speed, time: last.time };
}

// 按住急停时只让牵引点顺势滑出再收回，避免改变鼠标锚点或叠加到松手速度上。
export function heldGlide(samples: PanSample[], now: number) {
  const velocity = panVelocity(samples, true);
  if (!velocity) return;
  // 留出相邻指针事件的间隔。随后从原速度减速，约 80ms 滑到最远，320ms 回到锚点。
  const age = now - velocity.time - 8;
  if (age <= 0 || age >= 320) return;
  const distance = velocity.speed * age * (1 - age / 320) ** 3;
  return { x: velocity.x * distance, y: velocity.y * distance };
}

export function glide(samples: PanSample[], release: number) {
  const velocity = panVelocity(samples);
  if (!velocity) return;
  const speed = velocity.speed * (1 - Math.max(0, release - velocity.time) / 90);
  if (speed < 0.08) return;
  // 三次缓出曲线的起始速度是平均速度的三倍。延长常速滑行，快速甩动最多滑行 520px。
  const duration = Math.min(0.65, 0.36 + speed * 0.15);
  const distance = (speed * duration * 1000) / 3;
  return { x: velocity.x * distance, y: velocity.y * distance, duration };
}

export function projectLayout(
  count: number,
  width: number,
  height: number,
  inset = { top: width < 600 ? 128 : 100, bottom: 68 },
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
  // 首屏排满后沿同一网格扩展，先补左右两侧和上下两行，再填四角。
  function append(x: number, y: number) {
    if (points.length < count) points.push({ x: x * pitch, y: y * pitch });
  }
  for (let ring = 1; points.length < count; ring++) {
    const right = (columns - 1) / 2 + ring;
    const bottom = (rows - 1) / 2 + ring;
    for (let y = 1 - bottom; y < bottom; y++) {
      append(right, y);
      append(-right, y);
    }
    for (const y of [bottom, -bottom]) {
      for (let x = 1 - right; x < right; x++) append(x, y);
    }
    for (const y of [bottom, -bottom]) {
      append(right, y);
      append(-right, y);
    }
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
