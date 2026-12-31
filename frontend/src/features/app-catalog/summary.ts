import type { AppEntry } from "../../models/app";

export function serviceSummary(
  apps: AppEntry[],
  loading: boolean,
  snapshot: boolean,
  failed: boolean,
) {
  if (loading) return { icon: "reset", state: "loading", label: "正在刷新" };
  if (failed) return { icon: "alert", state: "error", label: "刷新失败" };
  if (snapshot) return { icon: "list", state: "unknown", label: "静态清单" };
  if (!apps.length) return { icon: "grid", state: "unknown", label: "暂无服务" };
  const healthy = apps.filter((app) => app.state === "healthy").length;
  const count = `${healthy}/${apps.length}`;
  if (apps.some(({ state }) => state === "error" || state === "unhealthy"))
    return { icon: "alert", state: "error", label: "存在异常", count };
  if (healthy === apps.length) return { icon: "check", state: "healthy", label: "全部正常", count };
  if (healthy) return { icon: "partial", state: "partial", label: "部分正常", count };
  if (apps.every((app) => app.state === "stopped"))
    return { icon: "stop", state: "stopped", label: "全部停止" };
  return { icon: "unknown", state: "unknown", label: "状态未知" };
}
