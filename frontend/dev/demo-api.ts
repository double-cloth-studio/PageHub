import type { AppEntry, Job, MaintenanceAction } from "../src/models/app";
import { defaultPresentation, type Presentation } from "../src/models/presentation";

const maintenance: MaintenanceAction[] = [
  "backup",
  "restore",
  "update",
  "update-self",
  "rollback",
  "uninstall",
];

type Payload = Partial<Presentation> & Record<string, unknown>;
type Audit = Omit<Job, "action"> & { action: Job["action"] | "portal.update" | "social.manage" };

function failure(status: number, error: string) {
  return Response.json({ error }, { status });
}

// dev:ui 每个服务器一份，静态示例每个标签页一份。只接收客户端序列化后的 JSON。
export function createDemoApi({
  example = false,
  emit,
}: {
  example?: boolean;
  emit?: (event: string, data: string) => void;
} = {}) {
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
  if (example) {
    apps.unshift(
      {
        id: "travel-diary",
        name: "Travel Diary",
        description: "用照片和日记记录每一段旅程",
        path: "/diary/",
        iconPath: "/assets/projects/travel-diary.svg",
        managed: true,
        driver: "managed-compose",
        commit: "c".repeat(40),
        kind: "compose",
        startup: "always",
        state: "healthy",
        actions: ["start", "stop", "restart"],
        offlineReady: true,
      },
      {
        id: "whalgebra",
        name: "Whalgebra",
        description: "在浏览器里完成日常计算与数学运算",
        path: "/calc/",
        iconPath: "/assets/projects/whalgebra.svg",
        managed: true,
        driver: "managed-static",
        commit: "d".repeat(40),
        kind: "static",
        startup: "always",
        state: "healthy",
        actions: [],
        offlineReady: true,
      },
    );
    // 保留展示和搜索用的应用路径，访问链接指向同一静态目录下的路由说明。
    for (const app of apps) app.publicUrl = "?project=" + encodeURIComponent(app.id);
  }
  let settings = structuredClone(defaultPresentation);
  const images = new Set([settings.profile.avatarPath, ...apps.map((app) => app.iconPath)]);
  settings.revision = 1;
  settings.projects = apps.map((app, index) => ({
    id: app.id,
    appId: app.id,
    displayOrder: index,
    displayEnabled: true,
    titleOverride: "",
    keywords: [],
  }));
  const jobs = new Map<string, Audit>();
  function record(appId: string, action: Audit["action"], details: Partial<Job> = {}) {
    const id = crypto.randomUUID().replaceAll("-", "");
    const now = new Date().toISOString();
    const job: Audit = {
      id,
      app_id: appId,
      action,
      state: "queued",
      created_at: now,
      updated_at: now,
    };
    jobs.set(id, { ...job, ...details, state: "succeeded" });
    if (jobs.size > 200) jobs.delete(jobs.keys().next().value!);
    return Response.json(job, { status: 202 });
  }

  const messages = [
    {
      id: "welcome",
      content: "你好，欢迎来到这个小小的数字空间。",
      created_at: new Date().toISOString(),
    },
  ];
  if (example) {
    messages.push(
      {
        id: "search",
        content: "在项目空间按 /，试试搜索「日记」。",
        created_at: new Date(Date.now() - 60_000).toISOString(),
      },
      {
        id: "admin",
        content: "在管理演示里启动「随手记」，回来看看服务状态吧。",
        created_at: new Date(Date.now() - 120_000).toISOString(),
      },
    );
    record("travel-diary", "backup", { result: { backup: "diary-example" } });
  }
  let lastSent = 0;
  let enabled = true;
  const platform = {
    id: "self",
    path: "/",
    managed: true,
    kind: "platform",
    commit: "a".repeat(40),
  };
  const previousCommits = new Map<string, string>();

  return async function handle(url: string, init: RequestInit = {}): Promise<Response> {
    init.signal?.throwIfAborted();
    const method = init.method ?? "GET";
    const get = method === "GET";
    const admin = url.startsWith("/admin/api/");
    const headers = new Headers(init.headers);
    let payload: Payload = {};
    if (init.body) {
      try {
        if (typeof init.body !== "string" || init.body.length > 256 * 1024)
          return failure(400, "请求格式无效");
        payload = JSON.parse(init.body);
        if (!payload || typeof payload !== "object" || Array.isArray(payload))
          return failure(400, "请求格式无效");
      } catch {
        return failure(400, "请求格式无效");
      }
    }
    if (url === "/admin/api/session" && method === "POST") {
      if (typeof payload.password !== "string" || !payload.password)
        return failure(401, "需要演示密码");
      return Response.json({ csrf: "demo-session" });
    }
    if (
      admin &&
      headers.get("X-CSRF-Token") !== "demo-session" &&
      !/^Bearer .+/.test(headers.get("Authorization") ?? "")
    )
      return failure(401, "需要管理员凭据");
    if (get && url === "/_pagehub/api/health") return Response.json({ state: "healthy" });
    if (get && url === "/_pagehub/social/health") return Response.json({ ok: true });
    if (url === "/admin/api/session/logout" && method === "POST")
      return Response.json({ ok: true });

    if (url === "/admin/api/portal" && method === "PUT") {
      const { revision, profile, projects, schemaVersion } = payload;
      if (
        schemaVersion !== 1 ||
        !profile ||
        typeof profile.name !== "string" ||
        !Array.isArray(projects) ||
        projects.some((p) => typeof p?.appId !== "string")
      )
        return failure(400, "展示配置格式无效");
      if (revision !== settings.revision) return failure(409, "展示配置已被修改，请重新加载");
      if (example) {
        if (
          !profile.name.trim() ||
          !profile.avatarPath ||
          !images.has(profile.avatarPath) ||
          projects.some((project) => project.iconPath && !images.has(project.iconPath))
        )
          return failure(400, "请填写显示名称，并使用示例自带的头像和项目图标");
      }
      settings = { schemaVersion, profile, projects, revision: revision + 1 };
      record("portal", "portal.update");
      return Response.json(settings);
    }
    if (get && url === "/admin/api/portal") return Response.json(settings);
    if (get && url === "/_pagehub/api/portal")
      return Response.json({
        ...settings,
        projects: settings.projects.filter((p) => p.displayEnabled),
      });
    if (get && ["/admin/api/apps", "/_pagehub/api/apps", "/_pagehub/catalog.json"].includes(url)) {
      return Response.json(
        apps.map(({ managed, commit, driver, image, actions, ...app }) => ({
          ...app,
          state: "unknown",
          displayReady: true,
          actions: admin && managed ? ["start", "stop", "restart"] : actions,
          ...(admin && managed ? { managed, commit, driver, image } : {}),
        })),
      );
    }

    const match = url.match(/^\/(?:admin|_pagehub)\/api\/apps\/([^/]+)\/([^/]+)$/);
    if (match) {
      const [, id, action] = match;
      const app = apps.find((item) => item.id === id);
      if (action === "status" && get && app)
        return Response.json({
          id,
          state: app.state,
          running: app.state === "healthy" || app.state === "unhealthy",
        });
      const target = admin && id === "self" && action !== "status" ? platform : app;
      if (!admin || !target) return failure(404, "应用不存在");
      const change = {
        id,
        action: "update",
        path: target.path,
        current_commit: target.commit,
        target_commit: (target.commit === "b".repeat(40) ? "a" : "b").repeat(40),
      };
      if (action === "plan" && get && target.managed)
        return Response.json({ sha256: "demo-plan", changes: [change] });
      const operation = maintenance.find((item) => item === action);
      if (method === "POST" && operation) {
        const updating = operation === "update" || operation === "update-self";
        if (
          !target.managed ||
          (id === "self") !== (operation === "update-self") ||
          (operation === "restore" && (target.kind !== "compose" || !payload.backup)) ||
          payload.confirm_id !== id ||
          typeof payload.password !== "string" ||
          !payload.password ||
          (updating && payload.approved_plan_sha256 !== "demo-plan")
        )
          return failure(400, "演示维护操作需要确认目标、密码与计划");
        if (updating || operation === "rollback") {
          if (operation === "rollback") {
            change.action = "rollback";
            change.target_commit = previousCommits.get(id) ?? "0".repeat(40);
          }
          if (target.commit) previousCommits.set(id, target.commit);
          target.commit = change.target_commit;
          return record(id, operation, { changes: [change], commit: target.commit });
        }
        if (operation === "backup")
          return record(id, operation, {
            result: { backup: id === "travel-diary" ? "diary-example" : id + "-example" },
          });
        if (operation === "uninstall" && app) {
          apps.splice(apps.indexOf(app), 1);
          settings.projects = settings.projects.filter((project) => project.appId !== id);
          settings.revision++;
        }
        return record(id, operation);
      }
      if (
        method === "POST" &&
        app &&
        (action === "start" || action === "stop" || action === "restart") &&
        (app.managed || app.actions?.includes(action))
      ) {
        app.state = action === "stop" ? "stopped" : "healthy";
        return record(id, action);
      }
      return failure(403, "操作未授权");
    }
    if (get && url === "/admin/api/audit")
      return Response.json(Array.from(jobs.values()).reverse());
    if (get && url.startsWith("/admin/api/jobs/")) {
      const job = jobs.get(url.slice("/admin/api/jobs/".length));
      if (job) return Response.json(job);
    }
    if (get && url === "/_pagehub/social/messages") return Response.json({ messages, enabled });
    if (url === "/_pagehub/social/messages" && method === "POST") {
      const content =
        typeof payload.content === "string" ? payload.content.replace(/\p{Cc}/gu, "").trim() : "";
      if (!content || Array.from(content).length > 100)
        return failure(400, "弹幕长度须为 1–100 个字符");
      if (!enabled) return failure(403, "弹幕发布已暂停");
      if (Date.now() - lastSent < 15000)
        return Response.json(
          { error: "每 15 秒只能发送一条有效弹幕" },
          {
            status: 429,
            headers: { "Retry-After": "15" },
          },
        );
      lastSent = Date.now();
      const message = { id: String(lastSent), content, created_at: new Date().toISOString() };
      messages.unshift(message);
      if (messages.length > 50) messages.pop();
      emit?.("message", JSON.stringify(message));
      return Response.json(message, { status: 201 });
    }
    if (
      url === "/admin/api/social/settings" &&
      method === "PUT" &&
      typeof payload.enabled === "boolean"
    ) {
      enabled = payload.enabled;
      emit?.("settings", JSON.stringify({ enabled }));
      record("social", "social.manage");
      return Response.json({ enabled });
    }
    if (method === "POST" && /^\/admin\/api\/social\/messages\/[^/]+\/delete$/.test(url)) {
      const id = url.split("/").at(-2)!;
      const index = messages.findIndex((message) => message.id === id);
      if (index < 0) return failure(404, "弹幕不存在");
      messages.splice(index, 1);
      emit?.("delete", id);
      record("social", "social.manage");
      return Response.json({ ok: true });
    }
    return failure(404, "演示接口不存在");
  };
}
