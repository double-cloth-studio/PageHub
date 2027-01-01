import test from "node:test";
import assert from "node:assert/strict";
import { loadModule } from "./load-module.mjs";

const { isMessage, isMessagePage, mergeHistory, insertMessage, nextFlightTop, syncFlightHover } = await loadModule("../src/features/social/messages.ts");

test("弹幕快照、推送和发送响应使用相同的消息校验，拒绝损坏的分页数据", () => {
  const row = message("a");
  const page = { enabled: true, messages: [row] };
  assert.equal(isMessage(row), true);
  assert.equal(isMessagePage(page), true);
  assert.equal(isMessagePage({ ...page, total: 1 }, true), true);
  assert.equal(isMessagePage(page, true), false);
  for (const invalid of [null, {}, { ...row, id: "" }, { ...row, content: 3 }, { ...row, created_at: null }]) {
    assert.equal(isMessage(invalid), false);
    assert.equal(isMessagePage({ ...page, messages: [invalid] }), false);
  }
  for (const invalid of [null, {}, { ...page, enabled: "true" }, { ...page, messages: {} },
    { ...page, total: -1 }, { ...page, total: 0 }, { ...page, total: 1.5 }])
    assert.equal(isMessagePage(invalid, true), false);
});

test("桌面和手机同屏最多六条弹幕，上下交替选空轨，离屏后可复用", () => {
  for (const [height, lineHeight, top, bottom] of [[1080, 30, 300, 780], [844, 24, 200, 644]]) {
    const occupied = [];
    const next = () => nextFlightTop(height, lineHeight, 68, height - 80, { top, bottom }, occupied);
    for (let i = 0; i < 6; i++) {
      const y = next();
      assert.ok(y >= 68 && y + lineHeight <= height - 80);
      assert.ok(i % 2 ? y >= bottom : y + lineHeight <= top);
      assert.ok(occupied.every((other) => Math.abs(y - other) >= lineHeight));
      occupied.push(y);
    }
    assert.equal(next(), undefined);
    const [free] = occupied.splice(2, 1);
    assert.equal(next(), free);
  }
});

test("鼠标只暂停命中的弹幕，移到另一轨或离开窗口时续播，静止时等弹幕抵达", () => {
  const flights = [50, 90].map((top) => ({
    top, bottom: top + 24, speed: 95,
    line: { getBoundingClientRect: () => ({ left: 300, right: 420 }) },
    motion: {
      playState: "running",
      pause() { this.playState = "paused"; },
      play() { this.playState = "running"; },
    },
  }));
  const states = () => flights.map(({ motion }) => motion.playState);
  assert.equal(syncFlightHover(flights, { x: 330, y: 50 }), undefined);
  assert.deepEqual(states(), ["paused", "running"]);
  syncFlightHover(flights, { x: 330, y: 96 });
  assert.deepEqual(states(), ["running", "paused"]);
  syncFlightHover(flights);
  assert.deepEqual(states(), ["running", "running"]);
  const pointer = { x: 205, y: 62 };
  assert.equal(syncFlightHover(flights, pointer), 1000);
  assert.deepEqual(states(), ["running", "running"]);
  flights[0].line.getBoundingClientRect = () => ({ left: 205, right: 325 });
  assert.equal(syncFlightHover(flights, pointer), undefined);
  assert.deepEqual(states(), ["paused", "running"]);
  assert.equal(syncFlightHover(flights, { x: 325, y: 62 }), undefined);
  assert.deepEqual(states(), ["running", "running"]);
});

test("不同访客的相同内容按消息 ID 保留，重复推送同一 ID 不复制", () => {
  const first = message("a");
  const second = { ...first, id: "b" };
  const messages = insertMessage([first], second);
  assert.deepEqual(messages, [second, first]);
  assert.equal(insertMessage(messages, first), messages);
});

test("优先使用资料上下的空白，随后使用边缘，剩余轨道允许穿过资料", () => {
  const occupied = [];
  const next = () => nextFlightTop(320, 24, 36, 284, { top: 68, bottom: 252 }, occupied);
  for (let i = 0; i < 6; i++) occupied.push(next());
  assert.deepEqual(occupied, [36, 260, 4, 292, 68, 228]);
  assert.equal(next(), undefined);
  occupied.shift();
  assert.equal(next(), 36);
});

test("矮屏减少间距，连六行文字也容不下时不重叠显示", () => {
  for (const height of [0, 20, 100, 144, 180, 320, 375, 568]) {
    const occupied = [];
    const next = () => nextFlightTop(height, 24, 52, height - 64, { top: 0, bottom: height }, occupied);
    const count = Math.min(6, Math.floor(height / 24));
    for (let i = 0; i < count; i++) {
      const y = next();
      assert.ok(y >= 0 && y + 24 <= height);
      assert.ok(occupied.every((other) => Math.abs(y - other) >= 24));
      occupied.push(y);
    }
    assert.equal(next(), undefined);
  }
});

function message(id, fraction = "") {
  return { id, content: id, created_at: `2025-01-01T00:00:00${fraction}Z` };
}

test("历史请求期间收到的删除和更新优先，迟到响应按 UTC 纳秒插入且不会重复", () => {
  const first = message("a");
  const second = message("b", ".000000001");
  const third = message("c", ".000000002");
  const history = mergeHistory([first, message("removed"), third], new Map([
    ["removed", null], ["c", third],
  ]));
  assert.deepEqual(history, [third, first]);
  const next = insertMessage(history, second);
  assert.deepEqual(next, [third, second, first]);
  assert.equal(insertMessage(next, second), next);
  assert.deepEqual(history, [third, first]);
});

test("历史和实时弹幕共用最近 50 条的限制", () => {
  const history = Array.from({ length: 52 }, (_, i) => message(String(i), "." + (100 + i)));
  const initial = mergeHistory(history, new Map());
  assert.deepEqual(initial, history.slice(2).reverse());
  assert.deepEqual(insertMessage(initial, message("late")), initial);
  const last = message("last", ".9");
  assert.deepEqual(insertMessage(initial, last), [last, ...initial.slice(0, 49)]);
});

test("同一时刻的弹幕按 ID 倒序排列，重连和迟到的推送不改变顺序", () => {
  const a = message("a"), b = message("b"), c = message("c");
  const expected = [c, b, a];
  assert.deepEqual(mergeHistory([a, c], new Map([["b", b]])), expected);
  assert.deepEqual(insertMessage([c, a], b), expected);
  assert.deepEqual(mergeHistory(expected, new Map([["c", c]])), expected);
});
