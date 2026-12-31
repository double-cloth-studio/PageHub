import assert from "node:assert/strict";
import test from "node:test";
import { mkdtemp, readFile, readdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { build, createServer } from "vite";

test("静态示例在标签页内完成管理、展示和弹幕操作，刷新后恢复初始数据", async (t) => {
  const vite = await createServer({
    mode: "example",
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  });
  t.after(() => vite.close());
  assert.equal(vite.config.server.proxy, undefined);
  const fetch = t.mock.method(globalThis, "fetch", async () => assert.fail("不应发送真实请求"));
  const { request, loadCatalog, runAction, refreshStatuses } =
    await vite.ssrLoadModule("/src/api/client.ts");
  const { defaultBackgrounds, landscapeFocus } = await vite.ssrLoadModule("/src/models/presentation.ts");
  const credits = await readFile(new URL("../public/assets/landscape-LICENSE.txt", import.meta.url), "utf8");
  assert.equal(defaultBackgrounds.length, 8);
  for (const path of defaultBackgrounds) {
    assert.ok(landscapeFocus[path] >= 0 && landscapeFocus[path] <= 1);
    const jpeg = await readFile(new URL("../public" + path, import.meta.url));
    assert.equal(jpeg.readUInt16BE(), 0xffd8);
    assert.ok(credits.includes(path.slice("/assets/".length)));
  }
  const signal = new AbortController().signal;
  const { entries: apps } = await loadCatalog("", signal);
  assert.equal(apps.length, 10);
  for (const app of apps) {
    assert.equal(app.publicUrl, "?project=" + app.id);
    assert.ok(!app.iconPath, app.id + " 应使用统一的像素图标");
    for (const key of ["managed", "commit", "driver", "image", "npmScript", "visibility", "github"]) assert.ok(!(key in app));
  }
  await assert.rejects(request("/admin/api/apps"), { status: 401 });
  await assert.rejects(request("/admin/api/certificate"), { status: 401 });
  const session = "/admin/api/session";
  assert.deepEqual(await request(session), { expiresInMs: 0 });
  await assert.rejects(request(session, "", "POST", signal, { password: "" }), { status: 401 });
  await assert.rejects(request(session, "", "POST", signal, { password: "0000" }), {
    status: 401,
    message: "密码错误，请重试",
  });
  assert.deepEqual(await request(session), { expiresInMs: 0 });
  assert.equal((await request(session + "/restore", "", "POST")).csrf, "");
  const { csrf } = await request(session, "", "POST", signal, { password: "任意演示密码" });
  assert.ok((await request(session)).expiresInMs > 0);
  assert.deepEqual(await request(session + "/restore", "", "POST"), { csrf });
  const auth = csrf;
  const cert = await request("/admin/api/certificate", auth);
  assert.equal(cert.can_renew, true);
  assert.deepEqual(cert.events.map(event => event.message), ["证书签发成功", "开始申请证书"]);
  assert.equal(cert.events[0].at, cert.not_before);
  const renew = { confirm_id: "self", password: "example", approved_plan_sha256: cert.fingerprint };
  await assert.rejects(runAction("self", "cert-renew", auth, { ...renew, password: "" }), { status: 409 });
  await runAction("self", "cert-renew", auth, renew);
  const renewed = await request("/admin/api/certificate", auth);
  assert.equal(renewed.can_renew, false);
  assert.deepEqual(renewed.events.slice(2), cert.events);
  assert.deepEqual(renewed.events.slice(0, 2).map(event => event.message), ["证书续期成功", "开始续期"]);
  assert.deepEqual(renewed.last_renewal, renewed.events[0]);
  assert.ok(renewed.events.every((event, i) => !i || event.at < renewed.events[i - 1].at));
  await assert.rejects(runAction("self", "cert-renew", auth, renew), { status: 409 });
  const target = renewed.options.find(option => option.method === "sakura");
  const switchApproval = { ...renew, method: target.method, approved_plan_sha256: target.fingerprint };
  await assert.rejects(runAction("self", "cert-switch", auth, { ...switchApproval, method: "alidns" }), { status: 409 });
  await runAction("self", "cert-switch", auth, switchApproval);
  const hosted = await request("/admin/api/certificate", auth);
  assert.equal(hosted.method, "sakura");
  assert.equal(hosted.automatic, false);
  assert.equal(hosted.can_renew, false);
  await assert.rejects(runAction("self", "cert-switch", auth, switchApproval), { status: 409 });
  const { entries } = await loadCatalog(auth, signal);
  const gallery = entries.find(a => a.id === "gallery");
  assert.equal(gallery.github.repository, "example/gallery");
  const source = {kind:"git",repository:"example/gallery",ref:"main",directory:"dist"};
  const resolved = await request("/admin/api/github/resolve",auth,"POST",signal,{type:"static",source});
  const changeGit = { id:"gallery", type:"static", mode:"replace", refresh:true, archive:resolved.token };
  const previewGit = await request("/admin/api/registrations/preview",auth,"POST",signal,{change:changeGit});
  assert.notEqual(previewGit.github.revision, gallery.github.revision);
  await request("/admin/api/archives/discard",auth,"POST",signal,{token:resolved.token});
  await assert.rejects(request("/admin/api/registrations/preview",auth,"POST",signal,{change:changeGit}),{status:409});
  const { github: {repository,ref,kind} } = entries.find(a => a.id === "notes");
  const nextImage = await request("/admin/api/github/resolve",auth,"POST",signal,{type:"image",source: {repository,ref,kind}});
  const imageChange = { id:"notes", type:"image", mode:"replace", refresh:true, archive:nextImage.token };
  const imagePlan = await request("/admin/api/registrations/preview",auth,"POST",signal,{change:imageChange});
  assert.equal(imagePlan.needsMaintenance,true);
  assert.equal(imagePlan.github.revision, "sha256:" + nextImage.sha256);
  await assert.rejects(request("/admin/api/registrations/apply",auth,"POST",signal,{
    change: imageChange, confirm_id:"notes", password:"example", approved_plan_sha256:imagePlan.sha256,
    maintenance:{backup:"test",restore_verified:false},
  }),{status:409});
  await request("/admin/api/archives/discard",auth,"POST",signal,{token:nextImage.token});
  const board = entries.find((app) => app.id === "team-board");
  assert.equal(board.driver, "managed-compose");
  const plan = await request("/admin/api/apps/team-board/plan", auth);
  await runAction(board.id, "backup", auth, { confirm_id: board.id, password: "example" });
  const history = await request("/admin/api/audit", auth);
  const saved = history.find((job) => job.app_id === board.id && job.action === "backup");
  assert.equal(saved.result.backup, board.id + "-example");
  const approval = { confirm_id: board.id, password: "example" };
  await assert.rejects(runAction(board.id, "update", auth, approval), { status: 400 });
  await runAction(board.id, "update", auth, { ...approval, approved_plan_sha256: plan.sha256 });
  const version = async () =>
    (await loadCatalog(auth, signal)).entries.find((app) => app.id === board.id).commit;
  assert.equal(await version(), plan.changes[0].target_commit);
  await runAction(board.id, "rollback", auth, approval);
  assert.equal(await version(), board.commit);
  const notes = apps.find((app) => app.id === "notes");
  await refreshStatuses([notes], "", signal);
  assert.equal(notes.state, "stopped");
  const job = await runAction("notes", "start", auth);
  assert.equal(job.state, "queued");
  assert.equal((await request("/admin/api/jobs/" + job.id, auth)).state, "succeeded");
  await refreshStatuses([notes], "", signal);
  assert.equal(notes.state, "healthy");

  const draft = await request("/admin/api/portal", auth);
  for (const projects of [null, undefined, Array(501).fill(draft.projects[0])]) {
    await assert.rejects(request("/admin/api/portal", auth, "PUT", signal, { ...draft, projects }), { status: 400 });
  }
  assert.deepEqual(await request("/admin/api/portal", auth), draft);
  draft.profile.name = "另一间工作室";
  const png =
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
  const upload = (body) => request("/admin/api/portal/images", auth, "POST", signal, body);
  await assert.rejects(upload({ png: "bad" }), { status: 400 });
  await assert.rejects(upload({ png, appId: "unknown" }), { status: 400 });
  await assert.rejects(upload({ png, appId: "docs", background: true }), { status: 400 });
  const background = (await upload({ png, background: true })).path;
  assert.match(background, /^\/_pagehub\/api\/portal\/images\/background-[a-f0-9]{64}\.png$/);
  await assert.rejects(request(background), { status: 404 });
  draft.profile.avatarPath = (await upload({ png })).path;
  assert.match(draft.profile.avatarPath, /^\/_pagehub\/api\/portal\/images\/avatar-/);
  const icon = await upload({ png, appId: draft.projects[1].appId });
  draft.projects[1].iconPath = icon.path;
  draft.projects[0].displayEnabled = false;
  const save = () => request("/admin/api/portal", auth, "PUT", signal, draft);
  for (const paths of [[draft.profile.avatarPath], [background,background], "bad"]) {
    draft.profile.backgroundPaths = paths;
    await assert.rejects(save(), { status: 400 });
  }
  draft.profile.backgroundPaths = [background, "/assets/sunrise.jpg"];
  assert.equal((await save()).revision, 2);
  await assert.rejects(save(), { status: 409 });
  const visible = await request("/_pagehub/api/portal");
  assert.equal(visible.profile.name, draft.profile.name);
  assert.equal(visible.profile.avatarPath, "data:image/png;base64," + png);
  assert.deepEqual(visible.profile.backgroundPaths, ["data:image/png;base64," + png, "/assets/sunrise.jpg"]);
  assert.equal(visible.projects[0].iconPath, "data:image/png;base64," + png);
  assert.equal(visible.projects.length, 9);

  const send = () =>
    request("/_pagehub/social/messages", "", "POST", signal, { content: "本页留言" });
  const sent = await send();
  await assert.rejects(send(), { status: 429, retryAfter: 15 });
  await request("/admin/api/social/messages/" + sent.id + "/delete", auth, "POST");
  await request("/admin/api/social/settings", auth, "PUT", signal, { enabled: false });
  await assert.rejects(send(), { status: 403 });
  assert.ok(
    !(await request("/_pagehub/social/messages")).messages.some((item) => item.id === sent.id),
  );
  const audit = await request("/admin/api/audit", auth);
  assert.ok(audit.some((item) => item.id === job.id));
  assert.ok(audit.some((item) => item.action === "portal.update"));
  assert.ok(audit.some((item) => item.action === "social.manage"));
  await runAction(board.id, "uninstall", auth, approval);
  assert.ok(!(await loadCatalog("", signal)).entries.some((app) => app.id === board.id));
  const updated = await request("/admin/api/portal", auth);
  assert.ok(!updated.projects.some((item) => item.appId === board.id));

  const preview = (change) => request("/admin/api/registrations/preview", auth, "POST", signal, { change });
  for (const type of ["static", "image", "compose", "node", "external", "external-compose", "managed-static", "managed-compose"]) {
    const id = "demo-" + type;
    const change = { id, mode: "create", type, name: "测试应用", path: "/" + id + "/" };
    const submit = (op, digest) => runAction(id, op, auth, { change, password: "demo", confirm_id: id, approved_plan_sha256: digest });
    if (type === "node") change.script = "start:prod";
    const plan = await preview(change);
    await assert.rejects(submit("register", "wrong"), { status: 409 });
    await submit("register", plan.sha256);
    if (type === "node") {
      assert.equal((await loadCatalog(auth, signal)).entries.find((a) => a.id === id).npmScript, "start:prod");
      const publicApp = (await loadCatalog("", signal)).entries.find((a) => a.id === id);
      assert.ok(!("npmScript" in publicApp));
      assert.ok(!("template" in publicApp));
      const link = new URL(publicApp.publicUrl, "https://example.org/");
      assert.equal(link.searchParams.get("project"), id);
      assert.deepEqual(Object.fromEntries(new URLSearchParams(link.hash.slice(1))), {
        name: change.name, path: change.path, kind: "node", startup: "always", description: "",
      });
    }
    await assert.rejects(preview(change), { status: 409 });
    change.mode = "replace";
    change.name = "编辑应用";
    change.visibility = "private";
    await submit("replace", (await preview(change)).sha256);
    const edited = (await loadCatalog(auth, signal)).entries.find((a) => a.id === id);
    assert.equal(edited.name, "编辑应用");
    assert.equal(edited.publicUrl, "?project=" + id + "#private");
    assert.ok(!(await loadCatalog("", signal)).entries.some((a) => a.id === id));
    if (type.startsWith("managed-")) await runAction(id, "uninstall", auth, { confirm_id: id, password: "demo" });
    else {
      change.mode = "remove";
      await submit("remove", (await preview(change)).sha256);
    }
    assert.ok(!(await loadCatalog(auth, signal)).entries.some((a) => a.id === id));
  }

  const service = { id: "new-service", mode: "create", type: "image", path: "/new-service/", name: "应用" };
  const input = ["test-user", "test-only-pass", ""];
  await assert.rejects(request("/admin/api/registrations/preview", auth, "POST", signal, {
    change: service, initialInput: input,
  }), { status: 400 });
  const firstStart = { change: service, confirm_id: service.id, password: "demo", approved_plan_sha256: (await preview(service)).sha256 };
  await assert.rejects(runAction(service.id, "register", auth, { ...firstStart, initialInput: ["abc\n"] }), { status: 400 });
  const cli = { ...service, type: "node", startup: "always", script: "serve" };
  const startup = await runAction(cli.id, "register", auth, { ...firstStart, change: cli, approved_plan_sha256: (await preview(cli)).sha256 });
  assert.equal(startup.terminal, true);
  const url = "/admin/api/jobs/" + startup.id + "/terminal";
  assert.match((await request(url, auth)).output, /用户名/);
  const reply = (seq, line) => request(url, auth, "POST", signal, { seq, line });
  assert.match((await reply(0, "name")).output, /密码/);
  await assert.rejects(reply(0, "retry"), { status: 409 });
  assert.equal((await reply(1, "test-only-pass")).state, "succeeded");
  await assert.rejects(reply(2, "late"), { status: 409 });
  assert.ok(!JSON.stringify(await request("/admin/api/audit", auth)).includes("test-only-pass"));
  assert.ok(!JSON.stringify(await loadCatalog(auth, signal)).includes("test-only-pass"));

  const hidden = { ...service, id: "private-image", path: "/private-image/", startup: "always", visibility: "private" };
  const privateJob = await runAction(hidden.id, "register", auth, {
    change: hidden, confirm_id: hidden.id, password: "demo", approved_plan_sha256: (await preview(hidden)).sha256,
  });
  assert.equal(privateJob.terminal, true);
  await assert.rejects(preview({ ...service, id: "reserved", path: hidden.path + "more/" }), { status: 409 });
  assert.equal((await request("/admin/api/jobs/" + privateJob.id + "/terminal", auth, "POST", signal,
    { line: "", seq: 0 })).state, "succeeded");
  const registered = (await loadCatalog(auth, signal)).entries.find((app) => app.id === hidden.id);
  assert.equal(registered.visibility, "private");
  assert.equal(registered.publicUrl, "?project=private-image#private");
  assert.ok(!(await loadCatalog("", signal)).entries.some((app) => app.id === hidden.id));
  await assert.rejects(request("/_pagehub/api/apps/private-image/status"), { status: 404 });
  await assert.rejects(preview({ ...service, id: "invalid", visibility: "other" }), { status: 400 });

  const existing = { id: "old-app", mode: "create", type: "external-compose", name: "旧工程", path: "/old-app/",
    project: "previous", directory: "/srv/previous", actions: ["start"] };
  const review = await preview(existing);
  assert.deepEqual(review.actions, ["start"]);
  assert.deepEqual(review.reviewFields, ["web.ports", "web.volumes"]);
  assert.ok(!JSON.stringify(review).includes(existing.directory));
  const approve = { change: existing, confirm_id: existing.id, password: "demo", approved_plan_sha256: review.sha256 };
  await assert.rejects(runAction(existing.id, "register", auth, approve), { status: 409 });
  await runAction(existing.id, "register", auth, { ...approve, reviewed: review.reviewFields });
  const limits = await preview({ ...existing, mode: "replace", project: undefined, directory: undefined, actions: [] });
  assert.deepEqual(limits.actions, []);
  assert.deepEqual(limits.reviewFields, review.reviewFields);
  const managed = { ...service, id: "web-board", type: "managed-compose", path: "/web-board/" };
  assert.equal((await preview(managed)).id, managed.id);
  for (const extra of [{ credentials: "test-only" }, { repository: "example/other" }]) {
    await assert.rejects(request("/admin/api/registrations/preview", auth, "POST", signal, {
      change: managed, ...extra,
    }), { status: 400 });
  }
  await assert.rejects(preview({ ...managed, archive: "uploaded" }), { status: 400 });

  const { createDemoApi } = await vite.ssrLoadModule("/dev/demo-api.ts");
  const fresh = createDemoApi({ example: true });
  const read = async (path) => (await fresh(path)).json();
  assert.equal((await read("/_pagehub/api/portal")).revision, 1);
  assert.equal((await read("/_pagehub/social/messages")).enabled, true);
  assert.equal((await read("/_pagehub/api/apps/notes/status")).state, "stopped");
  assert.equal((await read("/_pagehub/api/apps")).length, 10);
  await request(session + "/logout", auth, "POST");
  assert.deepEqual(await request(session), { expiresInMs: 0 });
  await assert.rejects(request("/admin/api/apps", auth), { status: 401 });
  const { csrf: freshCSRF } = await request(session, "", "POST", signal, { password: "demo" });
  const change = (currentPassword, newPassword) => request("/admin/api/password", freshCSRF, "POST", signal, { currentPassword, newPassword });
  await assert.rejects(change("0000", "test-new-password"), { status: 400 });
  await assert.rejects(change("demo", "short"), { status: 400 });
  await assert.rejects(change("demo", "密码测试一"), { status: 400 });
  await assert.rejects(change("demo", "1234🔒"), { status: 400 });
  await assert.rejects(change("demo", "界".repeat(86)), { status: 400 });
  assert.ok((await request(session)).expiresInMs > 0);
  await change("demo", "123456");
  assert.deepEqual(await request(session), { expiresInMs: 0 });
  await assert.rejects(change("demo", "test-new-password"), { status: 401 });
  assert.equal(fetch.mock.callCount(), 0);
});

test("联调入口模拟首次申领、材料缺失和过期确认", async (t) => {
  const vite = await createServer({ mode: "ui", server: { middlewareMode: true, hmr: false, ws: false, watch: null } });
  t.after(() => vite.close());
  const { createDemoApi } = await vite.ssrLoadModule("/dev/demo-api.ts");
  const api = createDemoApi();
  const session = await api("/admin/api/session", { method: "POST", body: JSON.stringify({ password: "mock" }) });
  const headers = { Cookie: session.headers.get("Set-Cookie"), "X-CSRF-Token": (await session.json()).csrf };
  const inspect = async () => (await api("/admin/api/certificate", { headers })).json();
  const status = await inspect();
  assert.equal(status.verified, false);
  assert.equal(status.can_renew, false);
  const issue = status.options.find(item => item.method === "cloudflare");
  assert.equal(issue.action, "cert-issue");
  assert.equal(status.options.find(item => item.method === "tencentcloud").needs_material, true);
  const submit = (extra = {}) => api("/admin/api/apps/self/cert-issue", {
    method: "POST", headers, body: JSON.stringify({
      password: "mock", confirm_id: "self", method: issue.method, approved_plan_sha256: issue.fingerprint, ...extra,
    }),
  });
  assert.equal((await submit({ token: "mock" })).status, 409);
  assert.equal((await submit({ method: "tencentcloud" })).status, 409);
  assert.equal((await submit()).status, 202);
  assert.equal((await submit()).status, 409);
  const issued = await inspect();
  assert.equal(issued.verified, true);
  assert.equal(issued.events[0].message, "证书签发成功");
  assert.ok(issued.options.every(item => item.action !== "cert-issue"));
});

test("示例支持任意静态子路径，正式构建不包含演示模块", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "pagehub-example-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  for (const mode of ["production", "example"]) {
    const outDir = join(root, mode);
    const result = await build({ mode, logLevel: "error", build: { outDir, emptyOutDir: true } });
    const assets = await readdir(join(outDir, "assets"));
    assert.ok(assets.includes("default-avatar.webp"));
    assert.ok(!assets.includes("avatar.webp"), "构建产物不应包含本地头像");
    const modules = result.output
      .filter((chunk) => chunk.type === "chunk")
      .flatMap((chunk) => chunk.moduleIds);
    assert.equal(
      modules.some((id) => id.endsWith("/dev/demo-api.ts")),
      mode === "example",
    );
    if (mode === "production") continue;
    const html = await readFile(join(outDir, "index.html"), "utf8");
    assert.doesNotMatch(html, /(?:src|href)="\//);
    assert.match(html, /src="\.\/assets\//);
    const files = await readdir(outDir, { recursive: true });
    for (const file of files) {
      assert.match(file.replaceAll("\\", "/"), /^(?:index\.html|favicon\.svg|assets(?:\/.*)?)$/);
      if (file.endsWith(".css"))
        assert.doesNotMatch(await readFile(join(outDir, file), "utf8"), /url\(["']?\//);
    }
  }
});
