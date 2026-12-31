import type { AppEntry } from "../../models/app";
import type { DisplayProject, Presentation } from "../../models/presentation";
import { imagePrefix, maxBackgrounds, maxProjects } from "../../models/presentation";
import { appType, applicationTypes, operations } from "./applications";
import { githubProblem, initialForm, sourceSpec, type Form } from "./registration-form";
import { draftKey } from "./project-order";

export type Scope = "profile" | "projects" | "social" | "applications";
export const scopes: { key: Scope; label: string; icon: string }[] = [
  { key: "profile", label: "个人资料", icon: "home" },
  { key: "projects", label: "项目展示与排序", icon: "grid" },
  { key: "social", label: "弹幕发布设置", icon: "message" },
  { key: "applications", label: "应用配置模板", icon: "box" },
];
const basic = ["type","id","name","path","description","visibility","startup"] as const;
const options = ["port","routeMode","health","image","staticDir","fallback","version","webService",
  "composeFile","project","branch","actions","script","upstream","github"] as const;
export type Template = Pick<Form, typeof basic[number]> & Partial<Pick<Form, typeof options[number]>>;
export interface SettingsFile {
  format: "pagehub-settings";
  version: 1;
  profile?: Presentation["profile"];
  projects?: DisplayProject[];
  social?: { enabled: boolean };
  applications?: Template[];
  images?: Record<string, string>;
}
export const maxTransferBytes = 16 * 1024 * 1024;
export const emptyFile = (): SettingsFile => ({ format: "pagehub-settings", version: 1 });

// 从目录只取展示与登记字段。表单显式导出时也不复制归档凭据、宿主机路径或 YAML 正文。
export function templateOf(f: Form, fromDraft = false): Template {
  const { type, id, name, description, visibility, startup } = f;
  const t: Template = { type, id, name, path: f.path || "/" + id + "/", description, visibility, startup };
  if (f.input === "github") t.github = sourceSpec(f.github);
  if (type === "node") t.script = f.script;
  if (type === "external-compose") t.actions = [...f.actions];
  if (!fromDraft) return t;
  if (type.startsWith("managed-")) t.branch = f.branch;
  else {
    if (type !== "node" && f.version) t.version = f.version;
    if (type === "static") Object.assign(t, { staticDir: t.github ? undefined : f.staticDir, fallback: f.fallback });
    else {
      t.health = f.health;
      if (type !== "node") t.routeMode = f.routeMode;
      if (type.startsWith("external")) {
        if (f.upstream && /^https?:\/\/[\w.\-\[\]:]+$/.test(f.upstream)) t.upstream = f.upstream;
        if (type === "external-compose" && f.project) t.project = f.project;
      } else t.port = f.port;
      if (type === "image" && !t.github) t.image = f.image.trim();
      if (type === "compose") t.webService = f.webService;
      if (type.endsWith("compose") && f.composeFile) t.composeFile = f.composeFile;
    }
  }
  return t;
}
export const catalogTemplate = (app: AppEntry) => templateOf(initialForm(appType(app), app), !!app.template);

function check(condition: unknown, message = "文件格式或字段不受支持"): asserts condition {
  if (!condition) throw new Error(message);
}
function fields(o: object, allowed: readonly string[]) {
  check(o && typeof o === "object" && !Array.isArray(o) && Object.keys(o).every(k => allowed.includes(k)));
}
function string(v: unknown, max: number, required = false): asserts v is string {
  check(typeof v === "string" && (!required || v.trim()) && Array.from(v).length <= max && !v.includes("\0"), "字段为空、类型错误或超出长度限制");
}
function image(path: string, slot: string) {
  string(path, 300, true);
  check(/^\/assets\/[\w./-]+$/.test(path) && !path.includes("..") && (slot !== "background" || /\.[a-z0-9]+$/i.test(path)) ||
    path.startsWith(imagePrefix + slot + "-") && /^[a-f0-9]{64}\.png$/.test(path.slice((imagePrefix + slot + "-").length)),
    "图片必须是站内资源并匹配当前用途");
}
function appID(value: string) {
  check(typeof value === "string" && /^[a-z][a-z0-9-]{1,47}$/.test(value) && !["self","pagehub"].includes(value), "无效的应用 ID");
}
function validateTemplate(t: Template) {
  fields(t, [...basic, ...options]);
  appID(t.id);
  string(t.name, 100, true);
  string(t.description, 500);
  check(typeof t.type === "string" && Object.hasOwn(applicationTypes,t.type), "未知应用类型");
  check(typeof t.path === "string" && /^\/(?:[\w-]+\/)+$/.test(t.path) && !/^\/(?:admin|_pagehub|healthz)\//.test(t.path), "无效的应用路径");
  check(["private","public"].includes(t.visibility) && ["always","manual"].includes(t.startup));
  for (const key of options) if (key !== "actions" && key !== "github" && t[key] !== undefined) string(t[key], 512);
  if (t.routeMode) check(["strip_prefix","preserve_prefix"].includes(t.routeMode));
  if (t.github !== undefined) {
    const g = t.github;
    fields(g, ["kind","repository","ref","asset","package","directory"]);
    for (const value of [g.ref, g.asset, g.directory]) if (value !== undefined) string(value,250);
    check(g.package === undefined || typeof g.package === "boolean");
    check(!t.image && !t.staticDir, "GitHub 来源请使用来源中的标签和目录");
    check(!githubProblem(g, t.type), "请核对 GitHub 公开来源、标签和目录");
  }
  if (t.image) check(/^(?:[a-zA-Z0-9][a-zA-Z0-9./:_-]*@)?sha256:[a-f0-9]{64}$/.test(t.image), "请检查镜像摘要");
  if (t.upstream) check(/^https?:\/\/[\w.\-\[\]:]+$/.test(t.upstream), "上游地址不能包含凭据或路径");
  if (t.actions !== undefined) check(Array.isArray(t.actions) && t.actions.length <= 3 && t.actions.every(a => operations.includes(a)));
}

export function parseSettings(text: string): SettingsFile {
  check(new TextEncoder().encode(text).length <= maxTransferBytes, "配置文件不能超过 16 MiB");
  let data: SettingsFile;
  try { data = JSON.parse(text); } catch { throw new Error("无法读取 JSON，请检查引号、逗号和括号"); }
  fields(data, ["format","version","profile","projects","social","applications","images"]);
  check(data.format === "pagehub-settings" && data.version === 1, "请选择 PageHub 版本 1 的配置文件");
  check(scopes.some(s => data[s.key] !== undefined), "没有可以导入的配置");
  if (data.profile !== undefined) {
    const p = data.profile;
    fields(p, ["name","signature","avatarPath","backgroundPaths","githubUrl"]);
    string(p.name,60,true);
    string(p.signature,140);
    image(p.avatarPath,"avatar");
    if (p.backgroundPaths !== undefined) {
      const paths = p.backgroundPaths;
      check(Array.isArray(paths) && paths.length <= maxBackgrounds && new Set(paths).size === paths.length,
        `背景图集最多 ${maxBackgrounds} 张，图片不能重复`);
      for (const path of paths) image(path,"background");
    }
    string(p.githubUrl,512,true);
    check(/^https:\/\/github\.com(?:\/[\w./-]*)?$/.test(p.githubUrl), "GitHub 地址无效");
  }
  if (data.social !== undefined) {
    fields(data.social,["enabled"]);
    check(typeof data.social.enabled === "boolean");
  }
  if (data.projects !== undefined) {
    check(Array.isArray(data.projects) && data.projects.length <= maxProjects, `最多导入 ${maxProjects} 个展示项目`);
    const ids = new Set(), apps = new Set();
    for (const [index,p] of data.projects.entries()) {
      fields(p, ["id","appId","sourceType","descriptionOverride","iconPath","displayOrder","displayEnabled","titleOverride","keywords"]);
      appID(p.appId);
      check(typeof p.id === "string" && /^[a-z0-9_-]{1,80}$/.test(p.id) && !ids.has(p.id) && !apps.has(p.appId), "项目标识无效或重复");
      ids.add(p.id);
      apps.add(p.appId);
      check((p.sourceType === undefined || p.sourceType === "app") && typeof p.displayEnabled === "boolean");
      string(p.titleOverride,80);
      if (p.descriptionOverride !== undefined) string(p.descriptionOverride,200);
      if (p.iconPath !== undefined && p.iconPath !== "") image(p.iconPath,"project-" + p.appId);
      check(Array.isArray(p.keywords) && p.keywords.length <= 20);
      p.keywords.forEach(word => string(word,60));
      check(p.displayOrder === undefined || (Number.isInteger(p.displayOrder) && p.displayOrder >= 0), "展示位置格式无效");
      p.displayOrder = index;
    }
  }
  if (data.applications !== undefined) {
    check(Array.isArray(data.applications) && data.applications.length <= 5000);
    const ids = new Set();
    for (const t of data.applications) {
      validateTemplate(t);
      check(!ids.has(t.id), "应用 ID 重复");
      ids.add(t.id);
    }
  }
  if (data.images !== undefined) {
    const paths = imagePaths(data);
    fields(data.images,paths);
    for (const png of Object.values(data.images))
      check(typeof png === "string" && png.length < 2 * 1024 * 1024 && /^iVBORw0KGgo[A-Za-z0-9+/]*={0,2}$/.test(png),"图片数据格式无效");
  }
  return data;
}

export function imagePaths(data: Pick<SettingsFile, "profile"|"projects">) {
  return [data.profile?.avatarPath, ...(data.profile?.backgroundPaths ?? []), ...(data.projects || []).map(p => p.iconPath)]
    .filter((path): path is string => !!path?.startsWith(imagePrefix));
}

export function settingsFilename(suffix = "settings") {
  return "pagehub-" + suffix + ".json";
}

export function downloadSettings(data: SettingsFile, suffix?: string) {
  const text = JSON.stringify(data, null, 2);
  parseSettings(text);
  const url = URL.createObjectURL(new Blob([text], { type: "application/json" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = settingsFilename(suffix);
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}

export function mergeSettings(current: Presentation, apps: AppEntry[], data: SettingsFile, selected: Scope[], replace: boolean) {
  const next: Presentation = { ...current, projects: [...current.projects] };
  const changes: string[] = [], skipped: string[] = [];
  if (selected.includes("profile") && data.profile) {
    // 旧文件未包含背景字段时保留当前选择，显式空值才恢复默认山水。
    next.profile = { ...current.profile, ...data.profile };
    if (JSON.stringify(next.profile.backgroundPaths ?? []) !== JSON.stringify(current.profile.backgroundPaths ?? []))
      changes.push(next.profile.backgroundPaths?.length ? "更新首页背景图集" : "恢复默认山水背景");
    const labels = { name:"显示名称", signature:"签名", avatarPath:"头像", githubUrl:"GitHub 地址" };
    for (const key of Object.keys(labels) as (keyof typeof labels)[])
      if (next.profile[key] !== current.profile[key]) changes.push(labels[key] + "　" + current.profile[key] + " → " + next.profile[key]);
  }
  if (selected.includes("projects") && data.projects) {
    const valid = new Set(apps.filter(a => a.displayReady ?? a.offlineReady).map(a => a.id));
    const prior = new Map(current.projects.map(p => [p.appId,p]));
    const incoming = data.projects.filter(p => {
      if (!valid.has(p.appId)) { skipped.push(p.appId); return false; }
      return true;
    }).map(p => ({ ...p, id: prior.get(p.appId)?.id ?? p.id }));
    const listed = new Set(incoming.map(p => p.appId));
    const extra = current.projects.filter(p => !listed.has(p.appId));
    if (replace && !skipped.length) {
      next.projects = incoming;
      extra.forEach(p => changes.push("移除展示项　" + p.appId));
    } else {
      // 部分导入只重排命中槽位，保留其他项目位置。
      let index = 0;
      next.projects = current.projects.map(p => listed.has(p.appId) ? incoming[index++]! : p).concat(incoming.slice(index));
    }
    next.projects = next.projects.map((p, displayOrder) => ({ ...p, displayOrder }));
    for (const p of next.projects) {
      const old = prior.get(p.appId);
      if (!old) changes.push("新增展示项　" + p.appId);
      else if (listed.has(p.appId)) {
        if (old.displayOrder !== p.displayOrder) changes.push(p.appId + "　位置 " + (old.displayOrder + 1) + " → " + (p.displayOrder + 1));
        if (draftKey({ ...next, projects:[old] }) !== draftKey({ ...next, projects:[p] }))
          changes.push(p.appId + "　" + (p.displayEnabled ? "显示" : "隐藏") + " · " + (p.titleOverride || "使用应用标题") + " · 更新展示资料");
      }
    }
  }
  return { next, skipped, changes, changed: draftKey(next) !== draftKey(current) };
}
