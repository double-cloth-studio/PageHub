import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { createDragMotion } = await loadModule("../src/features/projects/drag-motion.ts");
const { projectLayout } = await loadModule("../src/features/projects/project-layout.ts");
const row = [0, 1, 2, 3].map((i) => ({ x: -270 * i, y: 0 }));

test("拖动从抓取点向外传递，重新抓取时保留位置和惯性", () => {
  const motion = createDragMotion(row, 250, 30, -20);
  motion.grab(row[0]);
  motion.step(1 / 60, 45, -20);
  const [near, next, , far] = motion.cards;
  assert.ok(near.x > 30);
  assert.equal(next.x, 30);
  assert.equal(far.x, 30);
  motion.step(1 / 30, 80, -20);
  assert.ok(near.x > next.x && next.x > far.x);
  assert.equal(far.x, 30);
  const positions = () => motion.cards.map(({ x, y, vx, vy }) => [x, y, vx, vy]);
  const before = positions();
  motion.grab(row[3]);
  assert.deepEqual(positions(), before);
  motion.step(1 / 60, 80, -35);
  assert.ok(far.y < -20);
  assert.equal(near.y, -20);
});

test("高速急停时后排追上并传递冲量，低速拖动保持间距", () => {
  for (const hz of [30, 60, 120]) {
    for (const speed of [180, 1440]) {
      const motion = createDragMotion(row, 250, 0, 0);
      motion.grab(row[0]);
      const end = speed / 3;
      for (let frame = 1; frame <= hz / 3; frame++) motion.step(1 / hz, speed * frame / hz, 0);
      const [front, behind] = motion.cards;
      let gap = Infinity, recoil = 0, active = true;
      for (let frame = 0; active && frame < hz * 2; frame++) {
        active = motion.step(1 / hz, end, 0);
        gap = Math.min(gap, 20 + front.x - behind.x);
        recoil = Math.max(recoil, front.x - end);
      }
      assert.ok(gap > 7);
      assert.ok(speed > 1000 ? gap < 10 && recoil > 0.3 : gap > 15 && recoil < 0.3);
      assert.equal(active, false);
      assert.ok(motion.cards.every((card) => Math.abs(card.x - end) < 0.05 && card.y === 0));
    }
  }
});

test("错列与外围卡片连续反向斜拖不重叠，掉帧后仍能停止", () => {
  for (const [count, width, height] of [[10, 390, 548], [10, 1460, 680], [48, 1280, 600]]) {
    const { points, size } = projectLayout(count, width, height, { top: 0, bottom: 0 });
    const motion = createDragMotion(points, size, 0, 0);
    motion.grab(points[0]);
    for (let i = 0; i < 90; i++) {
      motion.step([1 / 120, 1 / 30, 1 / 60, 0.2][i % 4], Math.sin(i * 0.75) * 390, Math.sin(i * 0.5) * 250);
      for (const [index, a] of motion.cards.entries()) {
        for (const b of motion.cards.slice(index + 1)) {
          const dx = a.x + a.origin.x - b.x - b.origin.x;
          const dy = a.y + a.origin.y - b.y - b.origin.y;
          assert.ok(Math.max(Math.abs(dx), Math.abs(dy)) >= size);
        }
      }
    }
    for (let frame = 0; frame < 120; frame++) motion.step(1 / 60, 0, 0);
    assert.equal(motion.step(1 / 60, 0, 0), false);
  }
});
