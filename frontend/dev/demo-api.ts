import { appType, applicationTypes } from "../src/features/admin/applications";
import { registrationAction, type Registration } from "../src/features/admin/registration";
import { draftKey } from "../src/features/admin/project-order";
import type { AppEntry, Job, MaintenanceAction } from "../src/models/app";
import {
  defaultPresentation,
  imagePrefix,
  type ImageUpload,
  type Presentation,
} from "../src/models/presentation";

const maintenance: MaintenanceAction[] = [
  "backup",
  "restore",
  "update",
  "update-self",
  "rollback",
  "uninstall",
];

type Payload = Partial<Presentation & ImageUpload> & Record<string, unknown>;
type Audit = Omit<Job, "action"> & {
  action: Job["action"] | "portal.update" | "portal.image" | "social.manage";
};

const uploadPath = "/admin/api/portal/images";
export function bodyLimit(url: string) {
  return url === uploadPath ? 2 * 1024 * 1024 : 256 * 1024;
}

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
      driver: "node",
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
  const uploads = new Map<string, ImageUpload>();
  const images = new Set([
    settings.profile.avatarPath,
    "/assets/projects/travel-diary.svg",
    "/assets/projects/whalgebra.svg",
  ]);
  function validImage(path: string, appId?: string) {
    if (uploads.has(path)) return uploads.get(path)?.appId === appId;
    return example ? images.has(path) : path?.startsWith("/assets/");
  }
  // Pages 没有图片服务器，在公开预览里用当前标签页中的图片替换地址。
  function publicImage(path?: string) {
    const image = path && example ? uploads.get(path) : undefined;
    return image ? "data:image/png;base64," + image.png : path;
  }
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
    if (jobs.size > 5000) jobs.delete(jobs.keys().next().value!);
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
  const privateApps = new Set<string>();
  function unregister(app: AppEntry) {
    apps.splice(apps.indexOf(app), 1);
    const remaining = settings.projects.filter((project) => project.appId !== app.id);
    if (remaining.length !== settings.projects.length) {
      settings.projects = remaining.map((project, displayOrder) => ({ ...project, displayOrder }));
      settings.revision++;
    }
    privateApps.delete(app.id);
    previousCommits.delete(app.id);
  }
  const previousCommits = new Map<string, string>();

  return async function handle(url: string, init: RequestInit = {}): Promise<Response> {
    init.signal?.throwIfAborted();
    const method = init.method ?? "GET";
    const get = method === "GET";
    const params = new URLSearchParams(url.split("?")[1] || "");
    url = url.split("?")[0];
    const admin = url.startsWith("/admin/api/");
    const headers = new Headers(init.headers);
    let payload: Payload = {};
    if (init.body) {
      try {
        if (typeof init.body !== "string" || init.body.length > bodyLimit(url))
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

    if (method === "POST" && url === "/admin/api/archives/discard") return Response.json({ ok: true });
    if (method === "POST" && ["/admin/api/registrations/preview", "/admin/api/registrations/apply"].includes(url)) {
      const c = payload.change as Registration;
      if (!c || !/^[a-z][a-z0-9-]{1,47}$/.test(c.id) || ["self", "pagehub"].includes(c.id)
        || !Object.hasOwn(applicationTypes, c.type) || !Object.hasOwn(registrationAction, c.mode))
        return failure(400, "请检查应用 ID、类型和操作");
      const current = apps.find((a) => a.id === c.id);
      const remove = c.mode === "remove";
      if ((c.mode === "create") === !!current) return failure(409, current ? "此应用 ID 已登记" : "应用不存在");
      if (current && (appType(current) !== c.type || (remove && current.managed)))
        return failure(409, "不能改变应用类型，托管项目请使用卸载");
      const name = remove ? current!.name : c.name?.trim();
      const path = remove ? current!.path : c.path;
      if (!name || !path || !/^\/(?:[\w-]+\/)+$/.test(path) || /^\/(?:admin|_pagehub|healthz)\//.test(path))
        return failure(400, "请检查应用名称和访问路径");
      if (!remove && apps.some((a) => a !== current && (path.startsWith(a.path) || a.path.startsWith(path))))
        return failure(409, "访问路径与已登记的应用冲突");
      const kind = c.type === "managed-static" ? "static"
        : ["managed-compose", "node"].includes(c.type) ? "compose" : c.type as AppEntry["kind"];
      const managed = c.type.startsWith("managed-");
      const actions: AppEntry["actions"] = managed || ["compose", "image", "external-compose"].includes(kind)
        ? ["start", "stop", "restart"] : [];
      const startup = remove ? current!.startup : c.startup ?? "always";
      const visibility = remove ? (privateApps.has(c.id) ? "private" : "public") : c.visibility ?? "public";
      const bytes = new TextEncoder().encode(JSON.stringify([c, current, visibility]));
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
      const sha256 = Array.from(digest, (n) => n.toString(16).padStart(2, "0")).join("");
      const reviewFields = c.type === "external-compose" && (c.project || c.actions) && !remove ? ["web.ports", "web.volumes"] : [];
      if (reviewFields.length) actions.splice(0, actions.length, ...(c.actions || []));
      const answers = payload.initialInput;
      if (answers !== undefined && (url.endsWith("/preview") || c.mode !== "create" || startup !== "always" ||
          !["image", "compose", "node"].includes(c.type) || !Array.isArray(answers) || !answers.length || answers.length > 16 ||
          answers.some(row => typeof row !== "string" || /[\r\n\x00]/.test(row)) ||
          new TextEncoder().encode(answers.join("\n")).length >= 4096))
        return failure(400, "请检查首次启动输入");
      if (payload.diaryPassword !== undefined && (url.endsWith("/preview") || c.mode !== "create" ||
          c.type !== "managed-compose" || !/^[0-9]{6}$/.test(String(payload.diaryPassword))))
        return failure(400, "日记初始化口令无效");
      if (url.endsWith("/preview"))
        return Response.json({ id: c.id, name, path, actions, startup, visibility, sha256, version: c.version || "示例版本",
          reviewFields, configSha256: reviewFields.length ? sha256 : undefined });
      if (JSON.stringify(payload.reviewed ?? []) !== JSON.stringify(reviewFields))
        return failure(409, "请逐项确认既有工程权限");
      if (payload.confirm_id !== c.id || !payload.password || payload.approved_plan_sha256 !== sha256)
        return failure(409, "请重新核对应用 ID、密码和计划");
      if (remove) unregister(current!);
      else {
        const next: AppEntry = {
          ...current, id: c.id, name, path, kind, managed, actions, startup,
          description: c.description, offlineReady: visibility === "public",
          npmScript: c.type === "node" ? c.script ?? "start" : undefined,
          driver: c.type === "node" || managed ? c.type : undefined,
          state: startup === "always" ? "healthy" : current?.state ?? "stopped",
          ...(managed ? { commit: current?.commit || sha256.slice(0, 40) } : {}),
        };
        // 新标签页没有当前演示目录，只传预览需要的公开文字，避免把管理字段带入链接。
        if (example) {
          const preview = visibility === "private" ? "private" : new URLSearchParams({
            name, path, kind: c.type, startup, description: next.description ?? "",
          });
          next.publicUrl = "?project=" + c.id + "#" + preview;
        }
        if (visibility === "private") privateApps.add(c.id);
        else privateApps.delete(c.id);
        if (current) apps.splice(apps.indexOf(current), 1, next);
        else apps.unshift(next);
      }
      return record(c.id, registrationAction[c.mode], { result: { plan_sha256: sha256 } });
    }

    if (url === uploadPath && method === "POST") {
      const { appId, png } = payload;
      if (appId !== undefined && !apps.some((app) => app.id === appId))
        return failure(400, "项目暂不可展示");
      if (typeof png !== "string" || !png.startsWith("iVBORw0KGgo"))
        return failure(400, "图片格式无效");
      try {
        const data = Uint8Array.from(atob(png), (char) => char.charCodeAt(0));
        const header = new DataView(data.buffer);
        const limit = appId ? 256 : 512;
        if ([header.getUint32(16), header.getUint32(20)].some((size) => !size || size > limit))
          return failure(400, "图片尺寸无效");
        const digest = await crypto.subtle.digest("SHA-256", data);
        const hash = Array.from(new Uint8Array(digest), (n) =>
          n.toString(16).padStart(2, "0"),
        ).join("");
        const path = imagePrefix + (appId ? "project-" + appId : "avatar") + "-" + hash + ".png";
        uploads.set(path, { appId, png });
        record("portal", "portal.image");
        return Response.json({ path }, { status: 201 });
      } catch {
        return failure(400, "图片内容无效");
      }
    }
    if (get && (url.startsWith(imagePrefix) || url.startsWith(uploadPath + "/"))) {
      const path = admin ? imagePrefix + url.slice(uploadPath.length + 1) : url;
      const image = uploads.get(path);
      const shown =
        settings.profile.avatarPath === path ||
        settings.projects.some((p) => p.iconPath === path && (p.displayEnabled || admin));
      if (!image || !shown) return failure(404, "图片不存在");
      if (admin) return Response.json({ png: image.png });
      return new Response(
        Uint8Array.from(atob(image.png), (c) => c.charCodeAt(0)),
        {
          headers: { "Content-Type": "image/png", "X-Content-Type-Options": "nosniff" },
        },
      );
    }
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
      if (
        !profile.name.trim() ||
        !validImage(profile.avatarPath) ||
        projects.some((p) => p.iconPath && !validImage(p.iconPath, p.appId))
      )
        return failure(400, "请检查显示名称、头像和项目图标");
      const next = { schemaVersion, profile, projects, revision: revision + 1 };
      if (draftKey(settings) === draftKey(next)) return Response.json(settings);
      settings = next;
      record("portal", "portal.update");
      return Response.json(settings);
    }
    if (get && url === "/admin/api/portal") return Response.json(settings);
    if (get && url === "/_pagehub/api/portal")
      return Response.json({
        ...settings,
        profile: { ...settings.profile, avatarPath: publicImage(settings.profile.avatarPath) },
        projects: settings.projects
          .filter((p) => p.displayEnabled && !privateApps.has(p.appId) && apps.some((a) => a.id === p.appId))
          .map((p) => ({ ...p, iconPath: publicImage(p.iconPath) })),
      });
    if (get && ["/admin/api/apps", "/_pagehub/api/apps", "/_pagehub/catalog.json"].includes(url)) {
      return Response.json(
        apps.filter((a) => admin || !privateApps.has(a.id)).map(({ managed, commit, driver, image, npmScript, actions, ...app }) => ({
          ...app,
          state: "unknown",
          displayReady: !privateApps.has(app.id),
          actions: admin && managed ? ["start", "stop", "restart"] : actions,
          ...(admin ? { managed, commit, driver, image, npmScript, visibility: privateApps.has(app.id) ? "private" : "public" } : {}),
        })),
      );
    }

    const match = url.match(/^\/(?:admin|_pagehub)\/api\/apps\/([^/]+)\/([^/]+)$/);
    if (match) {
      const [, id, action] = match;
      const app = apps.find((item) => item.id === id);
      if (action === "status" && get && app && (admin || !privateApps.has(id)))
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
          unregister(app);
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
    if (get && (url === "/admin/api/social/messages" || (url === "/admin/api/audit" && params.size))) {
      const limit = Number(params.get("limit") ?? 20);
      const page = Number(params.get("page") ?? 1);
      const q = params.get("q")?.trim().toLowerCase() ?? "";
      const days = Number(params.get("days") ?? 0);
      if (!Number.isInteger(limit) || limit < 1 || limit > 100 || !Number.isInteger(page) || page < 1 ||
          !Number.isInteger(days) || days < 0 || days > 3650 || Array.from(q).length > 200)
        return failure(400, "筛选条件无效");
      const start = (page - 1) * limit;
      const recent = (date?: string) => !days || (date && Date.parse(date) >= Date.now() - 86400000 * days);
      if (url === "/admin/api/social/messages") {
        const rows = messages.filter((m) => recent(m.created_at) && [m.content, m.id].some(v => v.toLowerCase().includes(q)));
        if (params.get("order") === "old") rows.reverse();
        return Response.json({ messages: rows.slice(start, start + limit), total: rows.length, enabled });
      }
      const rows = Array.from(jobs.values()).reverse().filter((job) =>
        recent(job.created_at) && (!params.get("state") || job.state === params.get("state")) &&
        (!params.get("action") || job.action === params.get("action")) &&
        [job.id, job.action, job.app_id, job.actor, job.error, job.commit, job.result?.request_id, job.result?.commit, job.result?.backup, job.result?.plan_sha256]
          .join(" ").toLowerCase().includes(q));
      return Response.json({ jobs: rows.slice(start, start + limit), total: rows.length, partial: false });
    }
    if (get && url === "/admin/api/audit")
      return Response.json(Array.from(jobs.values()).reverse().slice(0, 200));
    if (get && url.startsWith("/admin/api/jobs/")) {
      const job = jobs.get(url.slice("/admin/api/jobs/".length));
      if (job) return Response.json(job);
    }
    if (get && url === "/_pagehub/social/messages") return Response.json({ messages: messages.slice(0, 50), enabled });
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
      if (messages.length > 5000) messages.pop();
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
