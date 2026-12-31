import test from "node:test";
import assert from "node:assert/strict";
import { loadModule } from "./load-module.mjs";

const { serviceSummary } = await loadModule("../src/features/app-catalog/summary.ts");
const { portalEntries } = await loadModule("../src/models/presentation.ts");
const { glide, limitProjectPan, projectLayout } = await loadModule("../src/features/projects/project-layout.ts");
const { SnakeEngine } = await loadModule("../src/features/snake/engine.ts");

test("公开探测只使用已准入且展示的项目，按展示顺序覆盖资料并保留原目录", () => {
  const apps = [
    { id: "one", name: "一", offlineReady: true },
    { id: "two", name: "二", displayReady: true },
    { id: "three", displayReady: false, offlineReady: true },
    { id: "four", displayReady: true },
  ];
  const projects = apps.map(({ id }, i) => ({
    appId: id, displayEnabled: id !== "four", displayOrder: 3 - i, titleOverride: i === 0 ? "第一项" : "",
  }));
  assert.deepEqual(portalEntries(apps, { revision: 0, projects: [] }).map((a) => a.id), ["one", "two", "four"]);
  const visible = portalEntries(apps, { revision: 1, projects });
  assert.deepEqual(visible.map((a) => a.name), ["二", "第一项"]);
  assert.equal(projects[0].appId, "one");
  assert.equal(apps[0].name, "一");
  assert.deepEqual(portalEntries(apps, { revision: 1, projects: [] }), []);
});

test("松手沿最新拖动方向减速，静止和旧样本不会产生惯性", () => {
  const samples = [{ x: 0, y: 0, time: 0 }, { x: 90, y: -30, time: 60 }];
  const fast = glide(samples, 61);
  assert.ok(fast.x > glide(samples, 112).x && fast.x < 520);
  assert.ok(Math.abs(fast.x / fast.y + 3) < 0.001);
  assert.equal(glide(samples, 151), undefined);
  assert.equal(glide([...samples, { ...samples[1], time: 180 }], 185), undefined);
  assert.equal(glide([], 0), undefined);
});

test("常速松手有适度滑行，快速斜甩限制总行程", () => {
  const start = { x: 0, y: 0, time: 0 };
  const normal = glide([start, { x: 72, y: 0, time: 100 }], 100);
  assert.ok(normal.x > 105 && normal.x < 120);
  assert.equal(normal.y, 0);
  const fast = glide([start, { x: 320, y: -240, time: 24 }], 24);
  assert.ok(Math.hypot(fast.x, fast.y) <= 520);
  assert.ok(fast.duration <= 0.65);
});

test("滑行触边只反弹受阻方向，撞角时两轴回弹，普通平移仍然贴边", () => {
  const width = 1280, height = 536;
  const layout = projectLayout(1, width, height, { top: 0, bottom: 0 });
  for (const scale of [0.6, 1, 2.2]) {
    const pan = (x, y, coasting = false) =>
      limitProjectPan(x, y, scale, width, height, layout, { coasting });
    const y = (1 - scale) * height / 2 + 35;
    for (const sign of [-1, 1]) {
      const wall = pan(sign * 5000, y);
      assert.deepEqual(pan(wall.x, y, true), wall);
      assert.deepEqual(pan(wall.x + sign * 80, y), wall);
      const light = pan(wall.x + sign * 20, y, true);
      const hard = pan(wall.x + sign * 300, y, true);
      assert.equal(hard.y, y);
      assert.ok(sign * (wall.x - light.x) > 0 && sign * (light.x - hard.x) > 0);
      assert.ok(Math.abs(hard.x - wall.x) <= Math.min(48, layout.size * scale / 4));
      const corner = pan(sign * 5000, -sign * 5000);
      const rebound = pan(corner.x + sign * 60, corner.y - sign * 90, true);
      assert.ok(sign * (corner.x - rebound.x) > 0 && sign * (corner.y - rebound.y) < 0);
      assert.deepEqual(pan(rebound.x, rebound.y), rebound);
    }
  }
});

test("服务汇总仅在全部正常时使用健康标记，异常优先于部分在线", () => {
  for (const [states, expected] of [
    [["healthy", "healthy"], "全部正常"],
    [["healthy", "stopped"], "部分正常"],
    [["healthy", "unknown"], "部分正常"],
    [["healthy", "unhealthy", "stopped"], "存在异常"],
    [["unknown", "error"], "存在异常"],
    [["stopped", "stopped"], "全部停止"],
    [["unknown", "stopped"], "状态未知"],
    [[], "暂无服务"],
  ]) {
    const entries = states.map((state) => ({ state }));
    const summary = serviceSummary(entries, false, false, false);
    assert.equal(summary.label, expected);
    assert.equal(summary.state === "healthy", expected === "全部正常");
    assert.equal(serviceSummary(entries, true, false, false).label, "正在刷新");
    assert.equal(serviceSummary(entries, false, true, false).label, "静态清单");
    assert.equal(serviceSummary(entries, false, false, true).label, "刷新失败");
  }
});

test("八个项目在常用桌面画布上以两行四列居中展示", () => {
  for (const [width, height] of [
    [1024, 584],
    [1280, 536],
    [1440, 716],
    [1920, 896],
    [2560, 896],
  ]) {
    const { points, initialCount, size } = projectLayout(8, width, height, { top: 0, bottom: 0 });
    assert.equal(initialCount, 8);
    assert.ok(size >= 176);
    assert.equal(points.filter((p) => p.y < 0).length, 4);
    assert.equal(points.filter((p) => p.y > 0).length, 4);
    assert.equal(new Set(points.map((p) => p.x)).size, 4);
  }
});

test("项目分行保持均衡、首屏不越界，外围与中心不重叠", () => {
  for (const [width, height] of [
    [320, 312],
    [375, 556],
    [390, 588],
    [430, 676],
    [768, 700],
    [844, 252],
    [1280, 536],
    [1440, 716],
    [2560, 896],
  ]) {
    for (const count of [1, 2, 3, 4, 5, 6, 8, 9, 12, 20, 57, 125]) {
      const { points, size, initialCount, centerY } = projectLayout(count, width, height, {
        top: 0,
        bottom: 0,
      });
      const rows = new Map();
      for (const point of points.slice(0, initialCount)) {
        assert.ok(Math.abs(point.x) + size / 2 <= width / 2);
        assert.ok(centerY + point.y - size / 2 >= 0 && centerY + point.y + size / 2 <= height);
        const row = rows.get(point.y) || [];
        row.push(point.x);
        rows.set(point.y, row);
      }
      const lengths = Array.from(rows.values(), (row) => {
        assert.equal(
          row.reduce((sum, x) => sum + x, 0),
          0,
        );
        return row.length;
      });
      assert.ok(Math.max(...lengths) - Math.min(...lengths) <= 1);
      points.forEach((point, index) => {
        for (const other of points.slice(index + 1)) {
          assert.ok(Math.abs(point.x - other.x) >= size || Math.abs(point.y - other.y) >= size);
        }
      });
    }
  }
});

test("超出首屏的项目沿同一网格延伸，横竖相邻卡片间不留空位", () => {
  for (const [width, height, count, gap] of [
    [375, 404, 10, 12],
    [390, 588, 20, 12],
    [844, 252, 48, 12],
    [1440, 716, 125, 20],
  ]) {
    const { points, size, initialCount } = projectLayout(count, width, height, { top: 0, bottom: 0 });
    assert.ok(initialCount < count);
    const pitch = size + gap;
    for (const [axis, cross] of [["x", "y"], ["y", "x"]]) {
      const lines = new Map();
      for (const point of points) {
        assert.ok(Number.isInteger((point[axis] - points[0][axis]) / pitch));
        if (!lines.has(point[cross])) lines.set(point[cross], []);
        lines.get(point[cross]).push(point[axis]);
      }
      for (const line of lines.values()) {
        line.sort((a, b) => a - b);
        for (let i = 1; i < line.length; i++) assert.equal(line[i] - line[i - 1], pitch);
      }
    }
  }
});

test("开场折线按实际棋盘生成，蛇身连续且不会压住食物", () => {
  for (const [cols, rows] of [
    [14, 12],
    [16, 29],
    [20, 42],
    [40, 25],
    [58, 36],
    [94, 16],
    [16, 110],
  ]) {
    const engine = new SnakeEngine(cols, rows, () => 0.67);
    assert.equal(engine.cells.length, engine.initialLength);
    assert.ok(engine.food.x > cols * 0.76 && engine.food.x < cols - 1);
    if (cols < 32) assert.ok(engine.food.y < rows * 0.26);
    for (const [i, cell] of engine.cells.entries()) {
      assert.notDeepEqual(cell, engine.food);
      assert.ok(cell.x >= 0 && cell.x < cols && cell.y >= 0 && cell.y < rows);
      if (i)
        assert.equal(
          Math.abs(cell.x - engine.cells[i - 1].x) + Math.abs(cell.y - engine.cells[i - 1].y),
          1,
        );
    }
    engine.tick();
    assert.equal(engine.mode, "auto");
  }
});
