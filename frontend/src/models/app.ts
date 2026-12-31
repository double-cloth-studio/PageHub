export type AppState =
  | "unknown"
  | "stopped"
  | "starting"
  | "healthy"
  | "unhealthy"
  | "stopping"
  | "error";
export type Action =
  | "start"
  | "stop"
  | "restart"
  | "backup"
  | "restore"
  | "update"
  | "update-self"
  | CertificateAction
  | "rollback"
  | "uninstall"
  | RegistrationAction;
export type RegistrationAction = "register" | "replace" | "remove";
export type MaintenanceAction = Exclude<Action, "start" | "stop" | "restart" | RegistrationAction>;
export type CertificateAction = "cert-renew" | "cert-issue" | "cert-switch";
export const certificateMethods = {
  http: "仅本地 HTTP", external: "外部反向代理", sakura: "SakuraFrp 托管",
  auto: "Caddy 自动 HTTPS", import: "导入证书",
  alidns: "DNS-01 · 阿里云", tencentcloud: "DNS-01 · 腾讯云 DNSPod", cloudflare: "DNS-01 · Cloudflare",
};
export interface CertificateOption {
  method: Exclude<CertificateStatus["method"], "http">;
  action: Exclude<CertificateAction, "cert-renew">;
  fingerprint?: string;
  reason?: string;
  needs_material?: boolean;
}
interface CertificateEvent {
  at: string;
  message: string;
}
export interface CertificateStatus {
  domain: string;
  port: number;
  mode: "local" | "server" | "tunnel";
  method: keyof typeof certificateMethods;
  issuer?: string;
  not_before?: string;
  not_after?: string;
  days?: number;
  verified: boolean;
  automatic: boolean;
  can_renew: boolean;
  options?: CertificateOption[];
  fingerprint?: string;
  warning?: string;
  last_renewal?: CertificateEvent;
  events: CertificateEvent[] | null;
}
export interface DeploymentPlan {
  sha256: string;
  certificate?: { method: CertificateOption["method"]; current: string; target: string; note: string };
  changes: {
    id: string;
    action: string;
    current_commit?: string;
    target_commit?: string;
    project?: string;
    volume?: string;
    path: string;
  }[];
}
export interface GitHubSource {
  kind: "git" | "release" | "ghcr";
  repository: string;
  ref?: string;
  directory?: string;
  asset?: string;
  package?: boolean;
}
export interface GitHubVersion extends GitHubSource {
  revision: string;
  sha256: string;
  filename?: string;
}
export interface AppEntry {
  github?: GitHubVersion;
  id: string;
  name: string;
  description?: string;
  path: string;
  publicUrl?: string;
  kind: "static" | "image" | "compose" | "external" | "external-compose";
  startup: "always" | "manual";
  state: AppState;
  actions: Action[] | null;
  offlineReady?: boolean;
  displayReady?: boolean;
  keywords?: string[];
  iconPath?: string;
  visibility?: "public" | "private";
  npmScript?: string;
  template?: Partial<Record<"branch" | "version" | "port" | "health" | "webService" | "composeFile" | "image" | "fallback", string>> & {
    routeMode?: "strip_prefix" | "preserve_prefix";
  };
  managed?: boolean;
  commit?: string;
  image?: string;
  driver?: string;
}
export interface Job {
  terminal?: boolean;
  actor?: string;
  created_at?: string;
  updated_at?: string;
  changes?: DeploymentPlan["changes"];
  commit?: string;
  id: string;
  app_id: string;
  action: Action;
  state: "queued" | "running" | "succeeded" | "error";
  error?: string;
  result?: Record<string, string>;
}
export const kindLabels: Record<AppEntry["kind"], string> = {
  static: "静态站点",
  image: "单镜像",
  compose: "Compose",
  external: "外部服务",
  "external-compose": "既有 Compose",
};
export const stateLabels: Record<AppState, string> = {
  unknown: "状态未知",
  stopped: "已停止",
  starting: "启动中",
  healthy: "运行正常",
  unhealthy: "健康异常",
  stopping: "停止中",
  error: "发生错误",
};
export const stateIcons: Record<AppState, string> = {
  unknown: "unknown",
  stopped: "stop",
  starting: "clock",
  healthy: "square",
  unhealthy: "alert",
  stopping: "clock",
  error: "alert",
};
export const actionLabels: Record<Action, string> = {
  start: "启动",
  stop: "停止",
  restart: "重启",
  backup: "备份",
  restore: "恢复",
  update: "更新",
  "update-self": "更新平台",
  "cert-renew": "续期证书",
  "cert-issue": "首次申领证书",
  "cert-switch": "切换证书策略",
  rollback: "回滚",
  uninstall: "卸载",
  register: "新增应用",
  replace: "修改应用",
  remove: "移除应用",
};
