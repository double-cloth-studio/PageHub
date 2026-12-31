import { appType, applicationTypes } from "../src/features/admin/applications";
import { newPasswordProblem } from "../src/features/admin/password";
import { registrationAction, type Registration } from "../src/features/admin/registration";
import { draftKey } from "../src/features/admin/project-order";
import { githubProblem, sourceSpec } from "../src/features/admin/registration-form";
import type { AppEntry, CertificateOption, GitHubSource, GitHubVersion, Job, MaintenanceAction } from "../src/models/app";
import {
  defaultBackgrounds,
  maxBackgrounds,
  maxProjects,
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
      github: { kind: "git", repository: "example/gallery", ref: "main", directory: "dist",
        revision: "2ba8d1c876e069482c6c88bb48d2d015ff29ac4a", sha256: "a".repeat(64) },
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
      github: { kind: "ghcr", repository: "example/notes", ref: "stable",
        revision: "sha256:" + "d".repeat(64), sha256: "d".repeat(64) },
      template: { port: "8080", health: "/", routeMode: "strip_prefix" },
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
        id: "team-board",
        name: "团队看板",
        description: "跟进协作任务和项目进度",
        path: "/team-board/",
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
        id: "design-guide",
        name: "设计手册",
        description: "查阅常用配色和排版规范",
        path: "/design-guide/",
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
  const remoteFiles = new Map<string, GitHubVersion>();
  const uploads = new Map<string, ImageUpload>();
  const images = new Set([
    settings.profile.avatarPath,
    ...defaultBackgrounds,
  ]);
  function validImage(path: string, appId?: string, background = false) {
    if (typeof path !== "string") return false;
    const image = uploads.get(path);
    if (image) return !!image.background === background && image.appId === appId;
    return example ? images.has(path) : /^\/assets\/[\w./-]+\.[a-z0-9]+$/i.test(path) && !path.includes("..");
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
  const terminals = new Map<string, { path: string; output: string; step: number; complete: () => void }>();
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
    if (details.terminal) job.terminal = true;
    jobs.set(id, { ...job, ...details, state: job.terminal ? "running" : "succeeded" });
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
        content: "在项目空间按 /，试试搜索「看板」。",
        created_at: new Date(Date.now() - 60_000).toISOString(),
      },
      {
        id: "admin",
        content: "在「项目管理」里启动「随手记」，回来看看服务状态吧。",
        created_at: new Date(Date.now() - 120_000).toISOString(),
      },
    );
    const service = apps.find((app) => app.driver === "managed-compose");
    if (service) record(service.id, "backup", { result: { backup: service.id + "-example" } });
  }
  const hiddenMessages = new Set<string>();
  let lastSent = 0;
  let enabled = true;
  let issuedAt = example ? Date.now() - 78 * 86400000 : 0;
  let renewedAt = 0;
  const certEvents = issuedAt ? [
    { at: new Date(issuedAt).toISOString(), message: "证书签发成功" },
    { at: new Date(issuedAt - 42000).toISOString(), message: "开始申请证书" },
  ] : [];
  let certMethod: CertificateOption["method"] = "cloudflare";
  let certRevision = 1;
  const certFingerprint = (index: number) => (certRevision * 16 + index).toString(16).padStart(64, "0");
  function certOptions() {
    const options: CertificateOption[] = [];
    for (const method of ["sakura", "cloudflare", "alidns", "tencentcloud", "import"] as const) {
      if (method === certMethod && issuedAt) continue;
      const action = !issuedAt && method !== "sakura" && method !== "import" ? "cert-issue" : "cert-switch";
      options.push(method === "tencentcloud"
        ? { method, action, needs_material: true, reason: "请先在部署主机准备证书材料" }
        : { method, action, fingerprint: certFingerprint(options.length + 1) });
    }
    return options;
  }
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
  const sessions = new Map<string, { csrf: string; expires: number }>();
  const week = 7 * 24 * 60 * 60 * 1000;
  // 静态示例没有后端，只记住演示截止时间。浏览器禁用存储时退回标签页内存。
  let exampleExpires = 0;
  function exampleExpiry(value?: number) {
    if (value !== undefined) exampleExpires = value;
    try {
      const key = "pagehub-example-until:" + location.pathname;
      if (value === undefined) return Number(localStorage.getItem(key));
      if (value) localStorage.setItem(key, String(value));
      else localStorage.removeItem(key);
    } catch {
      return exampleExpires;
    }
    return exampleExpires;
  }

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
      if (example) {
        if (payload.password === "0000") return failure(401, "密码错误，请重试");
        exampleExpiry(Date.now() + week);
        return Response.json({ csrf: "demo-session" });
      }
      const id = crypto.randomUUID();
      const csrf = crypto.randomUUID();
      sessions.set(id, { csrf, expires: Date.now() + week });
      return Response.json({ csrf }, {
        headers: { "Set-Cookie": `pagehub_demo=${id}; Path=/admin/api; HttpOnly; SameSite=Strict; Max-Age=604800` },
      });
    }
    const id = headers.get("Cookie")?.match(/(?:^|;\s*)pagehub_demo=([^;]+)/)?.[1] ?? "";
    const session = example && admin
      ? { csrf: "demo-session", expires: exampleExpiry() }
      : sessions.get(id);
    const expiresInMs = session ? Math.max(0, session.expires - Date.now()) : 0;
    const csrf = expiresInMs > 0 ? session?.csrf : undefined;
    if (url === "/admin/api/session" && get) return Response.json({ expiresInMs });
    if (url === "/admin/api/session/restore" && method === "POST")
      return Response.json({ csrf: csrf ?? "" });
    if (admin && (!csrf || headers.get("X-CSRF-Token") !== csrf))
      return failure(401, "请登录后再试");
    if (url === "/admin/api/password" && method === "POST") {
      const { currentPassword, newPassword } = payload;
      if (typeof currentPassword !== "string" || !currentPassword || typeof newPassword !== "string")
        return failure(400, "请输入当前密码和新密码");
      if (currentPassword === "0000") return failure(400, "密码错误，请重试");
      const problem = newPasswordProblem(newPassword);
      if (problem) return failure(400, problem);
      if (currentPassword === newPassword) return failure(400, "新密码不能与当前密码相同");
      // 演示只模拟会话失效，不存储输入的密码。
      sessions.clear();
      if (example) exampleExpiry(0);
      return Response.json({ ok: true }, example ? {} : {
        headers: { "Set-Cookie": "pagehub_demo=; Path=/admin/api; HttpOnly; SameSite=Strict; Max-Age=0" },
      });
    }
    if (get && url === "/_pagehub/api/health") return Response.json({ state: "healthy" });
    if (get && url === "/_pagehub/social/health") return Response.json({ ok: true });
    if (url === "/admin/api/session/logout" && method === "POST") {
      if (example) {
        exampleExpiry(0);
        return Response.json({ ok: true });
      }
      sessions.delete(id);
      return Response.json({ ok: true }, {
        headers: { "Set-Cookie": "pagehub_demo=; Path=/admin/api; HttpOnly; SameSite=Strict; Max-Age=0" },
      });
    }

    if (method === "POST" && url === "/admin/api/archives/discard") {
      remoteFiles.delete(String(payload.token));
      return Response.json({ ok: true });
    }
    if (method === "POST" && url === "/admin/api/github/resolve") {
      const g = payload.source as GitHubSource;
      const type = payload.type as Registration["type"];
      if (!g || githubProblem(g,type)) return failure(400,"请核对 GitHub 来源");
      const token = crypto.randomUUID();
      const sha256 = "ba25fdd127ae59c10cd1144fd05183e3064037191bfa0ceadcb19dc8ba9023e7";
      const revision = g.kind === "release" ? g.ref || "v1.2.0" : g.kind === "git" ? sha256.slice(0,40) : "sha256:" + sha256;
      const github = { ...sourceSpec(g), revision, sha256, filename: g.asset?.replace("*", revision) };
      remoteFiles.set(token,github);
      return Response.json({ token, github, sha256, bytes: 125440,
        ...(g.package && { kind: type, id: g.repository.split("/").pop()!.toLowerCase() }),
        ...(type === "node" && { scripts: ["dev","start","start:prod"] }),
        ...(g.kind === "ghcr" && { image: "ghcr.io/" + g.repository + "@" + revision }) });
    }
    if (method === "POST" && ["/admin/api/registrations/preview", "/admin/api/registrations/apply"].includes(url)) {
      const c = payload.change as Registration;
      if (!c || typeof c.id !== "string" || !/^[a-z][a-z0-9-]{1,47}$/.test(c.id) || ["self", "pagehub"].includes(c.id)
        || !Object.hasOwn(applicationTypes, c.type) || !Object.hasOwn(registrationAction, c.mode))
        return failure(400, "请检查应用 ID、类型和操作");
      const managed = c.type.startsWith("managed-");
      if ((managed && (c.archive || c.refresh || c.files)) ||
          (c.visibility !== undefined && c.visibility !== "public" && c.visibility !== "private"))
        return failure(400, "请检查应用来源和可见范围");
      const current = apps.find((a) => a.id === c.id);
      if (Array.from(jobs.values()).some(job => job.terminal && job.state === "running" && job.app_id === c.id))
        return failure(409, "该应用有未完成任务");
      const remove = c.mode === "remove";
      const github = c.archive ? remoteFiles.get(c.archive) : undefined;
      if (c.refresh) {
        if (!github || !current?.github || JSON.stringify(sourceSpec(github)) !== JSON.stringify(sourceSpec(current.github)))
          return failure(409, "来源已变更或已过期，请重新获取");
        if (github.sha256 === current.github.sha256) return failure(409, "该版本已经登记，无需重复提交");
        Object.assign(c, { name: current.name, path: current.path, startup: current.startup,
          visibility: privateApps.has(current.id) ? "private" : "public", script: current.npmScript });
      }
      if ((c.mode === "create") === !!current) return failure(409, current ? "此应用 ID 已登记" : "应用不存在");
      if (current && (appType(current) !== c.type || (remove && current.managed)))
        return failure(409, "不能改变应用类型，托管项目请使用卸载");
      const name = remove ? current!.name : c.name?.trim();
      const path = remove ? current!.path : c.path;
      if (!name || !path || !/^\/(?:[\w-]+\/)+$/.test(path) || /^\/(?:admin|_pagehub|healthz)\//.test(path))
        return failure(400, "请检查应用名称和访问路径");
      const overlaps = (other: string) => path.startsWith(other) || other.startsWith(path);
      if (!remove && (apps.some((a) => a !== current && overlaps(a.path)) ||
          Array.from(terminals.values()).some((session) => overlaps(session.path))))
        return failure(409, "访问路径与已登记或正在启动的应用冲突");
      const kind = c.type === "managed-static" ? "static"
        : ["managed-compose", "node"].includes(c.type) ? "compose" : c.type as AppEntry["kind"];
      const actions: AppEntry["actions"] = managed || ["compose", "image", "external-compose"].includes(kind)
        ? ["start", "stop", "restart"] : [];
      const startup = remove ? current!.startup : c.startup ?? "always";
      const visibility = remove ? (privateApps.has(c.id) ? "private" : "public") : c.visibility ?? "public";
      const bytes = new TextEncoder().encode(JSON.stringify([c, current, visibility]));
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
      const sha256 = Array.from(digest, (n) => n.toString(16).padStart(2, "0")).join("");
      const reviewFields = c.type === "external-compose" && (c.project || c.actions) && !remove ? ["web.ports", "web.volumes"] : [];
      if (reviewFields.length) actions.splice(0, actions.length, ...(c.actions || []));
      const allowed = url.endsWith("/preview") ? ["change"] :
        ["change", "approved_plan_sha256", "password", "confirm_id", "reviewed", "maintenance"];
      if (Object.keys(payload).some(key => !allowed.includes(key)))
        return failure(400, "登记参数无效，请在启动后通过部署终端回答");
      const needsMaintenance = !!github && c.mode === "replace" && (kind === "compose" || kind === "image");
      if (url.endsWith("/preview"))
        return Response.json({ id: c.id, name, path, actions, startup, visibility, sha256, github, needsMaintenance, version: c.version || "示例版本",
          reviewFields, configSha256: reviewFields.length ? sha256 : undefined });
      const confirmation = payload.maintenance as {backup?: string; restore_verified?: boolean} | undefined;
      if (needsMaintenance && (!confirmation?.backup?.trim() || confirmation.restore_verified !== true))
        return failure(409,"请确认已验证的备份记录");
      if (JSON.stringify(payload.reviewed ?? []) !== JSON.stringify(reviewFields))
        return failure(409, "请逐项确认既有工程权限");
      if (payload.confirm_id !== c.id || !payload.password || payload.approved_plan_sha256 !== sha256)
        return failure(409, "请重新核对应用 ID、密码和计划");
      if (c.archive) remoteFiles.delete(c.archive);
      if (remove) unregister(current!);
      else {
        const next: AppEntry = {
          ...current, id: c.id, name, path, kind, managed, actions, startup, github,
          description: c.refresh ? current?.description : c.description, offlineReady: visibility === "public",
          template: c.refresh ? current?.template : {
            version:c.version, port:c.port ? String(c.port) : undefined, health:c.health,
            webService:c.webService, image:c.image, fallback:c.fallback, routeMode:c.routeMode, branch:c.branch,
          },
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
        function complete() {
          if (visibility === "private") privateApps.add(next.id);
          else privateApps.delete(next.id);
          if (current) apps.splice(apps.indexOf(current), 1, next);
          else apps.unshift(next);
        }
        // 模拟进程只保留问题和进度，输入不会写入应用或任务。
        if (c.mode === "create" && c.startup === "always" && ["node", "image", "compose", "managed-compose"].includes(c.type)) {
          const response = record(c.id, "register", { terminal: true, result: { plan_sha256: sha256 } });
          const job = await response.clone().json() as Job;
          const command = c.type === "node" ? (c.script === "start" ? "npm start" : "npm run " + c.script) : name;
          terminals.set(job.id, { path, step: 0, complete,
            output: "正在启动 " + command + "\n设置初始用户名（回车跳过） " });
          if (typeof window !== "undefined") setTimeout(() => {
            const running = jobs.get(job.id);
            if (terminals.delete(job.id) && running) running.state = "error";
          }, 300_000);
          return response;
        }
        complete();
      }
      return record(c.id, registrationAction[c.mode], { result: { plan_sha256: sha256 } });
    }

    if (url === uploadPath && method === "POST") {
      const { appId, background, png } = payload;
      if ((background !== undefined && typeof background !== "boolean") || (background && appId))
        return failure(400, "背景图用途无效");
      if (appId !== undefined && !apps.some((app) => app.id === appId))
        return failure(400, "项目暂不可展示");
      if (typeof png !== "string" || !png.startsWith("iVBORw0KGgo"))
        return failure(400, "图片格式无效");
      try {
        const data = Uint8Array.from(atob(png), (char) => char.charCodeAt(0));
        const header = new DataView(data.buffer);
        const limit = appId || background ? 256 : 512;
        if ([header.getUint32(16), header.getUint32(20)].some((size) => !size || size > limit))
          return failure(400, "图片尺寸无效");
        const digest = await crypto.subtle.digest("SHA-256", data);
        const hash = Array.from(new Uint8Array(digest), (n) =>
          n.toString(16).padStart(2, "0"),
        ).join("");
        const slot = appId ? "project-" + appId : background ? "background" : "avatar";
        const path = imagePrefix + slot + "-" + hash + ".png";
        uploads.set(path, { appId, background, png });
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
        settings.profile.backgroundPaths?.includes(path) ||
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
        projects.length > maxProjects ||
        projects.some((p) => typeof p?.appId !== "string")
      )
        return failure(400, "展示配置格式无效");
      if (revision !== settings.revision) return failure(409, "展示配置已被修改，请重新加载");
      const paths = profile.backgroundPaths ?? settings.profile.backgroundPaths ?? [];
      if (
        !profile.name.trim() ||
        !validImage(profile.avatarPath) ||
        !Array.isArray(paths) || paths.length > maxBackgrounds || new Set(paths).size !== paths.length ||
        paths.some((path) => !validImage(path, undefined, true) || path.length > 300) ||
        projects.some((p) => p.iconPath && !validImage(p.iconPath, p.appId))
      )
        return failure(400, "请检查显示名称、头像、背景图和项目图标");
      const next = { schemaVersion, profile: { ...profile, backgroundPaths: paths }, projects, revision: revision + 1 };
      if (draftKey(settings) === draftKey(next)) return Response.json(settings);
      settings = next;
      record("portal", "portal.update");
      return Response.json(settings);
    }
    if (get && url === "/admin/api/portal") return Response.json(settings);
    if (get && url === "/_pagehub/api/portal")
      return Response.json({
        ...settings,
        profile: {
          ...settings.profile,
          avatarPath: publicImage(settings.profile.avatarPath),
          backgroundPaths: settings.profile.backgroundPaths?.map((path) => publicImage(path)),
        },
        projects: settings.projects
          .filter((p) => p.displayEnabled && !privateApps.has(p.appId) && apps.some((a) => a.id === p.appId))
          .map((p) => ({ ...p, iconPath: publicImage(p.iconPath) })),
      });
    if (get && ["/admin/api/apps", "/_pagehub/api/apps", "/_pagehub/catalog.json"].includes(url)) {
      return Response.json(
        apps.filter((a) => admin || !privateApps.has(a.id)).map(({ managed, commit, driver, image, npmScript, template, github, actions, ...app }) => ({
          ...app,
          state: "unknown",
          displayReady: !privateApps.has(app.id),
          actions: admin && managed ? ["start", "stop", "restart"] : actions,
          ...(admin ? { managed, commit, driver, image, npmScript, template, github, visibility: privateApps.has(app.id) ? "private" : "public" } : {}),
        })),
      );
    }

    const automatic = certMethod !== "sakura" && certMethod !== "import";
    const canRenew = automatic && !!issuedAt && !renewedAt && Date.now() - issuedAt > 60 * 86400000;
    if (get && url === "/admin/api/certificate") {
      const start = renewedAt || issuedAt;
      return Response.json({
        domain: "hub.example.org", port: 63445, mode: "tunnel", method: certMethod,
        verified: !!start, automatic, can_renew: canRenew, options: certOptions(),
        ...(start ? {
          issuer: "演示签发机构", days: canRenew ? 12 : 89,
          not_before: new Date(start).toISOString(),
          not_after: new Date(start + 90 * 86400000).toISOString(),
        } : { warning: "请确认隧道已透传 TLS，再使用当前策略申领或选择其他策略。" }),
        fingerprint: automatic && start ? certFingerprint(0) : undefined,
        events: certMethod === "sakura" ? [] : certEvents, last_renewal: renewedAt && automatic ? certEvents[0] : undefined,
      });
    }
    if (method === "POST" && (url === "/admin/api/apps/self/cert-issue" || url === "/admin/api/apps/self/cert-switch")) {
      const option = certOptions().find(item => item.method === payload.method && url.endsWith("/" + item.action));
      if (!option?.fingerprint || option.fingerprint !== payload.approved_plan_sha256 || payload.confirm_id !== "self" ||
        !payload.password || Object.keys(payload).some(key => !["method", "password", "confirm_id", "approved_plan_sha256"].includes(key)))
        return failure(409, "请重新检查证书并确认目标策略");
      certMethod = option.method;
      certRevision++;
      if (!issuedAt) {
        issuedAt = Date.now();
        if (option.action === "cert-issue") certEvents.unshift(
          { at: new Date(issuedAt).toISOString(), message: "证书签发成功" },
          { at: new Date(issuedAt - 42000).toISOString(), message: "开始申请证书" },
        );
      }
      return record("self", option.action, { result: { method: certMethod } });
    }
    if (method === "POST" && url === "/admin/api/apps/self/cert-renew") {
      if (!canRenew || payload.confirm_id !== "self" || !payload.password || payload.approved_plan_sha256 !== certFingerprint(0))
        return failure(409, "请检查证书并确认目标");
      renewedAt = Date.now();
      certRevision++;
      certEvents.unshift(
        { at: new Date(renewedAt).toISOString(), message: "证书续期成功" },
        { at: new Date(renewedAt - 18000).toISOString(), message: "开始续期" },
      );
      return record("self", "cert-renew");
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
            result: { backup: id + "-example" },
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
        const rows = messages.filter((m) => !hiddenMessages.has(m.id) && recent(m.created_at) &&
          [m.content, m.id].some(v => v.toLowerCase().includes(q)));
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
    const consoleId = /^\/admin\/api\/jobs\/([a-f0-9]{32})\/terminal$/.exec(url)?.[1];
    if (consoleId) {
      const job = jobs.get(consoleId), session = terminals.get(consoleId);
      if (!job?.terminal) return failure(404, "终端不存在");
      if (method === "POST") {
        if (!session || session.step !== payload.seq || typeof payload.line !== "string" ||
            /[\r\n\x00]/.test(payload.line)) return failure(409, "请查看最新提示");
        if (!session.step && payload.line) {
          session.output += "\n请设置访问密码 ";
        } else {
          session.complete();
          job.state = "succeeded";
          terminals.delete(consoleId);
        }
        session.step++;
      }
      return Response.json({ state: job.state, ready: job.state === "running", seq: session?.step || 0, output: session?.output });
    }
    if (get && url.startsWith("/admin/api/jobs/")) {
      const job = jobs.get(url.slice("/admin/api/jobs/".length));
      if (job) return Response.json(job);
    }
    if (get && url === "/_pagehub/social/messages") {
      const cursor = params.get("before");
      const before = cursor ? Date.parse(cursor) : Infinity;
      if (Number.isNaN(before)) return failure(400, "分页时间无效");
      const visible = [];
      for (const message of messages) {
        if (!hiddenMessages.has(message.id) && Date.parse(message.created_at) < before) visible.push(message);
        if (visible.length === 50) break;
      }
      return Response.json({ messages: visible, enabled });
    }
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
      if (messages.length > 100_000) hiddenMessages.delete(messages.pop()!.id);
      emit?.("message", JSON.stringify(message));
      return Response.json(message, { status: 201 });
    }
    if (
      url === "/admin/api/social/settings" &&
      method === "PUT" &&
      typeof payload.enabled === "boolean"
    ) {
      if (enabled !== payload.enabled) {
        enabled = payload.enabled;
        emit?.("settings", JSON.stringify({ enabled }));
      }
      record("social", "social.manage");
      return Response.json({ enabled });
    }
    if (method === "POST" && /^\/admin\/api\/social\/messages\/[^/]+\/delete$/.test(url)) {
      const id = url.split("/").at(-2)!;
      if (!messages.some((message) => message.id === id)) return failure(404, "弹幕不存在");
      if (!hiddenMessages.has(id)) {
        hiddenMessages.add(id);
        emit?.("delete", id);
      }
      record("social", "social.manage");
      return Response.json({ ok: true });
    }
    return failure(404, "演示接口不存在");
  };
}
