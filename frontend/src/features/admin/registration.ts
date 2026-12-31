import type { AppEntry, GitHubVersion, RegistrationAction } from "../../models/app";
import type { ApplicationType } from "./applications";

export type RegistrationMode = "create" | "replace" | "remove";
export interface Registration {
  id: string;
  mode: RegistrationMode;
  type: ApplicationType;
  name?: string;
  path?: string;
  description?: string;
  archive?: string;
  refresh?: boolean;
  files?: boolean;
  version?: string;
  staticDir?: string;
  fallback?: string;
  composeFile?: string;
  webService?: string;
  project?: string;
  directory?: string;
  actions?: ("start" | "stop" | "restart")[];
  script?: string;
  image?: string;
  port?: number;
  health?: string;
  upstream?: string;
  branch?: string;
  startup?: AppEntry["startup"];
  visibility?: "public" | "private";
  routeMode?: "strip_prefix" | "preserve_prefix";
}
export interface Preview {
  needsMaintenance?: boolean;
  github?: GitHubVersion;
  id: string;
  name: string;
  path: string;
  version?: string;
  visibility: "public" | "private";
  startup: AppEntry["startup"];
  actions: AppEntry["actions"];
  sha256: string;
  source?: string;
  warnings?: string[];
  reviewFields?: string[];
  configSha256?: string;
}
export interface Approval {
  maintenance?: { backup: string; restore_verified: boolean };
  change: Registration;
  confirm_id: string;
  approved_plan_sha256: string;
  password: string;
  reviewed?: string[];
}
export const registrationAction: Record<RegistrationMode, RegistrationAction> = {
  create: "register", replace: "replace", remove: "remove",
};
export const typeGroups: { title: string; types: ApplicationType[] }[] = [
  { title: "部署新应用", types: ["static", "image", "compose", "node"] },
  { title: "连接已有服务", types: ["external", "external-compose"] },
  { title: "从 Git 托管", types: ["managed-static", "managed-compose"] },
];
export const typeSummary: Record<ApplicationType, string> = {
  static: "发布单个网页或完整的静态站点",
  image: "使用镜像摘要或跟踪 GHCR 标签",
  compose: "从工程、YAML 或 GitHub 部署多服务应用",
  node: "从源码读取 package.json 并选择启动脚本",
  external: "为运行中的 HTTP 服务添加入口",
  "external-compose": "连接原工程，沿用容器与数据卷",
  "managed-static": "从受审仓库发布静态页面",
  "managed-compose": "部署已审核的单服务工程和持久卷",
};
export const checkLabels: Record<string, string> = {
  network: "共享网络", gateway_network: "网关网络", containers: "既有容器",
  dns: "地址解析", port: "上游端口", subpath: "子路径",
};
