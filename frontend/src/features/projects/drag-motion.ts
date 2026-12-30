type Point = { x: number; y: number };
type Card = Point & {
  origin: Point;
  zoomOffset: Point;
  vx: number;
  vy: number;
  delay: number;
  mass: number;
  stiffness: number;
  damping: number;
  bend: number;
  stretch: number;
  shear: number;
  pressure: number;
  shearPressure: number;
  stretchSpeed: number;
  shearSpeed: number;
};
type Pair = {
  a: Card;
  b: Card;
  dx: number;
  dy: number;
  share: number;
  touching: boolean;
};
const maxDelay = 0.14;
const maxStrain = 0.043;

// 两个弹簧分别控制轴向和斜向形变。沿速度方向拉长、横向收窄，保持面积近似不变。
function deform(card: Card, size: number, dt: number, allowance: number) {
  const { vx, vy } = card;
  const pull = 0.03 / (vx * vx + vy * vy + (size * 2.5) ** 2);
  // 上一步各接触面传来的压力只改变弹簧目标，持续推挤不会逐次叠加回弹。
  const stretch = pull * (vx * vx - vy * vy) + 0.03 * Math.tanh(card.pressure);
  const shear = pull * 2 * vx * vy + 0.03 * Math.tanh(card.shearPressure);
  card.pressure = card.shearPressure = 0;
  const frequency = 47;
  card.stretchSpeed += ((stretch - card.stretch) * frequency - 1.35 * card.stretchSpeed) * frequency * dt;
  card.shearSpeed += ((shear - card.shear) * frequency - 1.35 * card.shearSpeed) * frequency * dt;
  card.stretch += card.stretchSpeed * dt;
  card.shear += card.shearSpeed * dt;
  const strain = Math.abs(card.stretch) + Math.abs(card.shear);
  if (strain > allowance) {
    card.stretch *= allowance / strain;
    card.shear *= allowance / strain;
  }
}

function compress(card: Card, nx: number, ny: number, pressure: number, kick: number) {
  // 沿接触法线压缩，斜碰时同时改变两条对角线。限制连环碰撞的累积冲量。
  const axial = ny * ny - nx * nx;
  const diagonal = -2 * nx * ny;
  card.pressure += axial * pressure;
  card.shearPressure += diagonal * pressure;
  if (!kick) return;
  card.stretchSpeed = Math.max(-5, Math.min(5, card.stretchSpeed + axial * kick));
  card.shearSpeed = Math.max(-5, Math.min(5, card.shearSpeed + diagonal * kick));
}

function contact(pair: Pair, size: number, span: number, corner: number, dt: number) {
  const { a, b, share } = pair;
  const dx = pair.dx + b.x - a.x;
  const dy = pair.dy + b.y - a.y;
  const extent = span + (Math.abs(a.shear) + Math.abs(b.shear)) * size / 2;
  const stretch = (a.stretch + b.stretch) * size / 2;
  const overlapX = extent + stretch - Math.abs(dx);
  const overlapY = extent - stretch - Math.abs(dy);
  let overlap = Math.min(overlapX, overlapY);
  let nx = overlapX < overlapY ? 1 : 0;
  let ny = 1 - nx;
  // 直边沿短轴分离，角部沿两圆心的连线分离，避免斜撞时在横纵方向间跳变。
  if (overlap > 0 && overlapX < corner && overlapY < corner) {
    const x = corner - overlapX;
    const y = corner - overlapY;
    const length = Math.sqrt(x * x + y * y);
    overlap = corner - length;
    nx = x / length;
    ny = y / length;
  }
  if (overlap <= 0.01) {
    // 形变恢复时接触面会轻微开合，两张卡片真正分开后才允许再次撞击。
    if (pair.touching && overlap < -2 && Math.max(Math.abs(dx), Math.abs(dy)) > span + 2)
      pair.touching = false;
    return 0;
  }
  if (dx < 0) nx = -nx;
  if (dy < 0) ny = -ny;
  // 离抓取点最近的卡片受指针牵引，碰撞时偏移更小。
  a.x -= nx * overlap * share;
  a.y -= ny * overlap * share;
  b.x += nx * overlap * (1 - share);
  b.y += ny * overlap * (1 - share);

  const speed = (a.vx - b.vx) * nx + (a.vy - b.vy) * ny;
  if (speed > 0) {
    // 首次接触按相对速度回弹。持续推挤只抵消靠近速度，双方可沿接触面滑动。
    const strength = pair.touching ? 0 : speed / (speed + 0.55 * size);
    const impulse = speed * (1 + 0.1 * strength);
    a.vx -= nx * impulse * share;
    a.vy -= ny * impulse * share;
    b.vx += nx * impulse * (1 - share);
    b.vy += ny * impulse * (1 - share);
    const pressure = impulse / (size * dt * 160);
    const kick = 2.6 * Math.tanh(0.55 * impulse * strength / size);
    compress(a, nx, ny, pressure, kick);
    compress(b, nx, ny, pressure, kick);
  }
  pair.touching = true;
  return overlap;
}

// 轨迹记录相对画布中心的屏幕位移和比例，卡片的弹簧和碰撞始终在未缩放的坐标中计算。
export function createDragMotion(points: Point[], size: number, x: number, y: number, scale = 1) {
  const cards: Card[] = points.map((origin) => ({
    origin, zoomOffset: { x: 0, y: 0 },
    x: x / scale, y: y / scale, vx: 0, vy: 0, delay: 0, mass: 1, stiffness: 0, damping: 0, bend: 0,
    stretch: 0, shear: 0, stretchSpeed: 0, shearSpeed: 0, pressure: 0, shearPressure: 0,
  }));
  const path = [{ time: 0, x, y, k: scale, vx: 0, vy: 0, vk: 0 }];
  const center = { x, y };
  let pivot = { x: 0, y: 0 };
  let pulse = 0, pulseSpeed = 0;
  const limit = size * 0.44;
  const padding = Math.min(8, size * 0.04);
  const span = size + padding;
  const reach = span + size * maxStrain + 2 * limit;
  // 行列间距不完全一致。只为偏移范围内可能相碰的邻居建立一次配对。
  const pairs: Pair[] = [];
  const sorted = [...cards].sort((a, b) => a.origin.x - b.origin.x);
  for (let i = 0; i < sorted.length; i++) {
    const a = sorted[i]!;
    for (let j = i + 1; j < sorted.length; j++) {
      const b = sorted[j]!;
      const dx = b.origin.x - a.origin.x;
      const dy = b.origin.y - a.origin.y;
      if (dx > reach) break;
      if (Math.abs(dy) <= reach) pairs.push({ a, b, dx, dy, share: 0.5, touching: false });
    }
  }

  function grab(pointer: Point, random = Math.random) {
    pivot = pointer;
    const last = path[path.length - 1]!;
    // 中途重新抓取时丢弃旧轨迹，保留各卡片的位置和速度。
    path.splice(0, path.length - 1);
    const distances = cards.map((card) => Math.hypot(
      card.origin.x + card.x - last.x / last.k - pointer.x,
      card.origin.y + card.y - last.y / last.k - pointer.y,
    ));
    const nearest = Math.min(...distances);
    cards.forEach((card, i) => {
      // 以指针为缩放中心，只让一小段径向位移参与弹簧，避免偏心缩放时整组横移。
      const dx = card.origin.x - pivot.x, dy = card.origin.y - pivot.y;
      const lag = 0.36 / (1 + Math.hypot(dx, dy) / (3 * size));
      card.zoomOffset.x = pivot.x + dx * lag;
      card.zoomOffset.y = pivot.y + dy * lag;
      const distance = (distances[i]! - nearest) / size;
      const grip = Math.exp(-2.4 * distance);
      // 每次抓取只取样一次。弹性和侧偏各有差异，拖动中不会逐帧抖动。
      const frequency = (19 + 19 * grip) * (0.93 + 0.14 * random());
      card.bend = (random() * 2 - 1) * (0.22 - 0.09 * grip);
      card.delay = Math.min(maxDelay, distance * 0.038);
      card.mass = 1 + grip;
      card.stiffness = frequency ** 2;
      card.damping = 2 * frequency * (0.51 + 0.26 * grip);
    });
    for (const pair of pairs) pair.share = pair.b.mass / (pair.a.mass + pair.b.mass);
  }

  function step(seconds: number, x: number, y: number, k = 1) {
    const last = path[path.length - 1]!;
    const elapsed = Math.max(0.001, Math.min(0.05, seconds));
    const end = last.time + elapsed;
    path.push({
      time: end, x, y, k,
      vx: (x - last.x) / elapsed, vy: (y - last.y) / elapsed, vk: (k - last.k) / elapsed,
    });
    // 每步最多 6ms，让 60Hz 下交替出现的 16.6ms 和 16.7ms 都分成三步。
    const steps = Math.ceil(elapsed / 0.006);
    const dt = elapsed / steps;
    const follow = 1 - Math.exp(-26 * dt);
    let previous = last.k;
    for (let i = 1; i <= steps; i++) {
      const time = last.time + i * dt;
      const zoom = last.k + (k - last.k) * i / steps;
      const ratio = previous / zoom;
      // 指针处没有径向位移，也要随比例变化轻轻收放。连续滚动共用弹簧和形变上限。
      if (ratio !== 1) {
        center.x += pivot.x * (previous - zoom);
        center.y += pivot.y * (previous - zoom);
      }
      pulseSpeed -= (900 * pulse + 26 * pulseSpeed) * dt;
      pulse = Math.max(-0.024, Math.min(0.024, pulse + pulseSpeed * dt + 0.18 * (ratio - 1)));
      const allowance = maxStrain - Math.abs(pulse);
      const currentSpan = span + size * pulse;
      previous = zoom;
      // 限位范围也要平滑跟进，快速甩动时远处卡片才不会被边界同时推走。
      center.x += (last.x + (x - last.x) * i / steps - center.x) * follow;
      center.y += (last.y + (y - last.y) * i / steps - center.y) * follow;
      const cx = center.x / zoom, cy = center.y / zoom;
      for (const card of cards) {
        const { zoomOffset } = card;
        if (ratio !== 1) {
          card.x += (zoomOffset.x + card.x) * (ratio - 1);
          card.y += (zoomOffset.y + card.y) * (ratio - 1);
          card.vx *= ratio;
          card.vy *= ratio;
        }
        const target = time - card.delay;
        let index = path.length - 1;
        while (index > 1 && path[index - 1]!.time > target) index--;
        const a = path[index - 1]!, b = path[index]!;
        const offset = Math.max(0, target - a.time);
        const lag = a.k + b.vk * offset - zoom;
        const tx = (a.x + b.vx * offset + zoomOffset.x * lag) / zoom;
        const ty = (a.y + b.vy * offset + zoomOffset.y * lag) / zoom;
        // 牵引点慢下来时让卡片多滑一段，低速时恢复原阻尼，避免反复摆动。
        const { vx, vy, bend } = card;
        const speedSquared = vx * vx + vy * vy;
        const targetVX = (b.vx + zoomOffset.x * b.vk) / zoom;
        const targetVY = (b.vy + zoomOffset.y * b.vk) / zoom;
        const excess = Math.max(0, speedSquared - targetVX * targetVX - targetVY * targetVY);
        const coast = excess / (speedSquared + (size * 1.6) ** 2);
        const damping = card.damping * (1 - 0.45 * coast);
        // 侧向力垂直于当前速度，转弯和回弹时自然换向，静止时归零。
        card.vx += ((tx - card.x) * card.stiffness - (vx + vy * bend) * damping) * dt;
        card.vy += ((ty - card.y) * card.stiffness - (vy - vx * bend) * damping) * dt;
        // 快速甩动触及跟随范围时，以实际位移求速度，避免限位前的速度引发虚假撞击。
        const dx = Math.max(cx - limit - card.x, Math.min(cx + limit - card.x, card.vx * dt));
        const dy = Math.max(cy - limit - card.y, Math.min(cy + limit - card.y, card.vy * dt));
        card.vx = dx / dt;
        card.vy = dy / dt;
        card.x += dx;
        card.y += dy;
        deform(card, size, dt, allowance);
      }
      // 长排卡片可能连锁挤压。只在出帧前仍明显挤入间隙时追加修正。
      const maxPasses = i === steps ? 24 : 8;
      for (let pass = 1; pass <= maxPasses; pass++) {
        let depth = 0;
        for (const pair of pairs)
          depth = Math.max(depth, contact(pair, size, currentSpan, 2 * padding, dt));
        if (depth < 0.05 || (pass >= 8 && depth < padding / 4)) break;
      }
    }
    while (path.length > 2 && path[1]!.time <= end - maxDelay) path.shift();
    const panX = x / k, panY = y / k;
    const moving = Math.abs(pulse) > 0.0002 || Math.abs(pulseSpeed) > 0.005 ||
      path.some((p) => p.x !== x || p.y !== y || p.k !== k) || cards.some((card) =>
      Math.abs(card.x - panX) + Math.abs(card.y - panY) > 0.04 ||
      Math.abs(card.vx) + Math.abs(card.vy) > 0.5 ||
      Math.abs(card.stretch) + Math.abs(card.shear) > 0.0002 ||
      Math.abs(card.stretchSpeed) + Math.abs(card.shearSpeed) > 0.005,
    );
    if (moving) return true;
    // 与移除变换后的画面精确对齐，停稳再拖时不带入残余弹力。
    pulse = pulseSpeed = 0;
    for (const card of cards) {
      card.x = panX;
      card.y = panY;
      card.vx = card.vy = card.stretch = card.shear = 0;
      card.stretchSpeed = card.shearSpeed = card.pressure = card.shearPressure = 0;
    }
    return false;
  }
  return { cards, grab, step, get pulse() { return pulse; } };
}
