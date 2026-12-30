import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { depth, boardDepth, eye, ray, tileGeometry, tileShadow } = await loadModule("../src/features/projects/tile-model.ts");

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

test("卡片正面和背面的投影保持方形，四角沿主光落在同一棋盘上", () => {
  for (const z of [0, -depth]) {
    const shadow = tileShadow(z);
    const [, x, y, scale] = shadow.match(/^translate\(([\d.]+)%, ([\d.]+)%\) scale\(([\d.]+)\)$/).map(Number);
    for (const u of [-.5, .5]) for (const v of [-.5, .5]) {
      const corner = [x / 100 + u * scale, y / 100 + v * scale];
      for (const axis of [0, 1]) {
        const hit = [u, v][axis] + ray[axis] * (boardDepth + z);
        const projected = (hit + eye[axis] * boardDepth) / (1 + boardDepth / eye[2]);
        assert.ok(Math.abs(corner[axis] - projected) < 1e-6);
      }
    }
  }
});
