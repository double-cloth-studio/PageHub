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
  assert.equal((await call("/admin/api/apps", { headers: { Authorization: "Bearer test-only" } })).status, 401);
  const apps = await (await call("/_pagehub/api/apps")).json();
  assert.ok(apps.length > 0);
  for (const app of apps) {
    for (const field of ["managed", "commit", "image", "driver"]) assert.ok(!(field in app));
  }
  assert.equal((await call("/admin/api/apps")).status, 401);
  const session = "/admin/api/session";
  const restore = (Cookie) => call(session + "/restore", { method: "POST", headers: { Cookie } });
  assert.equal((await (await restore("")).json()).csrf, "");
  const login = await call(session, { method: "POST", body: '{"password":"test-only"}' });
  const cookie = login.headers.get("set-cookie");
  assert.match(cookie, /HttpOnly; SameSite=Strict; Max-Age=604800/);
  const Cookie = cookie.split(";")[0];
  const { csrf } = await login.json();
  assert.equal((await (await restore(Cookie)).json()).csrf, csrf);
  assert.equal((await call("/admin/api/apps", { headers: { Cookie } })).status, 401);
  const auth = { Cookie, "X-CSRF-Token": csrf };
  assert.equal((await call("/admin/api/apps", { headers: auth })).status, 200);
  const logout = await call(session + "/logout", { method: "POST", headers: auth });
  assert.match(logout.headers.get("set-cookie"), /Max-Age=0/);
  assert.equal((await (await restore(Cookie)).json()).csrf, "");
  assert.equal((await call("/admin/api/apps", { headers: auth })).status, 401);
  const again = await call(session, { method: "POST", body: '{"password":"test-only"}' });
  const headers = { Cookie: again.headers.get("set-cookie").split(";")[0], "X-CSRF-Token": (await again.json()).csrf };
  assert.equal(
    (await call("/admin/api/portal", { method: "PUT", headers, body: "null" })).status,
    400,
  );
  assert.equal((await call("/_pagehub/api/audit")).status, 404);
  assert.equal((await call("/_pagehub/api/apps/self/status")).status, 404);
  const images = "/admin/api/portal/images";
  const png =
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
  const upload = { method: "POST", body: JSON.stringify({ png, appId: "docs" }) };
  assert.equal((await call(images, upload)).status, 401);
  const result = await call(images, { ...upload, headers });
  assert.equal(result.status, 201);
  const { path } = await result.json();
  assert.match(path, /^\/_pagehub\/api\/portal\/images\/project-docs-[a-f0-9]{64}\.png$/);
  assert.equal((await call(path)).status, 404);
  const draft = await (await call("/admin/api/portal", { headers })).json();
  const project = draft.projects.find((p) => p.appId === "docs");
  project.iconPath = path;
  const save = () =>
    call("/admin/api/portal", { headers, method: "PUT", body: JSON.stringify(draft) });
  draft.revision = (await (await save()).json()).revision;
  assert.equal((await (await save()).json()).revision, draft.revision);
  const list = await (await call("/admin/api/audit?action=portal.update&page=1&limit=1", { headers })).json();
  assert.equal(list.total, 1);
  assert.equal(list.jobs[0].action, "portal.update");
  const social = "/admin/api/social/messages?q=你好&page=1";
  assert.equal((await call(social)).status, 401);
  assert.equal((await (await call(social, { headers })).json()).total, 1);
  const visible = await call(path);
  assert.equal(visible.headers.get("Content-Type"), "image/png");
  assert.deepEqual(Buffer.from(await visible.arrayBuffer()), Buffer.from(png, "base64"));
  project.displayEnabled = false;
  assert.equal((await save()).status, 200);
  assert.equal((await call(path)).status, 404);
  const preview = images + "/" + path.split("/").at(-1);
  assert.equal((await call(preview)).status, 401);
  assert.deepEqual(await (await call(preview, { headers })).json(), { png });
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
  const history = await call("/_pagehub/social/messages?before=" + encodeURIComponent(message.created_at));
  assert.ok(!(await history.json()).messages.some((row) => row.id === message.id));
  assert.equal((await call("/_pagehub/social/messages?before=invalid")).status, 400);
  await call("/admin/api/social/settings", { method: "PUT", headers, body: '{"enabled":true}' });
  await call("/admin/api/social/settings", { method: "PUT", headers, body: '{"enabled":false}' });
  assert.equal(await readEvent(), 'event: settings\ndata: {"enabled":false}\n\n');
  await call(`/admin/api/social/messages/${message.id}/delete`, { method: "POST", headers });
  assert.equal(await readEvent(), `event: delete\ndata: ${message.id}\n\n`);
  const retry = await call(`/admin/api/social/messages/${message.id}/delete`, { method: "POST", headers });
  assert.equal(retry.status, 200);
  await call("/admin/api/social/settings", { method: "PUT", headers, body: '{"enabled":true}' });
  assert.equal(await readEvent(), 'event: settings\ndata: {"enabled":true}\n\n');
});
