import type { AppEntry, RegistrationAction } from "../../models/app";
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
  change: Registration;
  confirm_id: string;
  approved_plan_sha256: string;
  password: string;
  reviewed?: string[];
  diaryPassword?: string;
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
  static: "发布已构建的网页和资源",
  image: "从固定摘要的容器镜像运行",
  compose: "部署包含多项服务的应用包",
  node: "上传源码，选择 npm 启动脚本",
  external: "为运行中的 HTTP 服务添加入口",
  "external-compose": "连接原工程，沿用容器与数据卷",
  "managed-static": "从 Whalgebra 仓库发布静态页面",
  "managed-compose": "从 Travel Diary 仓库部署日记服务",
};
export const checkLabels: Record<string, string> = {
  network: "共享网络", gateway_network: "网关网络", containers: "既有容器",
  dns: "地址解析", port: "上游端口", subpath: "子路径",
};
