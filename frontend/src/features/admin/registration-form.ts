import type { AppEntry } from "../../models/app";
import type { ApplicationType, Operation } from "./applications";
import type { Registration, RegistrationMode } from "./registration";

export type InputMode = "form" | "package" | "editor";
export type UploadKind = "node" | "static" | "compose" | "package";
export interface Upload {
  token: string;
  sha256: string;
  id?: string;
  kind?: string;
  scripts?: string[];
  filename: string;
  bytes: number;
}

export function initialForm(type: ApplicationType, app?: AppEntry) {
  const preset = type === "managed-static" ? ["whalgebra", "Whalgebra", "/calc/"]
    : type === "managed-compose" ? ["travel-diary", "Travel Diary", "/diary/"] : [];
  return {
    type,
    input: "form" as InputMode,
    id: app?.id ?? preset[0] ?? "",
    name: app?.name ?? preset[1] ?? "",
    description: app?.description ?? "",
    path: app?.path ?? preset[2] ?? "",
    port: app ? "" : type === "node" ? "3000" : "80",
    visibility: app?.visibility ?? "public",
    startup: app?.startup ?? "always",
    routeMode: (app ? "" : "strip_prefix") as NonNullable<Registration["routeMode"]> | "",
    health: app ? "" : "/",
    image: "",
    upstream: "",
    staticDir: "",
    fallback: "",
    version: app ? "" : "1.0.0",
    webService: "web",
    composeFile: "compose.yaml",
    yaml: "",
    project: "",
    directory: "",
    branch: "",
    actions: (app?.actions || []).filter((action): action is Operation => ["start", "stop", "restart"].includes(action)),
    script: app?.npmScript ?? "",
    upload: undefined as Upload | undefined,
    ...app?.template,
  };
}
export type Form = ReturnType<typeof initialForm>;
export function uploadKind(form: Form): UploadKind | undefined {
  if (form.input === "package") return "package";
  if (form.input === "editor") return;
  if (form.type === "node" || form.type === "static" || form.type === "compose") return form.type;
}
export function route(form: Form) {
  return form.path || (form.id ? "/" + form.id + "/" : "");
}

// 按驱动显式挑选字段，不把别的来源、文件内容或口令带入审批计划。
export function registrationData(form: Form, mode: RegistrationMode, demo: boolean): Registration {
  const { type, id, name, input, upload } = form;
  const result: Registration = { id, type, mode };
  if (mode === "remove") return result;
  if (upload && !demo) result.archive = upload.token;
  if (input === "package") {
    if (demo) {
      result.name = name || id;
      result.path = route(form);
      result.startup = type.startsWith("external") ? "manual" : "always";
    }
    return result;
  }
  result.name = name;
  result.path = route(form);
  const external = type.startsWith("external");
  result.startup = external ? "manual" : ["managed-compose", "image", "compose"].includes(type) ? form.startup : "always";
  if (type !== "node") result.description = form.description;
  if (type.startsWith("managed-")) {
    result.branch = form.branch;
    return result;
  }
  if (type !== "static") result.health = form.health;
  if (!external && type !== "static" && form.port) result.port = Number(form.port);
  if (type === "node") {
    result.script = form.script;
    return result;
  }
  result.visibility = form.visibility;
  if (form.version) result.version = form.version;
  if (type === "static") {
    result.files = true;
    result.staticDir = form.staticDir;
    result.fallback = form.fallback;
    result.routeMode = "strip_prefix";
  } else if (form.routeMode) result.routeMode = form.routeMode;
  if (type === "compose") {
    result.files = true;
    result.composeFile = form.composeFile;
    result.webService = form.webService;
  }
  if (type === "image") result.image = form.image.trim();
  if (external) result.upstream = form.upstream;
  if (type === "external-compose") {
    if (mode === "create") {
      result.project = form.project;
      result.directory = form.directory;
      result.composeFile = form.composeFile;
    }
    result.actions = [...form.actions];
  }
  return result;
}

export type Problem = [field: keyof Form, message: string];
const relative = (v: string) => /^[a-zA-Z0-9_./-]+$/.test(v) &&
  !v.split("/").some(part => ["", ".", ".."].includes(part));

export function validateForm(f: Form, create: boolean, demo: boolean): Problem | undefined {
  const { id, type, upload } = f;
  if (uploadKind(f) && !upload && !demo) return ["upload", "请先选择文件"];
  if (!/^[a-z][a-z0-9-]{1,47}$/.test(id) || ["self","pagehub"].includes(id))
    return ["id", "使用 2–48 个小写字母、数字或短横线，以字母开头，避开保留名称"];
  if (f.input === "package") return;
  if (!f.name) return ["name", "请填写应用名称"];
  if (!/^\/(?:[\w-]+\/)+$/.test(route(f)) || /^\/(?:admin|_pagehub|healthz)\//.test(route(f)))
    return ["path", "路径应以 / 开始和结束，例如 /docs/，并避开系统路径"];
  if (type.startsWith("managed-")) {
    if (f.branch && (/\s|\.\.|[~^:?*\[\\]/.test(f.branch) || f.branch.startsWith("-")))
      return ["branch", "请输入有效的 Git 分支名"];
    if (type === "managed-compose" && id.startsWith("pagehub-")) return ["id", "该前缀已由平台保留"];
    return;
  }
  if (type !== "node" && f.version && !/^[a-zA-Z0-9][\w.-]{0,63}$/.test(f.version))
    return ["version", "版本号应以字母或数字开头，最长 64 位"];
  if (type === "static") {
    if (f.staticDir && !relative(f.staticDir)) return ["staticDir", "填写包内相对目录，例如 dist。使用根目录请留空"];
    return;
  }
  if (type === "node" && (!f.script || /^-|[\x00-\x1f]/.test(f.script))) return ["script", "请选择 package.json 中的启动脚本"];
  if (type === "image" && (create || f.image.trim()) && !/^(?:[a-zA-Z0-9][a-zA-Z0-9./:_-]*@)?sha256:[a-f0-9]{64}$/.test(f.image.trim()))
    return ["image", "请使用固定镜像摘要，sha256 后需要 64 位小写十六进制字符"];
  if (type.startsWith("external") && (create || f.upstream)) {
    const address = /^https?:\/\/(?:[\w.-]+|\[[\da-fA-F:.]+\])(?::(\d{1,5}))?$/.exec(f.upstream);
    if (!address || (address[1] && (+address[1] < 1 || +address[1] > 65535)))
      return ["upstream", "只填网关可达的协议、主机和端口，例如 http://web:8080"];
  }
  if (type === "external-compose" && create) {
    if (!/^[a-z0-9][a-z0-9_-]{0,62}$/.test(f.project)) return ["project", "请使用原工程名，以小写字母或数字开头"];
    if (!f.directory.startsWith("/") || f.directory.split("/").includes("..")) return ["directory", "请输入主机上的绝对目录"];
  }
  if (type === "compose" && f.input === "editor" && !f.yaml.trim()) return ["yaml", "请填写 Compose YAML"];
  if ((type === "compose" || (type === "external-compose" && create)) && !relative(f.composeFile))
    return ["composeFile", "请输入包内相对文件路径"];
  if (type === "compose" && !/^[\da-zA-Z][\w-]{0,62}$/.test(f.webService))
    return ["webService", "请输入 Compose services 下的服务名"];
  if (!type.startsWith("external") && (create || f.port) && (!/^\d{1,5}$/.test(f.port) || +f.port < 1 || +f.port > 65535))
    return ["port", "端口应为 1–65535 之间的整数"];
  if ((create || f.health) && !/^\/(?!\/)[^?#\\\s]*$/.test(f.health)) return ["health", "填写服务内部路径，例如 /health"];
}
