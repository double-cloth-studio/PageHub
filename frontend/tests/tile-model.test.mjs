import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { depth, boardDepth, eye, ray, tileGeometry, tilePose } = await loadModule("../src/features/projects/tile-model.ts");

test("卡片网格所有三角形封闭连接，法线长度一致且有真实厚度", () => {
  const { vertices, indices } = tileGeometry();
  const edges = new Map();
  let low = 0, high = -Infinity;
  for (let offset = 0; offset < vertices.length; offset += 6) {
    const z = vertices[offset + 2];
    low = Math.min(low, z);
    high = Math.max(high, z);
    assert.ok(Math.abs(Math.hypot(...vertices.slice(offset + 3, offset + 6)) - 1) < 1e-6);
  }
  assert.ok(high === 0 && Math.abs(low + depth) < 1e-6 && low < -0.1);
  for (let i = 0; i < indices.length; i += 3) {
    for (let j = 0; j < 3; j++) {
      const a = indices[i + j], b = indices[i + (j + 1) % 3];
      assert.ok(a < vertices.length / 6 && a !== b);
      const edge = Math.min(a, b) + ":" + Math.max(a, b);
      edges.set(edge, (edges.get(edge) || 0) + 1);
    }
  }
  assert.ok([...edges.values()].every((count) => count === 2));
});

test("悬停时背面始终在棋盘上方，投影跟随光源和离地高度", () => {
  for (const x of [-1, 0, 1]) for (const y of [-1, 0, 1]) {
    const lift = .021 + .007 * (Math.abs(x) + Math.abs(y));
    const { rotation: r, cast, contact } = tilePose(x, y, lift, 260);
    for (const [z, shadow] of [[0, cast], [-depth, contact]]) {
      const [dx, dy, a, b, c, d] = shadow.match(/-?[\d.]+(?:e-?\d+)?/g).map(Number);
      for (const u of [-.5, .5]) for (const v of [-.5, .5]) {
        const h = boardDepth + lift + r[2] * u + r[5] * v + r[8] * z;
        assert.ok(h > 0 && h < .21);
        const corner = [u * a + v * c + dx / 100, u * b + v * d + dy / 100];
        for (const i of [0, 1]) {
          const p = r[i] * u + r[i+3] * v + r[i+6] * z + ray[i] * h;
          assert.ok(Math.abs(corner[i] - (p + eye[i] * boardDepth) / (1 + boardDepth / eye[2])) < 1e-6);
        }
      }
    }
  }
});

test("缩放与悬停时，文字层和模型正面的透视坐标一致", () => {
  for (const size of [136, 200, 260]) {
    for (const [x, y, lift] of [[0,0,0], [-1,1,.09], [.33,-.65,.08]]) {
      const { rotation: r, matrix: m } = tilePose(x, y, lift, size);
      for (const u of [-.5,0,.5]) for (const v of [-.5,0,.5]) {
        const z = u * r[2] + v * r[5] + lift;
        const w = size * (u * m[3] + v * m[7]) + m[15];
        for (const i of [0,1]) {
          const world = u * r[i] + v * r[i + 3];
          const projected = size * (world - eye[i] * z) / (1 - z / eye[2]);
          const css = (size * (u * m[i] + v * m[i + 4]) + m[i + 12]) / w;
          assert.ok(Math.abs(projected - css) < 1e-4);
        }
      }
    }
  }
});
