import test from "node:test";
import { once } from "node:events";
import { createServer } from "node:http";
import assert from "node:assert/strict";
import { createServer as createVite } from "vite";

test("演示服务隔离公开与管理接口，并通过任务 ID 查询终态", async (t) => {
  const vite = await createVite({
    mode: "ui",
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  });
  const server = createServer(vite.middlewares);
  t.after(async () => {
    server.close();
    await vite.close();
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const call = (path, init) => fetch(`http://127.0.0.1:${server.address().port}${path}`, init);
  const headers = { Authorization: "Bearer test-only" };
  const apps = await (await call("/_pagehub/api/apps")).json();
  assert.ok(apps.length > 0);
  for (const app of apps) {
    for (const field of ["managed", "commit", "image", "driver"]) assert.ok(!(field in app));
  }
  assert.equal((await call("/admin/api/apps")).status, 401);
  assert.equal(
    (await call("/admin/api/portal", { method: "PUT", headers, body: "null" })).status,
    400,
  );
  assert.equal((await call("/_pagehub/api/audit")).status, 404);
  assert.equal((await call("/_pagehub/api/apps/self/status")).status, 404);
  const response = await call("/admin/api/apps/studio/start", { headers, method: "POST" });
  assert.equal(response.status, 202);
  const job = await response.json();
  assert.equal(job.state, "queued");
  assert.equal((await call("/_pagehub/api/jobs/" + job.id)).status, 404);
  const saved = await (await call("/admin/api/jobs/" + job.id, { headers })).json();
  assert.deepEqual(saved, { ...job, state: "succeeded" });

  const stream = await call("/_pagehub/social/events", { signal: AbortSignal.timeout(5000) });
  const reader = stream.body.pipeThrough(new TextDecoderStream()).getReader();
  t.after(() => reader.cancel());
  async function readEvent() {
    let event = "";
    while (!event.endsWith("\n\n")) {
      const { value, done } = await reader.read();
      assert.ok(!done, "事件流提前关闭");
      event += value;
    }
    return event;
  }
  assert.match(await readEvent(), /: connected/);
  const sent = await call("/_pagehub/social/messages", {
    method: "POST",
    body: JSON.stringify({ content: "检查推送" }),
  });
  const message = await sent.json();
  assert.equal(await readEvent(), `event: message\ndata: ${JSON.stringify(message)}\n\n`);
  await call("/admin/api/social/settings", { method: "PUT", headers, body: '{"enabled":false}' });
  assert.equal(await readEvent(), 'event: settings\ndata: {"enabled":false}\n\n');
  await call(`/admin/api/social/messages/${message.id}/delete`, { method: "POST", headers });
  assert.equal(await readEvent(), `event: delete\ndata: ${message.id}\n\n`);
});
