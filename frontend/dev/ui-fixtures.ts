import type { Plugin } from "vite";
import { randomBytes } from "node:crypto";
import type { AppEntry, Job, MaintenanceAction } from "../src/models/app";
import { defaultPresentation, type Presentation } from "../src/models/presentation";

const maintenance: MaintenanceAction[] = [
  "backup", "restore", "update", "update-self", "rollback", "uninstall",
];

// 仅 dev:ui 使用，模拟接口不会进入生产构建。
export function uiFixtures(): Plugin {
  const apps: AppEntry[] = [
    {
      id: "docs",
      managed: true,
      commit: "a".repeat(40),
      driver: "managed-static",
      name: "项目文档",
      description: "想法、过程与使用指南",
      path: "/docs/",
      kind: "static",
      startup: "always",
      state: "healthy",
      actions: [],
      offlineReady: true,
    },
    {
      id: "studio",
      name: "创作工作台",
      description: "让下一个想法发生",
      path: "/studio/",
      kind: "compose",
      startup: "always",
      state: "healthy",
      actions: ["start", "stop", "restart"],
      offlineReady: true,
    },
    {
      id: "gallery",
      name: "影像档案",
      description: "日常片段的私人收藏",
      path: "/gallery/",
      kind: "static",
      startup: "always",
      state: "healthy",
      actions: [],
      offlineReady: true,
    },
    {
      id: "notes",
      name: "随手记",
      description: "留住转瞬即逝的灵感",
      path: "/notes/",
      kind: "image",
      startup: "manual",
      state: "stopped",
      actions: ["start", "stop", "restart"],
      offlineReady: true,
    },
    {
      id: "tools",
      name: "实用工具",
      description: "为小事做一些小工具",
      path: "/tools/",
      kind: "static",
      startup: "always",
      state: "healthy",
      actions: [],
      offlineReady: true,
    },
    {
      id: "lab",
      name: "实验室",
      description: "尚在生长的有趣尝试",
      path: "/lab/",
      kind: "compose",
      startup: "manual",
      state: "unknown",
      actions: ["start", "stop", "restart"],
      offlineReady: true,
    },
    {
      id: "archive",
      name: "旧作仓库",
      description: "回头看看走过的路",
      path: "/archive/",
      kind: "static",
      startup: "always",
      state: "healthy",
      actions: [],
      offlineReady: true,
    },
    {
      id: "read",
      name: "阅读清单",
      description: "值得花时间的文字",
      path: "/read/",
      kind: "image",
      startup: "manual",
      state: "unhealthy",
      actions: ["start", "stop", "restart"],
      offlineReady: true,
    },
  ];
  let settings = structuredClone(defaultPresentation);
  settings.revision = 1;
  settings.projects = apps.map((app, index) => ({
    id: app.id,
    appId: app.id,
    displayOrder: index,
    displayEnabled: true,
    titleOverride: "",
    keywords: [],
  }));
  const jobs = new Map<string, Job>();
  function submit(appId: string, action: Job["action"]) {
    const id = randomBytes(16).toString("hex");
    const now = new Date().toISOString();
    const job: Job = { id, app_id: appId, action, state: "queued", created_at: now, updated_at: now };
    jobs.set(id, {
      ...job, state: "succeeded",
      result: action === "backup" ? { backup: "演示备份收据" } : undefined,
    });
    if (jobs.size > 200) jobs.delete(jobs.keys().next().value!);
    return job;
  }
  const messages = [
    {
      id: "welcome",
      content: "你好，欢迎来到这个小小的数字空间。",
      created_at: new Date().toISOString(),
    },
  ];
  const streams = new Set<import("node:http").ServerResponse>();
  let lastSent = 0;
  let enabled = true;
  return {
    name: "pagehub-ui-fixtures",
    apply: "serve",
    configureServer(server) {
      server.httpServer?.on("close", () => {
        streams.forEach((stream) => stream.end());
        streams.clear();
      });
      server.middlewares.use(async (req, res, next) => {
        const url = req.url?.split("?")[0] || "";
        if (
          !/^\/(?:admin\/api|_pagehub\/api|_pagehub\/social)\//.test(url) &&
          url !== "/_pagehub/catalog.json"
        )
          return next();
        res.setHeader("Cache-Control", "no-store");
        if (url === "/_pagehub/social/events" && req.method === "GET") {
          res.writeHead(200, { "Content-Type": "text/event-stream" });
          res.write(": connected\n\n");
          streams.add(res);
          res.on("close", () => streams.delete(res));
          return;
        }
        let payload: Partial<Presentation> & Record<string, unknown> = {};
        if (req.method === "POST" || req.method === "PUT") {
          try {
            req.setEncoding("utf8");
            let raw = "";
            for await (const chunk of req) {
              raw += chunk;
              if (raw.length > 256 * 1024) throw new Error("请求过大");
            }
            payload = raw ? JSON.parse(raw) : {};
            if (!payload || typeof payload !== "object" || Array.isArray(payload))
              throw new Error("需要 JSON 对象");
          } catch {
            res.writeHead(400, { "Content-Type": "application/json" });
            res.end(JSON.stringify({ error: "请求格式无效" }));
            return;
          }
        }
        let body: unknown;
        let status = 200;
        const match = url.match(
          /^\/(?:admin|_pagehub)\/api\/apps\/([^/]+)\/([^/]+)$/,
        );
        const operation = maintenance.find((action) => action === match?.[2]);
        const get = req.method === "GET";
        const admin = url.startsWith("/admin/api/");
        const authorized = req.headers["x-csrf-token"] === "demo-session" ||
          /^Bearer .+/.test(req.headers.authorization ?? "");
        if (url === "/admin/api/session" && req.method === "POST") {
          if (typeof payload?.password === "string" && payload.password) body = { csrf: "demo-session" };
          else {
            status = 401;
            body = { error: "需要演示密码" };
          }
        } else if (admin && !authorized) {
          status = 401;
          body = { error: "需要管理员凭据" };
        } else if (get && url === "/_pagehub/api/health") body = { state: "healthy" };
        else if (get && url === "/_pagehub/social/health") body = { ok: true };
        else if (url === "/admin/api/session/logout" && req.method === "POST") {
          body = { ok: true };
        } else if (url === "/admin/api/portal" && req.method === "PUT") {
          const { revision, profile, projects, schemaVersion } = payload;
          if (schemaVersion !== 1 || !profile || typeof profile.name !== "string" ||
              !Array.isArray(projects) || projects.some((p) => typeof p?.appId !== "string")) {
            status = 400;
            body = { error: "展示配置格式无效" };
          } else if (revision !== settings.revision) {
            status = 409;
            body = { error: "展示配置已被修改，请重新加载" };
          } else {
            settings = { schemaVersion, profile, projects, revision: revision + 1 };
            body = settings;
          }
        } else if (get && url === "/admin/api/portal") body = settings;
        else if (get && url === "/_pagehub/api/portal") {
          body = { ...settings, projects: settings.projects.filter((p) => p.displayEnabled) };
        } else if (get && ["/admin/api/apps", "/_pagehub/api/apps", "/_pagehub/catalog.json"].includes(url)) {
          body = apps.map(({ managed, commit, driver, actions, ...app }) => ({
            ...app, state: "unknown", displayReady: true,
            actions: admin && managed ? ["start", "stop", "restart"] : actions,
            ...(admin && managed ? { managed, commit, driver } : {}),
          }));
        } else if (match) {
          const app =
            apps.find((item) => item.id === match[1]) ??
            (admin && match[1] === "self" && match[2] !== "status"
              ? { id: "self", path: "/", state: "healthy", actions: [], managed: true, kind: "platform" }
              : undefined);
          if (!app) {
            status = 404;
            body = { error: "应用不存在" };
          } else if (match[2] === "status" && req.method === "GET")
            body = { id: app.id, state: app.state, running: app.state === "healthy" || app.state === "unhealthy" };
          else if (!admin) {
            status = 404;
            body = { error: "演示接口不存在" };
          } else if (match[2] === "plan" && get && app.managed)
            body = {
              sha256: "demo-plan",
              changes: [
                {
                  id: app.id,
                  action: "update",
                  path: app.path,
                  current_commit: "a".repeat(40),
                  target_commit: "b".repeat(40),
                },
              ],
            };
          else if (req.method === "POST" && operation) {
            if (
              !app.managed || (app.id === "self") !== (operation === "update-self") ||
              (operation === "restore" && (app.kind !== "compose" || !payload.backup)) ||
              payload.confirm_id !== app.id ||
              typeof payload.password !== "string" || !payload.password ||
              ((operation === "update" || operation === "update-self") &&
                payload.approved_plan_sha256 !== "demo-plan")
            ) {
              status = 400;
              body = { error: "演示维护操作需要确认目标、密码与计划" };
            } else {
              status = 202;
              body = submit(app.id, operation);
            }
          } else if (
            req.method === "POST" &&
            app.id !== "self" &&
            (match[2] === "start" || match[2] === "stop" || match[2] === "restart") &&
            (app.managed || app.actions?.some((action) => action === match[2]))
          ) {
            app.state = match[2] === "stop" ? "stopped" : "healthy";
            status = 202;
            body = submit(app.id, match[2]);
          } else {
            status = 403;
            body = { error: "操作未授权" };
          }
        } else if (get && url === "/admin/api/audit") body = Array.from(jobs.values()).reverse();
        else if (get && url.startsWith("/admin/api/jobs/"))
          body = jobs.get(url.slice("/admin/api/jobs/".length));
        else if (get && url === "/_pagehub/social/messages")
          body = { messages, enabled };
        else if (url === "/_pagehub/social/messages" && req.method === "POST") {
          const content = typeof payload?.content === "string" ? payload.content.replace(/\p{Cc}/gu, "").trim() : "";
          if (!content || Array.from(content).length > 100) {
            status = 400;
            body = { error: "弹幕长度须为 1–100 个字符" };
          } else if (!enabled) {
            status = 403;
            body = { error: "弹幕发布已暂停" };
          } else if (Date.now() - lastSent < 15000) {
            status = 429;
            res.setHeader("Retry-After", "15");
            body = { error: "每 15 秒只能发送一条有效弹幕" };
          } else {
            status = 201;
            lastSent = Date.now();
            const message = {
              id: String(Date.now()),
              content,
              created_at: new Date().toISOString(),
            };
            messages.unshift(message);
            if (messages.length > 50) messages.pop();
            streams.forEach((stream) =>
              stream.write(
                `event: message\ndata: ${JSON.stringify(message)}\n\n`,
              ),
            );
            body = message;
          }
        } else if (url === "/admin/api/social/settings" && req.method === "PUT" && typeof payload.enabled === "boolean") {
          enabled = payload.enabled;
          streams.forEach((stream) =>
            stream.write(
              `event: settings\ndata: ${JSON.stringify({ enabled })}\n\n`,
            ),
          );
          body = { enabled };
        } else if (req.method === "POST" && /^\/admin\/api\/social\/messages\/[^/]+\/delete$/.test(url)) {
          const id = url.split("/").at(-2)!;
          const index = messages.findIndex((message) => message.id === id);
          if (index < 0) {
            status = 404;
            body = { error: "弹幕不存在" };
          } else {
            messages.splice(index, 1);
            streams.forEach((stream) =>
              stream.write(`event: delete\ndata: ${id}\n\n`),
            );
            body = { ok: true };
          }
        }
        if (!body) {
          status = 404;
          body = { error: "演示接口不存在" };
        }
        res.writeHead(status, {
          "Content-Type": "application/json; charset=utf-8",
        });
        res.end(JSON.stringify(body));
      });
    },
  };
}
