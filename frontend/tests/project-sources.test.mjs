import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { gsap } from "gsap";

test("抽取 30 张卡先用 20 个普通格，再借用 10 节蛇身，归位后整局不变", async (t) => {
  const vite = await createServer({
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  });
  t.after(() => vite.close());
  const { SnakeEngine } = await vite.ssrLoadModule("/src/features/snake/engine.ts");
  const { createSnakeRenderer } = await vite.ssrLoadModule("/src/features/snake/renderer.ts");
  const engine = new SnakeEngine(8, 5);
  engine.cells = engine.route.slice(0, 19);
  engine.food = engine.route[19];
  engine.score = 14;
  const before = JSON.stringify(engine);
  const bounds = { left: 0, top: 0, right: 160, bottom: 100 };
  const palette = {
    "--tail": "#508060", "--nose": "#deffef", "--brand": "#f04444",
    "--muted": "#888888", "--error": "#ff6666",
  };
  // 用 20 像素的格子记录背景和前景绘制，排除眼睛等小块。
  const layers = [];
  globalThis.devicePixelRatio = 1;
  globalThis.cancelAnimationFrame = () => {};
  globalThis.getComputedStyle = () => ({ getPropertyValue: (key) => palette[key] ?? "#111111" });
  globalThis.document = {
    createElement() {
      const tiles = new Map();
      layers.push(tiles);
      return { getContext: () => ({
        canvas: {}, setTransform() {},
        clearRect(x, y, width, height) {
          for (const key of tiles.keys()) {
            const cx = key % 8 * 20 + 10, cy = Math.floor(key / 8) * 20 + 10;
            if (cx >= x && cx < x + width && cy >= y && cy < y + height) tiles.delete(key);
          }
        },
        fillRect(x, y, width, height) {
          if (width === 19 && height === 19) tiles.set((y * 8 + x) / 20, this.fillStyle);
        },
      }) };
    },
  };
  const host = { classList: { remove() {} }, append() {}, getBoundingClientRect: () => bounds };
  const renderer = createSnakeRenderer(host, engine, () => {});
  renderer.resize(160, 100);
  const [grid, front] = layers;
  const original = new Map(front);
  assert.equal(original.size, 20);
  const key = ({ x, y }) => y * 8 + x;
  const head = key(engine.cells[0]), food = key(engine.food);
  const selected = renderer.sources(30, bounds);
  assert.equal(selected.length, 30);
  const ids = selected.map(({ x, y }) => (y * 8 + x) / 20);
  assert.equal(new Set(ids).size, 30);
  for (const [i, id] of ids.entries()) {
    assert.equal(original.has(id), i >= 20);
    assert.ok(!grid.has(id) && !front.has(id));
    assert.notEqual(id, head);
    assert.notEqual(id, food);
  }
  assert.equal(front.size, 10);
  const all = renderer.sources(99, bounds);
  assert.equal(all.length, 38);
  assert.deepEqual([...front.keys()], [head, food]);
  const neck = engine.cells[1];
  const source = all.find(({ x, y }) => x === neck.x * 20 && y === neck.y * 20);
  assert.equal(source.color, original.get(key(neck)));
  renderer.restoreSources();
  assert.deepEqual(front, original);
  assert.equal(grid.size, 40);
  assert.equal(JSON.stringify(engine), before);
  engine.mode = "dead";
  renderer.stop();
  const afterCrash = renderer.sources(99, bounds);
  const tint = ({ x, y }) => {
    const card = afterCrash.find((item) => item.x === x * 20 && item.y === y * 20);
    return gsap.utils.splitColor(card.color);
  };
  const [red, green, blue] = tint(engine.cells.at(-1));
  assert.ok(red === green && green === blue && red > 17, "尾部应为灰色");
  const [nearRed, nearGreen] = tint(neck);
  assert.ok(nearRed > nearGreen, "靠近蛇头的节段应保留余红");
  renderer.dispose();
});
