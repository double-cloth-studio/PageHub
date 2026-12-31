import test from "node:test";
import assert from "node:assert/strict";
import { loadModule } from "./load-module.mjs";

const { request, requestSession, closeSession, requestPresentation, ApiError, refreshStatuses, requestAudit, runAction, waitForJob, requestTerminal } =
  await loadModule("../src/api/client.ts");

test("会话恢复允许空值，登录与注销须收到有效回执，管理请求不跟随重定向", async (t) => {
  const signal = new AbortController().signal;
  const send = t.mock.method(globalThis, "fetch", async () => Response.json({ csrf: "" }));
  assert.equal(await requestSession(signal), "");
  await assert.rejects(requestSession(signal, "test-only"), /登录会话/);
  for (const invalid of [null, {}, { csrf: true }, { csrf: " " }]) {
    send.mock.mockImplementation(async () => Response.json(invalid));
    await assert.rejects(requestSession(signal), /登录会话/);
    await assert.rejects(closeSession("token", signal), /注销/);
  }
  send.mock.mockImplementation(async () => Response.json({ csrf: "valid" }));
  assert.equal(await requestSession(signal, "test-only"), "valid");
  send.mock.mockImplementation(async () => Response.json({ ok: true }));
  await closeSession("valid", signal);
  assert.ok(send.mock.calls.every(({ arguments: [, init] }) => init.redirect === "error"));
});

test("已取消的会话复核不能在重新登录后交付过期结果", async (t) => {
  const old = new AbortController();
  const late = Promise.withResolvers();
  t.mock.method(globalThis, "fetch", async (path) =>
    path.endsWith("/restore") ? late.promise : Response.json({ csrf: "new" }));
  const outstanding = requestSession(old.signal);
  old.abort();
  assert.equal(await requestSession(new AbortController().signal, "test-only"), "new");
  late.resolve(Response.json({ csrf: "" }));
  await assert.rejects(outstanding, { name: "AbortError" });
});

test("展示配置响应在进入门户和工作台前校验，保留未设置图集的有效资料", async (t) => {
  const signal = new AbortController().signal;
  const data = { schemaVersion: 1, revision: 2, projects: [],
    profile: { name: "门户", signature: "", avatarPath: "/assets/icon.png", githubUrl: "https://github.com" } };
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json(data));
  assert.deepEqual(await requestPresentation("", signal), data);
  await requestPresentation("csrf", signal);
  await requestPresentation("csrf", signal, data);
  assert.deepEqual(fetch.mock.calls.map(({ arguments: [url, init] }) => [url, init.method]), [
    ["/_pagehub/api/portal", "GET"], ["/admin/api/portal", "GET"], ["/admin/api/portal", "PUT"],
  ]);
  for (const invalid of [null, { ...data, profile: {} }, { ...data, projects: [null] },
    { ...data, profile: { ...data.profile, backgroundPaths: [1] } }]) {
    fetch.mock.mockImplementation(async () => Response.json(invalid));
    await assert.rejects(requestPresentation("csrf", signal), /展示配置格式无效/);
  }
});

test("管理请求只发送 CSRF 请求头，错误保留状态与限流等待时间", async (t) => {
  const sent = [];
  t.mock.method(globalThis, "fetch", async (path, init) => {
    sent.push(init);
    return Response.json({ error: "暂不可用" }, {
      status: 429, headers: { "Retry-After": "15" },
    });
  });
  for (const token of ["csrf", ""]) {
    await assert.rejects(request("/example", token, "POST", undefined, { id: 1 }),
      (e) => e instanceof ApiError && e.status === 429 &&
        e.retryAfter === 15 && e.message === "暂不可用");
  }
  assert.deepEqual(sent[0].headers, { "X-CSRF-Token": "csrf", "Content-Type": "application/json" });
  assert.deepEqual(sent[1].headers, { "Content-Type": "application/json" });
  assert.equal(sent[1].body, '{"id":1}');
});

test("状态探测并发上限为四，单个服务失败不会阻塞其余服务", async (t) => {
  const apps = Array.from({ length: 13 }, (_, i) => ({ id: String(i) }));
  let peak = 0, active = 0;
  t.mock.method(globalThis, "fetch", async (path) => {
    peak = Math.max(peak, ++active);
    await new Promise((resolve) => setImmediate(resolve));
    active--;
    return path.includes("/3/") ? new Response(null, { status: 503 }) : Response.json({ id: path.split("/").at(-2), state: "healthy" });
  });
  await refreshStatuses(apps, "", new AbortController().signal);
  assert.equal(peak, 4);
  assert.equal(apps[3].state, "unknown");
  assert.equal(apps.filter((app) => app.state === "healthy").length, 12);
});

test("状态响应必须与应用对应且使用已知状态", async (t) => {
  const apps = ["wrong", "invalid", "missing", "valid"].map((id) => ({ id, state: "stopped" }));
  const replies = {
    wrong: { id: "other", state: "healthy" },
    invalid: { id: "invalid", state: "unexpected" },
    missing: { state: "healthy" },
    valid: { id: "valid", state: "starting" },
  };
  t.mock.method(globalThis, "fetch", async (path) => Response.json(replies[path.split("/").at(-2)]));
  await refreshStatuses(apps, "", new AbortController().signal);
  assert.deepEqual(apps.map((app) => app.state), ["unknown", "unknown", "unknown", "starting"]);
});

test("退出会话后，旧队列即使收到响应也不能回写或启动下一次探测", async (t) => {
  const entries = Array.from({ length: 20 }, (_, i) => ({ id: String(i), state: "unknown" }));
  const controller = new AbortController();
  const fetch = t.mock.method(globalThis, "fetch", async (path) => Response.json({ id: path.split("/").at(-2), state: "healthy" }));
  const pending = refreshStatuses(entries, "csrf", controller.signal);
  controller.abort();
  await pending;
  assert.equal(fetch.mock.callCount(), 4);
  assert.ok(fetch.mock.calls.every(({ arguments: [, init] }) => init.signal.aborted));
  assert.ok(entries.every((entry) => entry.state === "unknown"));
});

test("管理任务回执必须对应目标应用和操作，并提供可查询的任务号及状态", async (t) => {
  const job = { id: "a".repeat(32), app_id: "demo", action: "register", state: "queued" };
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json(job, { status: 202 }));
  assert.deepEqual(await runAction("demo", "register", "token", {}), job);
  assert.equal(fetch.mock.calls[0].arguments[0], "/admin/api/registrations/apply");
  for (const invalid of [null, {}, { ...job, id: "../bad" }, { ...job, app_id: "other" },
    { ...job, action: "replace" }, { ...job, state: "done" }]) {
    fetch.mock.mockImplementation(async () => Response.json(invalid));
    await assert.rejects(runAction("demo", "register", "token", {}), /任务响应与提交记录不一致/);
  }
});

test("任务提交只接受排队快照，回执不明时提示核对且不重放", async (t) => {
  const send = t.mock.method(globalThis, "fetch");
  const job = { id: "b".repeat(32), app_id: "demo", action: "restart", state: "succeeded" };
  for (const response of [Response.json(job), Response.json({ ...job, state: "running" }),
    new Response(null, { status: 202 }), new Response(null, { status: 502 }), null]) {
    send.mock.mockImplementation(async () => {
      if (!response) throw new TypeError("网络中断");
      return response;
    });
    await assert.rejects(runAction("demo", "restart", "token"), /任务与审计/);
  }
  assert.equal(send.mock.callCount(), 5);
  send.mock.mockImplementation(async () => Response.json({ error: "已有任务" }, { status: 409 }));
  await assert.rejects(runAction("demo", "restart", "token"), { status: 409, message: "已有任务" });
});

test("终端拒绝损坏的状态、倒退的序号和未确认的回答，允许终态清空序号", async (t) => {
  const normal = { state: "running", ready: true, seq: 2 };
  const send = t.mock.method(globalThis, "fetch", async () => Response.json(normal));
  const read = (payload) => requestTerminal("a".repeat(32), "token", new AbortController().signal, 2, payload);
  assert.deepEqual(await read(), normal);
  await assert.rejects(read({ line: "test" }), /终端/);
  assert.equal(send.mock.callCount(), 2);
  for (const invalid of [{}, { ...normal, seq: 1 }, { ...normal, state: "succeeded" },
    { ...normal, output: 1 }, { ...normal, ready: "false" }, { ...normal, private: "false" }]) {
    send.mock.mockImplementation(async () => Response.json(invalid));
    await assert.rejects(read(), /终端/);
  }
  send.mock.mockImplementation(async () => Response.json({ ...normal, seq: 3 }));
  assert.equal((await read({ line: "" })).seq, 3);
  send.mock.mockImplementation(async () => Response.json({ state: "succeeded", ready: false, seq: 0 }));
  assert.equal((await read()).state, "succeeded");
});

test("任务轮询拒绝错配或未知状态，不通知进度", async (t) => {
  const job = { id: "1".repeat(32), app_id: "demo", action: "stop", state: "running" };
  const signal = new AbortController().signal;
  t.mock.method(globalThis, "setTimeout", (fn) => setImmediate(fn));
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json({ ...job, state: "succeeded" }));
  const updates = [];
  const wait = () => waitForJob(job, "token", signal, (value) => updates.push(value.state));
  assert.equal((await wait()).state, "succeeded");
  for (const invalid of [null, { ...job, id: "2".repeat(32) }, { ...job, state: "done" },
    { ...job, state: "succeeded", error: "失败" }, { ...job, state: "succeeded", result: { state: "error" } }]) {
    fetch.mock.mockImplementation(async () => Response.json(invalid));
    await assert.rejects(wait(), /任务响应与提交记录不一致/);
  }
  assert.deepEqual(updates, ["succeeded"]);
});

test("审计兼容非任务记录，拒绝缺页、无效总数和损坏行", async (t) => {
  const row = { id: "event", app_id: "social", action: "social.manage", state: "succeeded" };
  const data = { total: 1, partial: true, jobs: [row] };
  const fetch = t.mock.method(globalThis, "fetch", async () => Response.json(data));
  const read = () => requestAudit("page=1", "token", new AbortController().signal);
  assert.deepEqual(await read(), data);
  for (const invalid of [null, {}, { ...data, jobs: [null] }, { ...data, jobs: [{}] },
    { ...data, total: -1 }, { ...data, partial: "true" }]) {
    fetch.mock.mockImplementation(async () => Response.json(invalid));
    await assert.rejects(read(), /审计记录格式无效/);
  }
});

test("注销中断任务等待，错误状态不能被当作完成", async (t) => {
  const fetch = t.mock.method(globalThis, "fetch", () => assert.fail("注销后不应继续轮询"));
  const controller = new AbortController();
  const job = { id: "123", state: "running", action: "update" };
  const pending = waitForJob(job, "token", controller.signal, () => {});
  controller.abort();
  await assert.rejects(pending, { name: "AbortError" });
  assert.equal(fetch.mock.callCount(), 0);
  await assert.rejects(waitForJob({ ...job, state: "error", error: "失败" }, "token",
    new AbortController().signal, () => {}), /失败/);
});

test("会话失效立即取消其他探测，禁止旧状态回写", async (t) => {
  const apps = Array.from({ length: 12 }, (_, i) => ({ id: String(i), state: "unknown" }));
  const fetch = t.mock.method(globalThis, "fetch", async (path) => {
    if (path.includes("/0/")) return Response.json({ error: "失效" }, { status: 401 });
    await new Promise((resolve) => setImmediate(resolve));
    return Response.json({ id: path.split("/").at(-2), state: "healthy" });
  });
  await assert.rejects(refreshStatuses(apps, "csrf", new AbortController().signal), { status: 401 });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(fetch.mock.callCount(), 4);
  assert.ok(apps.every((app) => app.state === "unknown"));
});

test("响应体读取期间取消或返回无效 JSON 时不能当成成功", async (t) => {
  const controller = new AbortController();
  const fetch = t.mock.method(globalThis, "fetch", async () => ({
    ok: true, status: 200, json: async () => {
      controller.abort();
      return { state: "succeeded" };
    },
  }));
  await assert.rejects(request("/job", "", "GET", controller.signal), { name: "AbortError" });
  fetch.mock.mockImplementation(async () => new Response("<html>不可用</html>"));
  await assert.rejects(request("/job"), (e) => e instanceof ApiError && /格式/.test(e.message));
});
