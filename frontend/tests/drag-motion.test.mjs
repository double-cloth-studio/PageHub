import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { createDragMotion } = await loadModule("../src/features/projects/drag-motion.ts");
const { glide, heldGlide, limitProjectPan, pinchCenter, projectContentFrames, projectLayout } =
  await loadModule("../src/features/projects/project-layout.ts");
const row = [0, 1, 2, 3].map((i) => ({ x: -270 * i, y: 0 }));
const straight = () => 0.5;

// 用变换后的四角检查画面间距，压缩时卡片中心可以比原先更近。
function bounds({ x, y, origin, stretch, shear }, size, pulse = 0) {
  const xs = [], ys = [];
  for (const u of [-size / 2, size / 2]) {
    for (const v of [-size / 2, size / 2]) {
      xs.push(origin.x + x + (1 + pulse + stretch) * u + shear * v);
      ys.push(origin.y + y + shear * u + (1 + pulse - stretch) * v);
    }
  }
  return { left: Math.min(...xs), right: Math.max(...xs), top: Math.min(...ys), bottom: Math.max(...ys) };
}

test("拖动从抓取点向外传递，重新抓取时保留位置和惯性", () => {
  const motion = createDragMotion(row, 250, 30, -20);
  motion.grab(row[0], straight);
  motion.step(1 / 60, 45, -20);
  const [near, next, , far] = motion.cards;
  assert.ok(near.x > 30);
  assert.equal(next.x, 30);
  assert.equal(far.x, 30);
  motion.step(1 / 30, 80, -20);
  assert.ok(near.x > next.x && next.x > far.x);
  assert.equal(far.x, 30);
  const positions = () => motion.cards.map(({ x, y, vx, vy, stretch, shear }) => [x, y, vx, vy, stretch, shear]);
  const before = positions();
  motion.grab(row[3], straight);
  assert.deepEqual(positions(), before);
  motion.step(1 / 60, 80, -35);
  assert.ok(far.y < -20);
  assert.equal(near.y, -20);
});

test("起步有缓冲，快速甩动不会立刻把远处卡片一起推走", () => {
  for (const hz of [30, 60, 120]) {
    const motion = createDragMotion(row, 250, 0, 0);
    motion.grab(row[0], straight);
    for (let i = 1; i <= hz / 30; i++) motion.step(1 / hz, 720 * i / hz, 0);
    const [near, next] = motion.cards;
    assert.ok(near.x > 4 && near.x < 9);
    assert.equal(next.x, 0);
  }
  const flick = createDragMotion(row, 250, 0, 0);
  flick.grab(row[0], straight);
  flick.step(1 / 60, 200, 0);
  assert.ok(flick.cards[0].x > 0 && flick.cards[0].x < 50);
  assert.equal(flick.cards.at(-1).x, 0);
});

test("指针停住时整组短暂越过目标再收稳，抓取的卡片也保留余速", () => {
  for (const hz of [30, 60, 120]) {
    const motion = createDragMotion(row, 250, 0, 0);
    motion.grab(row[0], straight);
    for (let i = 1; i <= hz / 3; i++) motion.step(1 / hz, 960 * i / hz, 0);
    let peak = 0, first = 0;
    for (let i = 0; i < hz * 2; i++) {
      if (!motion.step(1 / hz, 320, 0)) break;
      const mean = motion.cards.reduce((sum, card) => sum + card.x, 0) / row.length;
      peak = Math.max(peak, mean - 320);
      first = Math.max(first, motion.cards[0].x - 320);
    }
    assert.ok(peak > 10 && peak < 20);
    assert.ok(first > 4 && first < 12);
    assert.ok(motion.cards.every((card) => Math.abs(card.x - 320) < 0.05));
  }
});

test("按住急停时单卡顺势滑出，换帧率或缩放后屏幕行程接近，停稳松手不再滑动", () => {
  const samples = [{ x: 224, y: 0, time: 0 }, { x: 320, y: 0, time: 100 }];
  for (const hz of [30, 60, 120]) {
    for (const k of [0.6, 1, 2.2]) {
      const motion = createDragMotion([row[0]], 250, 0, 0, k);
      motion.grab(row[0], straight);
      for (let i = 1; i <= hz / 3; i++) motion.step(1 / hz, 960 * i / hz, 0, k);
      let peak = 0;
      for (let i = 1; i <= hz; i++) {
        const drift = heldGlide(samples, 100 + 1000 * i / hz);
        motion.step(1 / hz, 320 + (drift?.x ?? 0), 0, k);
        peak = Math.max(peak, motion.cards[0].x * k - 320);
      }
      assert.ok(peak > 28 && peak < 40);
      assert.equal(motion.step(1 / hz, 320, 0, k), false);
      assert.equal(motion.cards[0].x * k, 320);
    }
  }
  assert.equal(glide(samples, 1100), undefined);
});

test("按住时的惯性跟随方向和速度，触边停稳、超过时限和重新抓取时归零", () => {
  const start = { x: 0, y: 0, time: 0 };
  const drag = (n) => [start, { x: -60 * n, y: 80 * n, time: 100 }];
  const slow = heldGlide(drag(0.5), 188);
  const fast = heldGlide(drag(5), 188);
  assert.ok(fast.x < slow.x && slow.x < 0 && fast.y > slow.y && slow.y > 0);
  assert.ok(Math.abs(fast.x / fast.y + 0.75) < 0.001);
  assert.ok(Math.hypot(fast.x, fast.y) < 82);
  assert.equal(heldGlide(drag(0), 188), undefined);
  assert.equal(heldGlide(drag(1), 450), undefined);
  assert.equal(heldGlide([start], 80), undefined);
  assert.equal(heldGlide([], 80), undefined);
  const reversal = [start, { x: 80, y: 0, time: 60 }, { ...start, time: 100 }];
  assert.ok(heldGlide(reversal, 188).x < 0);
  const sparse = [start, { x: 120, y: 0, time: 1000 }];
  assert.ok(heldGlide(sparse, 1088).x > 0);
  assert.equal(glide(sparse, 1001), undefined);
});

test("偏心滚轮缩放时指针处原地收放，外围卡片先滞后再回弹", () => {
  const points = [850, 1120, 1390].map((x) => ({ x, y: -350 }));
  for (const hz of [30, 60, 120]) {
    for (const k of [0.84, 1.19]) {
      const motion = createDragMotion(points, 250, -790, 280);
      const pivot = points[0];
      motion.grab(pivot, straight);
      const x = -790 + pivot.x * (1 - k), y = 280 + pivot.y * (1 - k);
      const direction = Math.sign(1 - k);
      let lag = 0, recoil = 0, pulse = 0, rebound = 0, active = true;
      for (let i = 0; i < hz * 2 && active; i++) {
        active = motion.step(1 / hz, x, y, k);
        const [anchor, , far] = motion.cards;
        assert.ok(Math.hypot(anchor.x * k - x, anchor.y * k - y) < 0.01);
        const offset = direction * (far.x * k - x);
        lag = Math.max(lag, offset);
        recoil = Math.max(recoil, -offset);
        pulse = Math.max(pulse, direction * motion.pulse);
        rebound = Math.max(rebound, -direction * motion.pulse);
        const boxes = motion.cards.map((card) => bounds(card, 250, motion.pulse));
        assert.ok(boxes[0].right < boxes[1].left && boxes[1].right < boxes[2].left);
      }
      assert.ok(lag > 10 && lag < 30 && recoil > 1 && recoil < 6);
      assert.ok(pulse > 0.01 && pulse <= 0.024 && rebound > 0.001);
      assert.equal(active, false);
      assert.equal(motion.pulse, 0);
    }
  }
});

test("双指连续捏合和张开以两指中点为锚，外围卡片滞后，松手回弹后归位", () => {
  const touches = [{ clientX: 42, clientY: 160 }, { clientX: 218, clientY: 312 }];
  const pivot = pinchCenter(touches);
  assert.deepEqual(pivot, { x: 130, y: 236 });
  assert.deepEqual(pinchCenter([...touches].reverse()), pivot);
  assert.equal(pinchCenter(touches.slice(0, 1)), undefined);
  const points = [pivot, { x: pivot.x + 180, y: pivot.y }];
  for (const delta of [-0.4, 0.4]) {
    const motion = createDragMotion(points, 165, 0, 0);
    motion.grab(pivot, straight);
    let pulse = 0, recoil = 0, lag = 0, active = true;
    for (let i = 1; i <= 120 && active; i++) {
      const k = 1 + delta * Math.min(i / 12, 1);
      const dx = pivot.x * (1 - k), dy = pivot.y * (1 - k);
      active = motion.step(1 / 60, dx, dy, k);
      const [center, outer] = motion.cards;
      assert.ok(Math.hypot(center.x * k - dx, center.y * k - dy) < 0.1);
      lag = Math.max(lag, Math.sign(delta) * (dx - outer.x * k));
      pulse = Math.max(pulse, -Math.sign(delta) * motion.pulse);
      if (i > 12) recoil = Math.max(recoil, Math.sign(delta) * motion.pulse);
    }
    assert.ok(lag > 1 && pulse > 0.002 && recoil > 0.0002);
    assert.equal(active, false);
    assert.equal(motion.pulse, 0);
  }
});

test("缩小后文字从原位置和字号过渡，回正时逐渐显示更多文字", () => {
  const regular = { x: 20, y: 103, size: 16, width: 200, height: 48 };
  const tight = { ...regular, y: 91, size: 20, height: 30 };
  const hidden = { ...tight, height: 0 };
  const [start, end] = projectContentFrames(regular, tight, true);
  assert.equal(start.transform, "translate(0px, 12px) scale(0.8)");
  assert.equal(end.transform, "translate(0) scale(1)");
  const [restore] = projectContentFrames(tight, regular, true);
  assert.equal(restore.clipPath, "inset(0 40px 24px 0)");
  assert.equal(projectContentFrames(regular, regular, true), undefined);
  assert.equal(projectContentFrames(tight, hidden, true), undefined);
  assert.deepEqual(projectContentFrames(hidden, tight, true), [{ opacity: 0 }, { opacity: 1 }]);
});

test("只改变缩放比例回正时，两侧卡片对称滞后、形变和回弹，中心不漂移", () => {
  const points = [-2, -1, 0, 1, 2].map((i) => ({ x: i * 270, y: 0 }));
  for (const start of [0.6, 1.2, 2.2]) {
    const motion = createDragMotion(points, 250, 0, 0, start);
    motion.grab(points[2], straight);
    let strain = 0, lag = 0, active = true;
    for (let frame = 1; frame <= 120 && active; frame++) {
      const k = 1 + (start - 1) * Math.max(0, 1 - frame / 24) ** 3;
      active = motion.step(1 / 60, 0, 0, k);
      const [left, , center, , right] = motion.cards;
      // 碰撞按邻居顺序逐对解算，允许不足一个像素的瞬时差异。
      assert.ok(Math.abs(center.x) < 1 && Math.abs(left.x + right.x) < 1);
      lag = Math.max(lag, Math.sign(start - 1) * right.x);
      strain = Math.max(strain, Math.abs(right.stretch));
      for (let i = 1; i < points.length; i++)
        assert.ok(bounds(motion.cards[i], 250, motion.pulse).left > bounds(motion.cards[i - 1], 250, motion.pulse).right);
    }
    // 保留错峰和轻微拉伸，最远的卡片也不应触及 0.44 倍边长的硬限位。
    assert.ok(lag > 10 && lag < 80);
    assert.ok(strain > 0.0008 && strain < 0.025);
    assert.equal(active, false);
    for (const { x, y, vx, vy, stretch, shear } of motion.cards)
      assert.deepEqual([x, y, vx, vy, stretch, shear], [0, 0, 0, 0, 0, 0]);
  }
});

test("按钮缩放时中心卡片收放回弹，外围跟随，停稳后不残留形变", () => {
  for (const delta of [-0.2, 0.2]) {
    const motion = createDragMotion(row, 250, 0, 0);
    motion.grab(row[0], straight);
    let compression = 0, rebound = 0, lag = 0, moving = true;
    for (let frame = 1; frame <= 90 && moving; frame++) {
      const t = Math.min(1, frame / (60 * 0.24));
      const scale = 1 + delta * (1 - (1 - t) ** 4);
      moving = motion.step(1 / 60, 0, 0, scale);
      const pulse = Math.sign(delta) * motion.pulse;
      compression = Math.max(compression, -pulse);
      rebound = Math.max(rebound, pulse);
      lag = Math.max(lag, Math.abs(motion.cards.at(-1).x));
    }
    assert.ok(compression > 0.005 && rebound > 0.0002 && lag > 1);
    assert.equal(moving, false);
    assert.equal(motion.pulse, 0);
    for (const { x, y, stretch, shear } of motion.cards)
      assert.deepEqual([x, y, stretch, shear], [0, 0, 0, 0]);
  }
});

test("大幅缩放回正时外圈卡片平滑减速，不会突然追上镜头", () => {
  for (const count of [10, 100]) {
    const { points, size } = projectLayout(count, 1440, 732, { top: 0, bottom: 0 });
    for (const scale of [0.6, 2.2]) {
      const motion = createDragMotion(points, size, 0, 0, scale);
      motion.grab({ x: 0, y: 0 }, () => 0.82);
      const last = points.map(({ x, y }) => ({ x: x * scale, y: y * scale, vx: 0, vy: 0 }));
      let active = true;
      for (let frame = 1; active && frame <= 90; frame++) {
        const t = Math.min(1, frame / (60 * 0.46));
        const k = 1 + (scale - 1) * (1 + Math.cos(t * Math.PI)) / 2;
        active = motion.step(1 / 60, 0, 0, k);
        motion.cards.forEach((card, index) => {
          const prev = last[index];
          const x = (card.origin.x + card.x) * k;
          const y = (card.origin.y + card.y) * k;
          const vx = x - prev.x, vy = y - prev.y;
          const change = Math.hypot(vx - prev.vx, vy - prev.vy);
          assert.ok(change < 18, `第 ${frame} 帧卡片 ${index} 的帧间位移突变 ${change}px`);
          last[index] = { x, y, vx, vy };
        });
      }
      assert.equal(active, false);
    }
  }
});

test("放大后单帧快速拖到边界，卡片有缓冲且保持可见", () => {
  const width = 1280, height = 536, scale = 2.2;
  const layout = projectLayout(1, width, height, { top: 0, bottom: 0 });
  const { x, y } = limitProjectPan(5000, 0, scale, width, height, layout);
  const motion = createDragMotion(layout.points, layout.size, (x - 900) / scale, y / scale);
  motion.grab(layout.points[0], straight);
  let peak = 0;
  for (let i = 0; i < 240; i++) {
    if (!motion.step(1 / 120, x / scale, y / scale)) break;
    const shift = limitProjectPan(0, 0, scale, width, height, layout, { offsets: motion.cards });
    const box = bounds(motion.cards[0], layout.size);
    const left = (width / 2 + box.left) * scale + shift.x;
    assert.ok(left < width - 40);
    peak = Math.max(peak, motion.cards[0].x * scale + shift.x - x);
  }
  assert.ok(peak > 10 && peak < 30);
  assert.equal(motion.step(1 / 120, x / scale, y / scale), false);
});

test("同距离卡片的轨迹各有弧度，侧偏只在抓取时抽取，静止后不漂移", () => {
  const motion = createDragMotion([{ x: 0, y: -270 }, { x: 0, y: 270 }], 250, 0, 0);
  const values = [0.2, 0, 0.8, 1];
  motion.grab({ x: 0, y: 0 }, () => values.shift());
  const [a, b] = motion.cards;
  for (let i = 1; i <= 16; i++) motion.step(1 / 60, 12 * i, 0);
  assert.ok(a.y < -2 && b.y > 2 && a.x < b.x);
  let samples = 0;
  motion.grab({ x: 0, y: 0 }, () => { samples++; return 0.8; });
  const onGrab = samples;
  assert.ok(onGrab > 0);
  for (let i = 0; i < 100; i++) motion.step(1 / 60, 192, 0);
  assert.equal(motion.step(1 / 60, 192, 0), false);
  assert.equal(samples, onGrab);
  for (const card of motion.cards) assert.ok(Math.hypot(card.x - 192, card.y) < 0.05);
});

test("单卡沿水平、竖直和对角线拉伸，停下后恢复方形", () => {
  for (const [dx, dy] of [[1, 0], [0, 1], [1, 1], [-1, 1]]) {
    const motion = createDragMotion([row[0]], 250, 0, 0);
    motion.grab(row[0], straight);
    const [card] = motion.cards;
    for (let i = 1; i <= 15; i++) motion.step(1 / 60, dx * i * 12, dy * i * 12);
    if (dx && dy) {
      assert.ok(card.shear * dx * dy > 0.015);
      assert.equal(card.stretch, 0);
    } else {
      assert.ok(card.stretch * (dx - dy) > 0.015);
      assert.equal(card.shear, 0);
    }
    assert.ok(Math.hypot(card.stretch, card.shear) < 0.024);
    for (let i = 0; i < 75; i++) {
      if (!motion.step(1 / 60, dx * 180, dy * 180)) break;
    }
    assert.ok(Math.abs(card.stretch) + Math.abs(card.shear) < 0.0002);
  }
});

test("高速急停时前后两张卡片受撞压缩再回弹，低速拖动保持间距", () => {
  for (const hz of [30, 60, 120]) {
    for (const speed of [180, 1440]) {
      const motion = createDragMotion(row, 250, 0, 0);
      motion.grab(row[0], straight);
      const end = speed / 3;
      for (let frame = 1; frame <= hz / 3; frame++) motion.step(1 / hz, speed * frame / hz, 0);
      const [front, behind] = motion.cards;
      let gap = Infinity, recoil = 0, active = true;
      let compression = 0;
      for (let frame = 0; active && frame < hz * 2; frame++) {
        active = motion.step(1 / hz, end, 0);
        gap = Math.min(gap, bounds(front, 250).left - bounds(behind, 250).right);
        compression = Math.max(compression, Math.min(-front.stretch, -behind.stretch));
        recoil = Math.max(recoil, front.x - end);
      }
      assert.ok(gap > 7);
      assert.ok(speed > 1000 ? gap < 10 && recoil > 0.3 : gap > 15 && recoil < 0.3);
      assert.ok(speed > 1000 ? compression > 0.008 && compression < 0.02 : compression < 0.005);
      assert.equal(active, false);
      assert.ok(motion.cards.every((card) =>
        Math.abs(card.x - end) < 0.05 && card.y === 0 && Math.abs(card.stretch) < 0.0002));
    }
  }
});

test("沿直线持续推动一排卡片，稳定接触后不再逐帧反复弹开", () => {
  const points = Array.from({ length: 6 }, (_, i) => ({ x: 270 * i, y: 0 }));
  for (const hz of [60, 120]) {
    for (const speed of [540, 1440, 2600, 4000]) {
      const motion = createDragMotion(points, 250, 0, 0);
      motion.grab(points[0], straight);
      let deviation = 0, last = 0;
      for (let i = 1; i <= hz; i++) {
        // 模拟浏览器时间戳取整，连续两帧的时长可能相差 0.1ms。
        const time = Math.round(10000 * i / hz) / 10000;
        const dt = time - last;
        last = time;
        const before = motion.cards.map((card) => card.x);
        motion.step(dt, speed * time, 0);
        if (i <= hz / 2) continue;
        motion.cards.forEach((card, j) => {
          deviation = Math.max(deviation, Math.abs(card.x - before[j] - speed * dt));
        });
      }
      assert.ok(deviation < 0.5, `${speed}px/s、${hz}Hz 时单帧偏差 ${deviation}px`);
    }
  }
});

test("沿对角线撞到相邻圆角时，冲量和压缩沿撞击方向传递", () => {
  for (const sign of [-1, 1]) {
    const points = [{ x: 0, y: 0 }, { x: 270, y: sign * 270 }];
    const motion = createDragMotion(points, 250, 0, 0);
    motion.grab(points[0], straight);
    const [a, b] = motion.cards;
    let compressed = false;
    for (let i = 1; i <= 85; i++) {
      const x = Math.min(i, 18) * 14;
      motion.step(1 / 60, x, sign * x);
      assert.ok(bounds(b, 250).left > bounds(a, 250).right);
      for (const card of motion.cards) {
        assert.ok(Math.abs(card.x - sign * card.y) < 0.01);
        assert.ok(Math.abs(card.stretch) < 0.0001);
      }
      if (sign * a.shear < -0.01 && sign * b.shear < -0.01) compressed = true;
    }
    assert.ok(compressed);
    assert.equal(motion.step(1 / 60, 252, sign * 252), false);
  }
});

test("狭长画布上多排卡片连续挤压仍有间隔，停稳后没有残余形变", () => {
  const { points, size } = projectLayout(36, 550, 1800, { top: 0, bottom: 0 });
  const motion = createDragMotion(points, size, 0, 0);
  motion.grab(points[0], () => 0.25);
  const intervals = [1 / 60, 1 / 120, 0.095, 1 / 144, 1 / 60, 1 / 90, 1 / 30];
  for (let i = 0; i < 60; i++) {
    motion.step(intervals[i % intervals.length], 0, 1000 * Math.sin(i * 0.6));
    const boxes = motion.cards.map((card) => bounds(card, size));
    for (let j = 3; j < boxes.length; j++) assert.ok(boxes[j].top - boxes[j - 3].bottom >= 2);
  }
  for (let i = 0; i < 120; i++) {
    if (!motion.step(1 / 60, 0, 0)) break;
  }
  assert.equal(motion.step(1 / 60, 0, 0), false);
  for (const { x, y, vx, vy, stretch, shear } of motion.cards)
    assert.deepEqual([x, y, vx, vy, stretch, shear], [0, 0, 0, 0, 0, 0]);
});

test("错列与外围卡片连续反向斜拖不重叠，掉帧后仍能停止", () => {
  for (const [count, width, height] of [[10, 390, 548], [10, 1460, 680], [48, 1280, 600]]) {
    const { points, size } = projectLayout(count, width, height, { top: 0, bottom: 0 });
    const motion = createDragMotion(points, size, 0, 0);
    motion.grab(points[0], () => 0.95);
    for (let i = 0; i < 90; i++) {
      motion.step([1 / 120, 1 / 30, 1 / 60, 0.2][i % 4], Math.sin(i * 0.75) * 390, Math.sin(i * 0.5) * 250);
      const boxes = motion.cards.map((card) => bounds(card, size));
      for (const [index, a] of boxes.entries()) {
        assert.ok(Math.max(a.right - a.left, a.bottom - a.top) <= size * 1.043 + 1e-6);
        for (const b of boxes.slice(index + 1)) {
          assert.ok(a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top);
        }
      }
    }
    for (let frame = 0; frame < 120; frame++) motion.step(1 / 60, 0, 0);
    assert.equal(motion.step(1 / 60, 0, 0), false);
  }
});
