import test from "node:test";
import assert from "node:assert/strict";
import { loadModule } from "./load-module.mjs";

const { SnakeEngine, hamiltonian, automaticSpeed } = await loadModule(
  "../src/features/snake/engine.ts",
);
const { createStepClock } = await loadModule("../src/features/snake/clock.ts");
const {
  crashDuration, crashWave, drawCrash, drawFace, drawHeadPixels, drawPixelHeart, exitDuration,
  exitScale, heartFlight, heartOrigin, impactHead, rippleDuration, rippleOpacity, scaledTile,
  slideOrigin, spawnTiming, spawnWave, wave,
} = await loadModule("../src/features/snake/effects.ts");
const { createSlideClock, grayLevel, tileShade } = await loadModule("../src/features/snake/background.ts");
const { limitProjectPan, projectLayout } = await loadModule(
  "../src/features/projects/project-layout.ts",
);
const { searchProjects } = await loadModule(
  "../src/features/projects/project-search.ts",
);

test("不同刷新率和掉帧下按截止时间走格，长时间停顿后不连续补步", () => {
  for (const hz of [15, 30, 60, 120, 144, 240]) {
    const clock = createStepClock();
    clock.setSpeed(automaticSpeed, 0);
    let steps = 0;
    for (let frame = 0; frame <= hz * 3; frame++) {
      if (clock.tick(frame * 1000 / hz)) steps++;
    }
    assert.equal(steps, 24);
    assert.equal(clock.tick(8_000), true);
    assert.equal(clock.tick(8_016), false);
    assert.equal(clock.tick(8_125), true);
    assert.equal(clock.tick(8_365), true);
    assert.equal(clock.tick(8_381), false);
    assert.equal(clock.tick(8_428), true);
  }
});

test("接管不重排步进，调速、暂停和恢复按剩余比例续走，重开等待展开完成", () => {
  const clock = createStepClock();
  clock.setSpeed(8, 0);
  assert.equal(clock.setSpeed(8, 50), false);
  assert.equal(clock.tick(125), true);
  clock.setSpeed(10, 175);
  clock.setSpeed(0, 215);
  assert.equal(clock.running, false);
  assert.equal(clock.tick(5000), false);
  clock.setSpeed(5, 5000);
  assert.equal(clock.tick(5039), false);
  assert.equal(clock.tick(5040), true);
  clock.setSpeed(0, 5200);
  clock.reset();
  clock.setSpeed(8, 6000);
  assert.equal(clock.tick(6124), false);
  assert.equal(clock.tick(6125, 6580), false);
  assert.equal(clock.tick(6579, 6580), false);
  assert.equal(clock.tick(6580, 6580), true);
  assert.equal(clock.tick(6705), true);
});

test("每次进食重新计时，累计运行超过 90 秒仍等到第 5 次进食才切图", () => {
  const clock = createSlideClock();
  assert.equal(clock.bites, 0);
  assert.equal(clock.tick(0, false), undefined);
  assert.equal(clock.tick(89_000, true), undefined);
  assert.equal(clock.bites, 1);
  assert.equal(clock.tick(90_000, false), undefined);
  assert.equal(clock.tick(178_000, true), undefined);
  assert.equal(clock.tick(200_000, true), undefined);
  assert.equal(clock.tick(220_000, true), undefined);
  assert.equal(clock.tick(267_999, false), undefined);
  assert.equal(clock.bites, 4);
  assert.equal(clock.tick(268_000, true), "bite");
  assert.equal(clock.bites, 0);
  assert.equal(clock.tick(268_125, false), undefined);
  assert.equal(clock.tick(357_999, false), undefined);
  assert.equal(clock.tick(358_000, false), "timer");
});

test("暂停不计时，连续超时换图保留爱心，集满后清空再积累", () => {
  const clock = createSlideClock();
  assert.equal(clock.tick(0, false), undefined);
  assert.equal(clock.tick(90_000, false), "timer");
  assert.equal(clock.tick(95_000, true), undefined);
  assert.equal(clock.tick(100_000, true), undefined);
  assert.equal(clock.tick(110_000, false), undefined);
  clock.pause();
  assert.equal(clock.tick(210_000, false), undefined);
  assert.equal(clock.tick(289_999, false), undefined);
  assert.equal(clock.tick(290_000, false), "timer");
  assert.equal(clock.bites, 2);
  assert.equal(clock.tick(379_999, false), undefined);
  assert.equal(clock.tick(380_000, false), "timer");
  assert.equal(clock.bites, 2);
  assert.equal(clock.tick(381_000, true), undefined);
  assert.equal(clock.bites, 3);
  assert.equal(clock.tick(382_000, true), undefined);
  assert.equal(clock.bites, 4);
  assert.equal(clock.tick(383_000, true), "bite");
  assert.equal(clock.bites, 0);
  assert.equal(clock.tick(384_000, true), undefined);
  assert.equal(clock.bites, 1);
});

test("与超时同一步进食时优先计入进食，不额外切图", () => {
  const clock = createSlideClock();
  assert.equal(clock.tick(0, false), undefined);
  assert.equal(clock.tick(90_000, true), undefined);
  assert.equal(clock.tick(180_000, true), undefined);
  assert.equal(clock.tick(270_000, true), undefined);
  assert.equal(clock.tick(360_000, true), undefined);
  assert.equal(clock.tick(450_000, true), "bite");
  assert.equal(clock.tick(450_125, true), undefined);
});

test("切图波纹从被吃掉的食物中心扩散，未进食时从画面中心扩散", () => {
  assert.equal(slideOrigin({ x: 0, y: 42.5, width: 21, height: 20 }), "10.5px 52.5px");
  assert.equal(slideOrigin(null), "50% 50%");
});

test("爱心从食物中心飞出，手动接管后跟随棋盘缩放和平移", () => {
  const tile = { x: 120, y: 60, width: 20, height: 18 };
  const board = { x: 0, y: 0, width: 800, height: 480 };
  assert.deepEqual(heartOrigin(tile, board, 800, 480), { x: 130, y: 69, size: 18 });
  const scaled = { x: 100, y: 72, width: 600, height: 360 };
  assert.deepEqual(heartOrigin(tile, scaled, 800, 480), { x: 197.5, y: 123.75, size: 13.5 });
});

test("爱心沿不同长度和方向的弧线匀速移动，每段等时路程相同且不越过落点", () => {
  for (const [x, y] of [[0, 0], [0, 150], [-90, 0], [480, 480], [-800, 40], [10, -720]]) {
    const { length, easeX, easeY } = heartFlight(x, y);
    const step = length / 100;
    let px = 0, py = 0;
    for (let i = 1; i <= 100; i++) {
      const tx = easeX(i / 100), ty = easeY(i / 100);
      assert.ok(tx >= px && ty >= py);
      assert.ok(Math.abs(Math.hypot((tx - px) * x, (ty - py) * y) - step) < 0.001);
      px = tx;
      py = ty;
    }
    assert.ok(Math.abs(px - 1) < 1e-9 && Math.abs(py - 1) < 1e-9);
  }
});

test("爱心按弧长决定飞行时间，短途减速、长途提速，直线也受上下限约束", () => {
  for (const [x, y] of [[0, 0], [45, 0], [0, -300], [40, 80]]) {
    assert.equal(heartFlight(x, y).duration, 0.24);
  }
  for (const [x, y] of [[0, 480], [-960, 0], [360, -240], [-720, 480]]) {
    const { length, duration } = heartFlight(x, y);
    assert.ok(Math.abs(length / duration - 1280) < 1e-9);
  }
  assert.ok(heartFlight(360, 240).length > Math.hypot(360, 240));
  for (const [x, y] of [[1200, 0], [0, -1600], [1024, 768]]) {
    assert.equal(heartFlight(x, y).duration, 0.9);
  }
});

test("撞击沿像素折线裂开，左右半颗拼回完整爱心且只保留一处高光", () => {
  function pixels(half) {
    const result = new Map();
    const ctx = {
      fillRect(x, y) { result.set(y * 7 + x, this.fillStyle); },
    };
    drawPixelHeart(ctx, (name) => name, half);
    return result;
  }
  const full = pixels();
  const left = pixels("left");
  const right = pixels("right");
  assert.equal(full.size, 27);
  assert.equal(left.size + right.size, full.size);
  assert.deepEqual(new Map([...left, ...right]), full);
  assert.equal(left.get(8), "manual-head");
  assert.equal([...full.values()].filter((color) => color === "manual-head").length, 1);
  assert.ok(right.has(10) && left.has(17) && right.has(24));
});

test("背景按亮度换算，透明区域保留原色，资料区收窄色差", () => {
  const pixels = new Uint8ClampedArray([255,0,0,255, 0,255,0,255, 0,0,255,255, 255,255,255,0]);
  assert.deepEqual([0,4,8,12].map(i => grayLevel(pixels,i)), [54,182,18,96]);
  for (const distance of [0,0.5,1,2]) {
    const base = tileShade(distance);
    assert.equal(tileShade(distance,96),base);
    assert.ok(tileShade(distance,0) > base && base > tileShade(distance,255));
  }
  const range = distance => tileShade(distance,0) - tileShade(distance,255);
  assert.ok(range(0) < range(1));
});

test("资料区阴影从中心向外逐渐淡出，暗部不泛白，边缘平滑融入原图", () => {
  for (const level of [0, 48, 96, 180, 255]) {
    const original = tileShade(null, level);
    let previous = tileShade(0, level);
    for (let step = 1; step <= 20; step++) {
      const shade = tileShade(step / 20, level);
      assert.ok(shade <= previous && shade >= original);
      previous = shade;
    }
    assert.equal(tileShade(0.9, level), original);
  }
});

test("手动游戏取消资料区压暗，保留图片本身的明暗", () => {
  for (const level of [0, 96, 180, 255]) {
    assert.equal(tileShade(null, level), tileShade(1, level));
  }
  assert.ok(tileShade(null, 0) > tileShade(null, 255));
  assert.equal(tileShade(null), 0);
  assert.ok(tileShade(0) > tileShade(null));
});

test("闭合回路覆盖偶数列棋盘，每一步均相邻", () => {
  for (const [columns, rows] of [
    [4, 4],
    [6, 7],
    [40, 25],
    [64, 33],
  ]) {
    const route = hamiltonian(columns, rows);
    assert.equal(route.length, columns * rows);
    assert.equal(
      new Set(route.map((cell) => `${cell.x},${cell.y}`)).size,
      route.length,
    );
    route.forEach((cell, index) => {
      const next = route[(index + 1) % route.length];
      assert.equal(Math.abs(cell.x - next.x) + Math.abs(cell.y - next.y), 1);
    });
  }
});
test("开局和重开随机选择长度与位置，蛇身连续，首步安全", () => {
  for (const [columns, rows] of [[4, 4], [20, 42], [58, 37], [94, 16]]) {
    let seed = 131;
    const random = () => ((seed = (seed * 16807) % 2147483647) - 1) / 2147483646;
    const engine = new SnakeEngine(columns, rows, random);
    for (const mode of ["auto", "manual"]) {
      const lengths = new Set();
      const heads = new Set();
      for (let i = 0; i < 80; i++) {
        engine.reset(mode);
        const { cells, food, initialLength } = engine;
        lengths.add(cells.length);
        heads.add(JSON.stringify(cells[0]));
        assert.equal(cells.length, initialLength);
        assert.ok(cells.length >= 3 && cells.length < engine.route.length);
        assert.equal(new Set(cells.map(({ x, y }) => y * columns + x)).size, cells.length);
        assert.ok(food);
        for (const [index, { x, y }] of cells.entries()) {
          assert.ok(x >= 0 && x < columns && y >= 0 && y < rows);
          assert.ok(x !== food.x || y !== food.y);
          if (index) {
            const prev = cells[index - 1];
            assert.equal(Math.abs(prev.x - x) + Math.abs(prev.y - y), 1);
          }
        }
        engine.tick();
        assert.equal(engine.mode, mode);
      }
      assert.ok(lengths.size > 1, mode + " 长度未变化");
      assert.ok(heads.size > 1, mode + " 位置未变化");
    }
  }
});
test("不同尺寸的自动蛇每次进食增长一节，普通移动保持长度", () => {
  for (const [columns, rows] of [[4, 4], [4, 7], [10, 8], [40, 25]]) {
    for (let seed = 1; seed <= 6; seed++) {
      let value = seed;
      const random = () => ((value = (value * 16807) % 2147483647) - 1) / 2147483646;
      const engine = new SnakeEngine(columns, rows, random);
      for (let tick = 0; tick < 2000 && engine.mode === "auto"; tick++) {
        const { score, food } = engine;
        engine.tick();
        assert.equal(engine.score, score + Number(engine.mode !== "dead" &&
          engine.cells[0].x === food.x && engine.cells[0].y === food.y));
        assert.equal(engine.cells.length, engine.initialLength + engine.score);
        const occupied = new Set(engine.cells.map(({ x, y }) => y * columns + x));
        assert.equal(occupied.size, engine.cells.length);
        if (engine.food) assert.ok(!occupied.has(engine.food.y * columns + engine.food.x));
        else assert.equal(engine.mode, "won");
      }
      assert.ok(engine.score > 0);
      if (columns <= 10) {
        assert.ok(["won", "dead"].includes(engine.mode), "接近满盘时不应一直沿尾部循环");
        assert.ok(engine.cells.length >= engine.route.length - 1);
      }
    }
  }
});

test("自动蛇吃到最后一格无需退路，通关后停留一秒再随机开局", () => {
  const engine = new SnakeEngine(4, 4, () => 0.5);
  const path = Array.from({ length: 16 }, (_, i) => {
    const y = Math.floor(i / 4);
    return { x: y % 2 ? 3 - i % 4 : i % 4, y };
  });
  engine.cells = path.slice(1);
  engine.food = path[0];
  engine.tick();
  assert.equal(engine.mode, "won");
  assert.equal(engine.isAutomatic, true);
  assert.equal(engine.food, null);
  assert.equal(engine.score, 1);
  for (let i = 1; i < automaticSpeed; i++) engine.tick();
  assert.deepEqual(engine.cells, path);
  assert.equal(engine.mode, "won");
  engine.tick();
  assert.equal(engine.mode, "auto");
  assert.equal(engine.score, 0);
  assert.equal(engine.cells.length, engine.initialLength);
  assert.ok(engine.food);
});

test("近处目标沿安全方向直行再转弯，选路不随随机值改变", () => {
  const starts = [0, 0.9].map((roll) => {
    const engine = new SnakeEngine(8, 8, () => roll);
    engine.cells = [{ x: 4, y: 0 }, { x: 3, y: 0 }, { x: 2, y: 0 }];
    engine.direction = "right";
    engine.food = { x: 6, y: 2 };
    engine.tick();
    const first = engine.cells[0];
    for (let i = 0; i < 3; i++) engine.tick();
    assert.equal(engine.mode, "auto");
    assert.equal(engine.score, 1);
    assert.deepEqual(engine.cells[0], { x: 6, y: 2 });
    return first;
  });
  assert.deepEqual(starts, [{ x: 5, y: 0 }, { x: 5, y: 0 }]);
});

// 按实际步进记录每段直线，包含接续缓存路线和进食的最后一步。
function followFood(engine, extraSteps = 0) {
  const { food, score } = engine;
  const head = engine.cells[0];
  const distance = Math.abs(head.x - food.x) + Math.abs(head.y - food.y);
  const path = [];
  const runs = [];
  while (engine.score === score && path.length < distance + extraSteps) {
    engine.tick();
    assert.equal(engine.mode, "auto");
    path.push(engine.cells[0]);
    if (runs.at(-1)?.direction === engine.direction) runs.at(-1).length++;
    else runs.push({ direction: engine.direction, length: 1 });
  }
  assert.equal(engine.score, score + 1);
  assert.deepEqual(path.at(-1), food);
  return { path, runs };
}

test("同排或同列能安全进食时始终直达，穿过文字和刚转弯也不绕行", () => {
  for (const score of [0, 1, 2, 3, 7]) {
    for (const [x, y, dx, dy, direction] of [
      [7, 17, 1, 0, "right"], [49, 17, -1, 0, "left"],
      [29, 32, 0, -1, "up"], [29, 3, 0, 1, "down"],
    ]) {
      const engine = new SnakeEngine(58, 36, () => 0.5);
      engine.cells = dy
        ? [{ x, y }, { x, y: y - dy }, { x, y: y - 2 * dy }]
        : [{ x, y }, { x, y: y + 1 }, { x: x - 1, y: y + 1 }];
      engine.direction = dy ? direction : "up";
      engine.score = score;
      engine.food = { x: x + 28 * dx, y: y + 28 * dy };
      assert.deepEqual(followFood(engine).runs, [{ direction, length: 28 }]);
    }
  }
});

test("开阔的斜向路线按轮次走出规律折线和阶梯，不为造型增加步数", () => {
  const shapes = [];
  for (const score of [0, 2, 7]) {
    const tracks = [0, 0.9].map((roll) => {
      const engine = new SnakeEngine(58, 36, () => roll);
      engine.cells = Array.from({ length: 7 }, (_, i) => ({ x: 7 - i, y: 8 }));
      engine.direction = "right";
      engine.score = score;
      engine.food = { x: 39, y: 20 };
      return followFood(engine);
    });
    assert.deepEqual(tracks[0], tracks[1]);
    const { path, runs } = tracks[0];
    assert.equal(path.length, 44);
    assert.ok(runs.every(({ length }) => length >= 2));
    const spans = runs.filter((run) => run.direction === "right").map((run) => run.length);
    assert.ok(Math.max(...spans) - Math.min(...spans) <= 1);
    shapes.push(runs.filter((run) => run.direction === "down").map((run) => run.length));
  }
  assert.deepEqual(shapes, [[4, 8], [3, 3, 3, 3], [8, 4]]);
});

test("竖屏斜向进食时沿均匀阶梯前进，中间的文字区仍然可达", () => {
  const engine = new SnakeEngine(20, 44, () => 0);
  engine.cells = [{ x: 3, y: 39 }, { x: 3, y: 40 }, { x: 3, y: 41 }];
  engine.direction = "up";
  engine.food = { x: 15, y: 19 };
  const { runs } = followFood(engine);
  assert.equal(runs.length, 9);
  runs.forEach(({ direction, length }, i) => {
    assert.equal(direction, i % 2 ? "right" : "up");
    assert.equal(length, i % 2 ? 3 : 4);
  });
});

test("直线上抵达时刚好腾空的尾格可以通过，蛇身仍挡路时才绕行", () => {
  for (const tailX of [22, 30]) {
    const engine = new SnakeEngine(58, 36, () => 0.5);
    engine.cells = [
      { x: 7, y: 8 }, { x: 6, y: 8 },
      ...[8, 9, 10, 11].map((y) => ({ x: 5, y })),
      ...Array.from({ length: 11 }, (_, i) => ({ x: 5 + i, y: 12 })),
      ...[11, 10, 9].map((y) => ({ x: 15, y })),
      ...Array.from({ length: tailX - 14 }, (_, i) => ({ x: 15 + i, y: 8 })),
    ];
    engine.direction = "right";
    engine.food = { x: 39, y: 8 };
    const { path } = followFood(engine, 2);
    assert.equal(path.length, tailX === 22 ? 32 : 34);
    assert.equal(path.some(({ x, y }) => x === 15 && y === 8), tailX === 22);
  }
});

test("绕行途中与食物对齐，蛇尾来得及让路时立即改走直线", () => {
  const engine = new SnakeEngine(16, 10, () => 0.5);
  engine.cells = [
    { x: 3, y: 3 }, { x: 3, y: 4 },
    ...[3, 4, 5, 6, 7].map((x) => ({ x, y: 5 })),
    { x: 7, y: 4 }, { x: 7, y: 3 },
    ...[7, 8, 9].map((x) => ({ x, y: 2 })),
  ];
  engine.direction = "up";
  engine.food = { x: 12, y: 2 };
  assert.deepEqual(followFood(engine).runs, [
    { direction: "up", length: 1 },
    { direction: "right", length: 9 },
  ]);
});

test("刚转弯时优先续走，造型途中重新投喂相邻格仍立即响应", () => {
  const engine = new SnakeEngine(58, 36, () => 0);
  engine.cells = [{ x: 7, y: 8 }, { x: 7, y: 9 }, { x: 6, y: 9 }];
  engine.direction = "up";
  engine.food = { x: 39, y: 2 };
  engine.tick();
  assert.deepEqual(engine.cells[0], { x: 7, y: 7 });
  const target = { x: 8, y: 7 };
  engine.interact(target);
  engine.tick();
  assert.deepEqual(engine.cells[0], target);
  assert.equal(engine.score, 1);
});

test("同一阶梯只在部分行程优先避开文字，路程和转弯次数不变", () => {
  const [clear, crossing] = [3, 7].map((score) => {
    const engine = new SnakeEngine(58, 36, () => 0.5);
    engine.cells = [{ x: 5, y: 24 }, { x: 4, y: 24 }, { x: 3, y: 24 }];
    engine.direction = "right";
    engine.food = { x: 56, y: 15 };
    engine.score = score;
    return followFood(engine);
  });
  const onText = ({ x, y }) => x >= 19 && x <= 38 && y >= 14 && y <= 20;
  assert.equal(clear.path.some(onText), false);
  assert.equal(crossing.path.some(onText), true);
  assert.equal(clear.path.length, crossing.path.length);
  assert.equal(clear.runs.length, crossing.runs.length);
});
test("食物被围住时先绕行，避免进食后被困或只追着尾巴转圈", () => {
  const engine = new SnakeEngine(4, 7, () => 0.5);
  engine.cells = [
    { x: 1, y: 3 }, { x: 2, y: 3 }, { x: 2, y: 2 }, { x: 2, y: 1 },
    { x: 1, y: 1 }, { x: 0, y: 1 }, { x: 0, y: 2 }, { x: 0, y: 3 },
  ];
  engine.food = { x: 1, y: 2 };
  engine.tick();
  assert.equal(engine.score, 0);
  for (let i = 0; i < 28 && !engine.score; i++) engine.tick();
  assert.equal(engine.mode, "auto");
  assert.equal(engine.score, 1);
});
test("缩窗时保留原有的边缘通道，不把蛇头挤进死角", () => {
  const engine = new SnakeEngine(12, 10, () => 0);
  engine.cells = [
    { x: 5, y: 8 }, { x: 5, y: 7 }, { x: 6, y: 7 }, { x: 6, y: 8 },
    { x: 6, y: 9 }, { x: 7, y: 9 }, { x: 8, y: 9 }, { x: 9, y: 9 },
  ];
  engine.food = { x: 10, y: 3 };
  engine.resize(6, 8);
  assert.ok(engine.cells[0].x > 0);
  assert.ok(engine.food.x < engine.columns - 1);
  for (let step = 0; step < 30; step++) {
    engine.tick();
    assert.equal(engine.mode, "auto");
  }
});
test("蛇身横断棋盘时优先走向较大的空区", () => {
  const engine = new SnakeEngine(8, 8, () => 0);
  engine.cells = [
    { x: 3, y: 0 },
    ...[3, 2, 1, 0].map((x) => ({ x, y: 1 })),
    ...Array.from({ length: 8 }, (_, x) => ({ x, y: 2 })),
    ...[7, 6, 5, 4].map((x) => ({ x, y: 3 })),
  ];
  engine.direction = "up";
  engine.food = { x: 2, y: 0 };
  engine.resize(8, 8);
  engine.tick();
  assert.deepEqual(engine.cells[0], { x: 4, y: 0 });
  for (let i = 0; i < 10; i++) {
    engine.tick();
    assert.equal(engine.mode, "auto");
  }
});
test("自动蛇无路可走时保留行进方向并等待重启，手动死亡不重启", () => {
  const engine = new SnakeEngine(8, 8, () => 0);
  engine.cells = [
    { x: 0, y: 0 }, { x: 1, y: 0 }, { x: 1, y: 1 },
    { x: 0, y: 1 }, { x: 0, y: 2 },
  ];
  engine.direction = "left";
  engine.food = { x: 7, y: 7 };
  engine.tick();
  assert.equal(engine.mode, "dead");
  assert.equal(engine.direction, "left");
  assert.equal(engine.isAutomatic, true);
  for (let step = 0; step < automaticSpeed - 1; step++) engine.tick();
  assert.equal(engine.mode, "dead");
  engine.tick();
  assert.equal(engine.mode, "auto");
  assert.equal(engine.cells.length, engine.initialLength);
  assert.equal(engine.score, 0);
  engine.cells = [{ x: 4, y: 0 }, { x: 3, y: 0 }];
  engine.direction = "up";
  engine.manual("up");
  engine.tick();
  for (let step = 0; step < 30; step++) engine.tick();
  assert.equal(engine.mode, "dead");
  assert.equal(engine.isAutomatic, false);
});
test("点击投喂立即改道，摸蛇和无效点击不改变食物、蛇身或得分", () => {
  const engine = new SnakeEngine(12, 10, () => 0.8);
  engine.cells = [{ x: 4, y: 3 }, { x: 3, y: 3 }, { x: 2, y: 3 }];
  engine.direction = "right";
  engine.food = { x: 10, y: 3 };
  engine.tick();
  const before = structuredClone(engine.cells);
  const target = { x: 5, y: 4 };
  assert.equal(engine.interact(target).type, "feed");
  assert.deepEqual(engine.interact(engine.cells[1]), { type: "pet", index: 1 });
  for (const point of [{ x: -1, y: 0 }, { x: 1, y: 10 }, { x: 1.2, y: 2 }])
    assert.equal(engine.interact(point), undefined);
  assert.deepEqual(engine.food, target);
  assert.deepEqual(engine.cells, before);
  assert.equal(engine.score, 0);
  engine.tick();
  assert.deepEqual(engine.cells[0], target);
  assert.equal(engine.score, 1);
  assert.equal(engine.cells.length, before.length + 1);
});
test("手动点击与键盘共用转向限制，暂停和终局忽略点击", () => {
  const engine = new SnakeEngine(12, 10, () => 0.5);
  engine.mode = "manual";
  engine.cells = [{ x: 4, y: 3 }, { x: 3, y: 3 }, { x: 2, y: 3 }];
  engine.direction = "right";
  const food = engine.food;
  engine.interact({ x: 0, y: 3 });
  assert.equal(engine.direction, "right");
  engine.interact({ x: 5, y: 9 });
  engine.turn("left");
  assert.equal(engine.direction, "down");
  engine.tick();
  for (const mode of ["paused", "dead", "won"]) {
    engine.mode = mode;
    engine.interact({ x: 0, y: 4 });
    assert.equal(engine.direction, "down");
    assert.deepEqual(engine.food, food);
  }
});
test("滑动按位移主轴转向，直行不占用转向机会，单步禁止掉头和双转", () => {
  const engine = new SnakeEngine(12, 10, () => 0.5);
  engine.cells = [{ x: 4, y: 5 }, { x: 3, y: 5 }];
  engine.direction = "right";
  engine.manual();
  for (const [dx, dy, direction] of [
    [5, -32, "up"],
    [-24, 3, "left"],
    [-6, 40, "down"],
    [48, -20, "right"],
  ]) {
    engine.turnToward(dx, dy);
    engine.turnToward(dy, dx);
    assert.equal(engine.direction, direction);
    engine.tick();
    engine.turnToward(-dx, -dy);
    assert.equal(engine.direction, direction);
    engine.turnToward(dx, dy);
  }
  for (const mode of ["auto", "paused", "dead", "won"]) {
    engine.mode = mode;
    engine.turnToward(0, 30);
    assert.equal(engine.direction, "right");
  }
});
test("鼠标轨迹比邻格更亮，400 毫秒内消退", () => {
  for (const direct of [true, false]) {
    assert.equal(rippleOpacity(-10, direct), 0);
    assert.equal(rippleOpacity(0, direct), 0);
    assert.ok(rippleOpacity(40, direct) > rippleOpacity(160, direct));
    assert.ok(rippleOpacity(160, direct) > rippleOpacity(300, direct));
    assert.equal(rippleOpacity(rippleDuration, direct), 0);
    assert.equal(rippleOpacity(400, direct), 0);
  }
  assert.ok(rippleOpacity(40, true) > rippleOpacity(40, false));
});
test("进食与摸蛇的反馈随距离衰减，长蛇尾端不再闪烁", () => {
  assert.equal(wave(120, 0), 1);
  assert.equal(wave(120, 10), 0);
  for (let i = 1; i <= 32; i++) {
    const age = 120 + i * 30;
    assert.ok(wave(age, i) < wave(age - 30, i - 1));
    assert.equal(wave(age, i), wave(age, -i));
  }
  assert.ok(wave(720, 20) > 0.1);
  assert.equal(wave(1080, 32), 0);
  assert.equal(wave(840, 319), 0);
});
test("开局先露出蛇头，亮边依次沿蛇身展开，首步前每格恢复原尺寸", () => {
  for (const length of [3, 12, 36]) {
    const { spawnAt, readyAt } = spawnTiming(1000, length);
    assert.equal(spawnAt, 1000);
    assert.ok(readyAt - spawnAt <= 600);
    assert.ok(spawnWave(50, 0, length).scale > 0);
    let previous = -1;
    for (let i = 0; i < length; i++) {
      assert.deepEqual(spawnWave(0, i, length), { scale: 0, opacity: 0, shine: 0 });
      if (i) assert.equal(spawnWave(50, i, length).opacity, 0);
      let first = 0;
      while (first < readyAt - spawnAt && !spawnWave(first, i, length).opacity) first++;
      assert.ok(first > previous);
      previous = first;
      const peak = spawnWave(first + 90, i, length);
      assert.ok(peak.scale > 1 && peak.scale < 1.15 && peak.shine > 0.9);
      assert.deepEqual(spawnWave(readyAt - spawnAt, i, length), { scale: 1, opacity: 1, shine: 0 });
    }
  }
});

test("死亡结算停留多久都从重开时才退场，快速重开也先等撞击收尾", () => {
  const crash = 1200;
  for (const wait of [500, 1000, 60_000]) {
    const restart = crash + wait;
    const { exitAt, spawnAt, readyAt } = spawnTiming(restart, 24, crash);
    assert.equal(exitAt, Math.max(crash + crashDuration, restart));
    assert.equal(spawnAt, exitAt + exitDuration);
    assert.equal(readyAt - spawnAt, spawnTiming(0, 24).readyAt);
    assert.equal(exitScale(restart - exitAt, 23, 24), 1);
    assert.equal(exitScale(spawnAt - exitAt, 0, 24), 0);
  }
});

test("旧蛇从尾到头逐节收拢，长短蛇退场时间相同，眼睛随蛇头居中缩放", () => {
  for (const length of [3, 36, 320]) {
    const halfway = exitDuration / 2;
    assert.equal(exitScale(halfway, 0, length), 1);
    assert.equal(exitScale(halfway, length - 1, length), 0);
    for (let i = 0; i < length; i++) {
      assert.equal(exitScale(0, i, length), 1);
      assert.equal(exitScale(exitDuration, i, length), 0);
      if (i) assert.ok(exitScale(halfway, i, length) <= exitScale(halfway, i - 1, length));
    }
  }
  const tile = { x: 10, y: 20, width: 20, height: 18 };
  assert.deepEqual(scaledTile(tile, 0.5), { x: 15, y: 24.5, width: 10, height: 9 });
  const pixels = [];
  const ctx = { globalAlpha: 0.6, fillRect(x, y) { pixels.push([x, y]); } };
  for (const exiting of [false, true]) {
    pixels.length = 0;
    drawHeadPixels(ctx, tile, exiting ? exitDuration - 70 : 70, exiting, (name) => name);
    assert.equal(pixels.length, 4);
    assert.equal(ctx.globalAlpha, 0.6);
    drawHeadPixels(ctx, tile, exitDuration, exiting, (name) => name);
    assert.equal(pixels.length, 4);
  }
});

test("撞击红光逐节减弱，比进食波纹多传播八格，长蛇尾部只变暗", () => {
  let previous = 1;
  for (let i = 1; i <= 40; i++) {
    const start = i * 10;
    const peak = crashWave(start + 100, i);
    assert.equal(peak.progress, 0.5);
    assert.ok(peak.strength < previous);
    if (i < 40) assert.ok(peak.strength > wave(120 + 30 * i, i));
    assert.deepEqual(crashWave(start, i), { progress: 0, strength: 0, red: 0 });
    assert.equal(crashWave(start + 200, i).strength, 0);
    previous = peak.strength;
  }
  for (const i of [40, 41, 319]) {
    for (let age = 0; age < crashDuration; age += 10)
      assert.equal(crashWave(age, i).strength, 0);
    assert.deepEqual(crashWave(crashDuration, i), { progress: 1, strength: 0, red: 0 });
    assert.deepEqual(crashWave(Infinity, i), { progress: 1, strength: 0, red: 0 });
  }
});
test("死亡后蛇头紧邻的四节保留逐渐变淡的红色，跳过动画时颜色一致", () => {
  let previous = 0.5;
  for (let i = 1; i <= 4; i++) {
    const settled = crashWave(crashDuration, i);
    assert.ok(settled.red > 0 && settled.red < previous);
    assert.equal(settled.strength, 0);
    assert.deepEqual(crashWave(Infinity, i), settled);
    previous = settled.red;
  }
  assert.equal(crashWave(crashDuration, 5).red, 0);
});
test("四个方向的叉眼沿用行进时的眼位，窄格和回弹时也不越出蛇头", () => {
  function eyes(tile, horizontal, sign, expression) {
    const marks = [];
    const ctx = {
      globalAlpha: 0.8,
      fillRect(x, y, w, h) {
        assert.ok(x >= tile.x && y >= tile.y);
        assert.ok(x + w <= tile.x + tile.width && y + h <= tile.y + tile.height);
        if (this.fillStyle === "page") marks.push([x + w / 2, y + h / 2]);
      },
    };
    drawFace(ctx, tile, horizontal, sign, expression, (name) => name);
    assert.equal(ctx.globalAlpha, 0.8);
    return marks;
  }
  for (const horizontal of [true, false]) {
    for (const sign of [-1, 1]) {
      for (const side of [6, 7, 14, 18, 19, 28, 43]) {
        const tile = { x: 0, y: 0, width: side, height: side };
        for (const face of [tile, impactHead(tile, 195, horizontal, sign)]) {
          const open = eyes(face, horizontal, sign, "open");
          const crossed = eyes(face, horizontal, sign, "cross");
          assert.equal(open.length, 2);
          assert.equal(crossed.length, 10);
          for (const [i, [x, y]] of open.entries()) {
            const [cx, cy] = crossed[i * 5 + 2];
            assert.ok(Math.abs(cx - x) <= 1 && Math.abs(cy - y) <= 1);
            const offset = horizontal ? cx - face.x - face.width / 2 : cy - face.y - face.height / 2;
            assert.ok(offset * sign > 0);
          }
        }
      }
    }
  }
});
test("四个方向的撞击先贴边压缩再后退，蛇头与碎片在自动重开前复原", () => {
  const tile = { x: 80, y: 80, width: 20, height: 20 };
  assert.ok(crashDuration < 1000);
  for (const horizontal of [true, false]) {
    for (const sign of [-1, 1]) {
      const edge = (rect) => horizontal
        ? rect.x + (sign > 0 ? rect.width : 0)
        : rect.y + (sign > 0 ? rect.height : 0);
      const head = (age) => impactHead(tile, age, horizontal, sign);
      assert.deepEqual(head(0), tile);
      assert.equal(edge(head(75)), edge(tile));
      assert.ok(horizontal ? head(75).width < head(75).height : head(75).height < head(75).width);
      assert.ok((edge(head(185)) - edge(tile)) * sign < 0);
      assert.deepEqual(head(crashDuration), tile);
      const fragments = [];
      const ctx = {
        globalAlpha: 0.8,
        fillRect(x, y, w, h) { fragments.push(horizontal ? x + w / 2 : y + h / 2); },
      };
      for (const age of [0, 50, 180, 390]) {
        fragments.length = 0;
        drawCrash(ctx, tile, age, horizontal, sign, (name) => name);
        assert.ok(fragments.length > 0 && fragments.every((v) => (v - edge(tile)) * sign < 0));
        assert.equal(ctx.globalAlpha, 0.8);
      }
      fragments.length = 0;
      drawCrash(ctx, tile, crashDuration, horizontal, sign, (name) => name);
      assert.equal(fragments.length, 0);
    }
  }
});
test("按钮接管不消耗第一次转向", () => {
  const engine = new SnakeEngine(12, 10);
  engine.cells = [{ x: 4, y: 3 }, { x: 3, y: 3 }];
  engine.direction = "right";
  engine.manual();
  assert.equal(engine.direction, "right");
  engine.turn("down");
  assert.equal(engine.direction, "down");
});
test("手动重开恰在回路拐点时，不能转向颈部", () => {
  const engine = new SnakeEngine(8, 8, () => 0);
  engine.reset("manual");
  assert.deepEqual(engine.cells.slice(0, 2), [{ x: 0, y: 0 }, { x: 1, y: 0 }]);
  engine.turn("right");
  engine.tick();
  assert.equal(engine.mode, "manual");
  assert.deepEqual(engine.cells[0], { x: 0, y: 1 });
});
test("手动游戏禁止掉头、同一步双转，正确计算合法尾格、撞墙与胜利", () => {
  const engine = new SnakeEngine(4, 4, () => 0);
  engine.cells = [
    { x: 1, y: 1 },
    { x: 0, y: 1 },
    { x: 0, y: 2 },
  ];
  engine.direction = "right";
  engine.mode = "manual";
  engine.food = { x: 3, y: 3 };
  engine.turn("left");
  assert.equal(engine.direction, "right");
  engine.turn("up");
  engine.turn("left");
  assert.equal(engine.direction, "up");
  engine.tick();
  engine.tick();
  assert.equal(engine.mode, "dead");
  engine.reset("manual");
  engine.cells = [
    { x: 1, y: 1 },
    { x: 1, y: 2 },
    { x: 0, y: 2 },
    { x: 0, y: 1 },
  ];
  engine.direction = "left";
  engine.food = { x: 3, y: 3 };
  engine.tick();
  assert.equal(engine.mode, "manual");
  engine.reset("manual");
  const route = engine.route;
  engine.cells = route.slice(1).reverse();
  engine.direction = "left";
  engine.food = route[0];
  engine.tick();
  assert.equal(engine.mode, "won");
  assert.equal(engine.score, 1);
  assert.equal(engine.food, null);
  for (let step = 0; step < automaticSpeed; step++) engine.tick();
  assert.equal(engine.mode, "won");
  assert.equal(engine.isAutomatic, false);
  engine.automatic();
  for (let step = 0; step < automaticSpeed; step++) engine.tick();
  assert.equal(engine.mode, "auto");
  assert.equal(engine.score, 0);
  assert.ok(engine.food);
});
test("不同视口按实际首屏容量布局，外围坐标保持确定", () => {
  for (const [width, height] of [
    [320, 497],
    [390, 773],
    [844, 331],
    [1440, 822],
    [3840, 2082],
  ]) {
    for (const count of [0, 1, 5, 6, 7, 20, 100]) {
      const first = projectLayout(count, width, height);
      assert.deepEqual(first, projectLayout(count, width, height));
      assert.equal(first.points.length, count);
      assert.equal(
        new Set(first.points.map((point) => `${point.x},${point.y}`)).size,
        count,
      );
      first.points.slice(0, first.initialCount).forEach((point) => {
        assert.ok(Math.abs(point.x) + first.size / 2 < width / 2);
        assert.ok(Math.abs(point.y) + first.size / 2 < height / 2);
      });
    }
  }
});

test("接管、返回自动和实时缩放均保留蛇身与游戏数据", () => {
  const engine = new SnakeEngine(64, 40, () => 0.4);
  for (let i = 0; i < 100; i++) engine.tick();
  engine.speed = 11;
  const cells = structuredClone(engine.cells);
  const food = structuredClone(engine.food);
  const score = engine.score;
  engine.manual(engine.direction);
  engine.mode = "paused";
  engine.resize(20, 80);
  assert.equal(engine.mode, "paused");
  assert.equal(engine.score, score);
  assert.equal(engine.speed, 11);
  assert.equal(engine.cells.length, cells.length);
  const dx = engine.cells[0].x - cells[0].x;
  const dy = engine.cells[0].y - cells[0].y;
  assert.deepEqual(
    engine.cells,
    cells.map((cell) => ({ x: cell.x + dx, y: cell.y + dy })),
  );
  assert.deepEqual(engine.food, { x: food.x + dx, y: food.y + dy });
  engine.automatic();
  assert.equal(engine.score, score);
  assert.equal(engine.speed, 11);
  const before = structuredClone(engine.cells);
  engine.automatic();
  assert.deepEqual(engine.cells, before);
  for (let i = 0; i < 1000; i++) {
    engine.tick();
    assert.equal(engine.mode, "auto");
  }
});

test("触屏横竖切换时蛇身、食物和前进方向共同旋转，返回后可继续自动寻路", () => {
  const engine = new SnakeEngine(20, 42, () => 0.4);
  const body = structuredClone(engine.cells);
  const food = structuredClone(engine.food);
  const direction = engine.direction;
  engine.speed = 11;
  engine.score = 23;
  engine.mode = "paused";
  const clockwise = ({ x, y }) => ({ x: 41 - y, y: x });
  const turn = { up: "right", right: "down", down: "left", left: "up" };
  engine.resize(42, 20, "clockwise");
  assert.deepEqual(engine.cells, body.map(clockwise));
  assert.deepEqual(engine.food, clockwise(food));
  assert.equal(engine.direction, turn[direction]);
  engine.resize(20, 42, "counterclockwise");
  assert.deepEqual(engine.cells, body);
  assert.deepEqual(engine.food, food);
  assert.equal(engine.direction, direction);
  assert.equal(engine.mode, "paused");
  assert.equal(engine.speed, 11);
  assert.equal(engine.score, 23);
  engine.automatic();
  for (let i = 0; i < 200; i++) {
    engine.tick();
    assert.equal(engine.mode, "auto");
  }
});

test("连续改变棋盘尺寸后蛇身相邻、边界合法且自动运行不中断", () => {
  let seed = 123;
  const random = () => ((seed = (seed * 16807) % 2147483647) - 1) / 2147483646;
  const engine = new SnakeEngine(64, 40, random);
  for (let round = 0; round < 60; round++) {
    const length = engine.cells.length;
    const score = engine.score;
    engine.resize(
      4 + Math.floor(random() * 40) * 2,
      4 + Math.floor(random() * 70),
    );
    assert.equal(engine.cells.length, length);
    assert.equal(engine.score, score);
    for (let step = 0; step < 50; step++) {
      engine.tick();
      assert.equal(engine.mode, "auto", `第 ${round} 次缩放，第 ${step} 步`);
      assert.equal(
        new Set(engine.cells.map((cell) => `${cell.x},${cell.y}`)).size,
        engine.cells.length,
      );
      engine.cells.forEach((cell, index) => {
        assert.ok(
          cell.x >= 0 &&
            cell.x < engine.columns &&
            cell.y >= 0 &&
            cell.y < engine.rows,
        );
        if (index)
          assert.equal(
            Math.abs(cell.x - engine.cells[index - 1].x) +
              Math.abs(cell.y - engine.cells[index - 1].y),
            1,
          );
      });
    }
  }
});

test("首屏项目数量随空间改变，支持超过六项及少量项目", () => {
  assert.ok(projectLayout(30, 1440, 822).initialCount > 6);
  assert.ok(projectLayout(30, 320, 490).initialCount < 6);
  assert.equal(projectLayout(3, 1440, 822).initialCount, 3);
  assert.equal(projectLayout(0, 1440, 822).initialCount, 0);
});

test("极端拖动与缩放后至少一张卡片仍有可见区域", () => {
  for (const [width, height] of [[320, 490], [1440, 822]]) {
    for (const count of [1, 8, 30]) {
      const layout = projectLayout(count, width, height);
      for (const scale of [0.6, 1, 2.2]) {
        const size = layout.size * scale;
        for (const x of [-20000, 0, 20000]) {
          for (const y of [-20000, 0, 20000]) {
            const pan = limitProjectPan(x, y, scale, width, height, layout);
            assert.ok(layout.points.some((point) => {
              const left = (width / 2 + point.x - layout.size / 2) * scale + pan.x;
              const top = (layout.centerY + point.y - layout.size / 2) * scale + pan.y;
              const horizontal = Math.min(left + size, width) - Math.max(left, 0);
              const vertical = Math.min(top + size, height - 68) - Math.max(top, width < 600 ? 128 : 100);
              return horizontal >= 16 && vertical >= 16;
            }));
          }
        }
      }
    }
  }
});

test("搜索按输入即时筛选，支持全角文字、少字及相邻字符误拼", () => {
  const board = { name: "Project Board", description: "记录团队进度", path: "/board/" };
  const handbook = { name: "Handbook", path: "/guide/", keywords: ["设计手册"] };
  const projects = [board, handbook];
  assert.deepEqual(searchProjects(projects, "ｐｒｏｊｃｔ 进度"), [board]);
  assert.deepEqual(searchProjects(projects, "handobok 设计"), [handbook]);
  assert.deepEqual(searchProjects(projects, "暂无匹配"), []);
  assert.deepEqual(searchProjects(projects, "  "), projects);
});
