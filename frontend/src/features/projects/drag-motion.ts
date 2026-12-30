type Point = { x: number; y: number };
type Card = Point & {
  origin: Point;
  vx: number;
  vy: number;
  delay: number;
  mass: number;
  stiffness: number;
  damping: number;
  bend: number;
};
const restitution = 0.35;
const maxDelay = 0.14;

// 正方形只沿穿入较浅的轴传递冲量，保留切向速度。分离中的卡片只修正位置。
function contact(a: Card, b: Card, span: number) {
  const dx = b.origin.x + b.x - a.origin.x - a.x;
  const dy = b.origin.y + b.y - a.origin.y - a.y;
  const overlap = span - Math.max(Math.abs(dx), Math.abs(dy));
  if (overlap <= 0.01) return false;
  const axis = Math.abs(dx) > Math.abs(dy) ? "x" : "y";
  const velocity = axis === "x" ? "vx" : "vy";
  const sign = (axis === "x" ? dx : dy) < 0 ? -1 : 1;
  // 离抓取点最近的卡片受指针牵引，碰撞时偏移更小。
  const share = b.mass / (a.mass + b.mass);
  a[axis] -= sign * overlap * share;
  b[axis] += sign * overlap * (1 - share);
  const speed = a[velocity] - b[velocity];
  if (speed * sign > 0) {
    const impulse = speed * (1 + restitution);
    a[velocity] -= impulse * share;
    b[velocity] += impulse * (1 - share);
  }
  return true;
}

// 在未缩放的画布坐标中模拟。每张卡片由阻尼弹簧牵向原格，牵引按距离延迟到达。
export function createDragMotion(points: Point[], size: number, x: number, y: number) {
  const cards: Card[] = points.map((origin) => ({
    origin, x, y, vx: 0, vy: 0, delay: 0, mass: 1, stiffness: 0, damping: 0, bend: 0,
  }));
  const path = [{ time: 0, x, y }];
  const center = { x, y };
  const limit = size * 0.44;
  const span = size + Math.min(8, size * 0.04);
  // 行列间距不完全一致。只为偏移范围内可能相碰的邻居建立一次配对。
  const pairs: [Card, Card][] = [];
  const sorted = [...cards].sort((a, b) => a.origin.x - b.origin.x);
  for (let i = 0; i < sorted.length; i++) {
    const a = sorted[i]!;
    for (let j = i + 1; j < sorted.length; j++) {
      const b = sorted[j]!;
      if (b.origin.x - a.origin.x > span + 2 * limit) break;
      if (Math.abs(b.origin.y - a.origin.y) <= span + 2 * limit) pairs.push([a, b]);
    }
  }

  function grab(pointer: Point, random = Math.random) {
    const last = path[path.length - 1]!;
    // 中途重新抓取时丢弃旧轨迹，保留各卡片的位置和速度。
    path.splice(0, path.length - 1);
    const distances = cards.map((card) => Math.hypot(
      card.origin.x + card.x - last.x - pointer.x,
      card.origin.y + card.y - last.y - pointer.y,
    ));
    const nearest = Math.min(...distances);
    cards.forEach((card, i) => {
      const distance = (distances[i]! - nearest) / size;
      const grip = Math.exp(-2.4 * distance);
      // 每次抓取只取样一次。弹性和侧偏各有差异，拖动中不会逐帧抖动。
      const frequency = (19 + 19 * grip) * (0.93 + 0.14 * random());
      card.bend = (random() * 2 - 1) * (0.22 - 0.09 * grip);
      card.delay = Math.min(maxDelay, distance * 0.038);
      card.mass = 1 + grip;
      card.stiffness = frequency ** 2;
      card.damping = 2 * frequency * (0.43 + 0.34 * grip);
    });
  }

  function step(seconds: number, x: number, y: number) {
    const last = path[path.length - 1]!;
    const elapsed = Math.max(0.001, Math.min(0.05, seconds));
    const end = last.time + elapsed;
    path.push({ time: end, x, y });
    // 帧间隔较大时分步积分，避免快速反向拖动穿过相邻卡片。
    const steps = Math.ceil(elapsed * 180);
    const dt = elapsed / steps;
    const follow = 1 - Math.exp(-26 * dt);
    for (let i = 1; i <= steps; i++) {
      const time = last.time + i * dt;
      // 限位范围也要平滑跟进，快速甩动时远处卡片才不会被边界同时推走。
      center.x += (last.x + (x - last.x) * i / steps - center.x) * follow;
      center.y += (last.y + (y - last.y) * i / steps - center.y) * follow;
      for (const card of cards) {
        const target = time - card.delay;
        let index = path.length - 1;
        while (index > 1 && path[index - 1]!.time > target) index--;
        const a = path[index - 1]!, b = path[index]!;
        const t = Math.max(0, (target - a.time) / (b.time - a.time));
        const tx = a.x + (b.x - a.x) * t;
        const ty = a.y + (b.y - a.y) * t;
        // 侧向力垂直于当前速度，转弯和回弹时自然换向，静止时归零。
        const { vx, vy, bend } = card;
        card.vx += ((tx - card.x) * card.stiffness - (vx + vy * bend) * card.damping) * dt;
        card.vy += ((ty - card.y) * card.stiffness - (vy - vx * bend) * card.damping) * dt;
        card.x = Math.max(center.x - limit, Math.min(center.x + limit, card.x + card.vx * dt));
        card.y = Math.max(center.y - limit, Math.min(center.y + limit, card.y + card.vy * dt));
      }
      // 一次碰撞可能继续推到下一张卡片，没有接触时立即结束。
      for (let pass = 0; pass < 8; pass++) {
        let hit = false;
        for (const [a, b] of pairs) if (contact(a, b, span)) hit = true;
        if (!hit) break;
      }
    }
    while (path.length > 2 && path[1]!.time <= end - maxDelay) path.shift();
    return path.some((p) => p.x !== x || p.y !== y) || cards.some((card) =>
      Math.abs(card.x - x) + Math.abs(card.y - y) > 0.04 ||
      Math.abs(card.vx) + Math.abs(card.vy) > 0.5,
    );
  }
  return { cards, grab, step };
}
