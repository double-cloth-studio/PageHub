import test from "node:test";
import { once } from "node:events";
import { createServer } from "node:http";
import assert from "node:assert/strict";
import { createServer as createVite } from "vite";

test("演示服务隔离公开与管理接口，并通过任务 ID 查询终态", async (t) => {
  const vite = await createVite({
    mode: "ui",
    server: { middlewareMode: true, hmr: false, watch: null },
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
  assert.equal((await call("/admin/api/portal", { method: "PUT", headers, body: "null" })).status, 400);
  assert.equal((await call("/_pagehub/api/audit")).status, 404);
  assert.equal((await call("/_pagehub/api/apps/self/status")).status, 404);
  const response = await call("/admin/api/apps/studio/start", { headers, method: "POST" });
  assert.equal(response.status, 202);
  const job = await response.json();
  assert.equal(job.state, "queued");
  assert.equal((await call("/_pagehub/api/jobs/" + job.id)).status, 404);
  const saved = await (await call("/admin/api/jobs/" + job.id, { headers })).json();
  assert.deepEqual(saved, { ...job, state: "succeeded" });
});
