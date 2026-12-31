import type { Action, AppEntry, AppState, Job } from "../models/app";
import type { Presentation } from "../models/presentation";

export const isExample = import.meta.env?.MODE === "example";

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public retryAfter = 0,
  ) {
    super(message);
  }
}

export function sessionExpired(cause: unknown) {
  return cause instanceof ApiError && cause.status === 401;
}

export async function request<T>(
  path: string,
  token = "",
  method = "GET",
  signal?: AbortSignal,
  body?: unknown,
): Promise<T> {
  const timeout = AbortSignal.timeout(path === "/admin/api/github/resolve" ? 115_000 : 25_000);
  const lifetime = signal ? AbortSignal.any([signal, timeout]) : timeout;
  lifetime.throwIfAborted();
  const send = isExample ? (await import("../../dev/example-api")).exampleRequest : fetch;
  const response = await send(path, {
    method,
    signal: lifetime,
    // 业务接口均为同源直达，重定向不能重放管理操作或携带会话头。
    redirect: "error",
    headers: {
      ...(token ? { "X-CSRF-Token": token } : {}),
      ...(body === undefined ? {} : { "Content-Type": body instanceof Blob ? "application/octet-stream" : "application/json" }),
    },
    body: body instanceof Blob ? body : body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
  }).catch((cause: unknown) => {
    if (signal?.aborted) throw cause;
    throw new ApiError(timeout.aborted ? "请求超时，请稍后重试" : "无法连接服务，请检查网络", 0);
  });
  let data: unknown;
  try {
    data = await response.json();
  } catch {
    signal?.throwIfAborted();
    if (timeout.aborted) throw new ApiError("请求超时，请稍后重试", 0);
    if (response.ok) throw new ApiError("服务返回的数据格式无效", response.status);
  }
  signal?.throwIfAborted();
  if (timeout.aborted) throw new ApiError("请求超时，请稍后重试", 0);
  if (!response.ok) {
    const message = data && typeof data === "object" && "error" in data && typeof data.error === "string"
      ? data.error : "";
    throw new ApiError(
      message || `请求失败（${response.status}）`,
      response.status,
      Number(response.headers.get("Retry-After")) || 0,
    );
  }
  return data as T;
}

export async function requestSession(signal: AbortSignal, password?: string) {
  const restore = password === undefined;
  const session = await request<{ csrf: string }>(
    restore ? "/admin/api/session/restore" : "/admin/api/session",
    "", "POST", signal, restore ? undefined : { password },
  );
  if (typeof session?.csrf !== "string" || session.csrf.trim() !== session.csrf || (!restore && !session.csrf))
    throw new ApiError("未能确认登录会话，请重试", 0);
  return session.csrf;
}

export async function closeSession(token: string, signal: AbortSignal) {
  const result = await request<{ ok: boolean }>("/admin/api/session/logout", token, "POST", signal);
  if (result?.ok !== true) throw new ApiError("未能确认会话已注销", 0);
}

export async function requestPresentation(token: string, signal: AbortSignal, draft?: Presentation) {
  const data = await request<Presentation>(
    token || draft ? "/admin/api/portal" : "/_pagehub/api/portal",
    token, draft ? "PUT" : "GET", signal, draft,
  );
  const profile = data?.profile;
  const strings = (value: unknown) => Array.isArray(value) && value.every((item) => typeof item === "string");
  if (data?.schemaVersion !== 1 || !Number.isInteger(data.revision) || data.revision < 0 ||
    !profile || !strings([profile.name, profile.signature, profile.avatarPath, profile.githubUrl]) ||
    (profile.backgroundPaths != null && !strings(profile.backgroundPaths)) ||
    !Array.isArray(data.projects) || data.projects.some((p) =>
      !p || !strings([p.id, p.appId, p.titleOverride ?? "", p.descriptionOverride ?? "", p.iconPath ?? ""]) ||
      !Number.isInteger(p.displayOrder) || typeof p.displayEnabled !== "boolean" ||
      (p.keywords != null && !strings(p.keywords))))
    throw new ApiError("展示配置格式无效，请重新加载", 0);
  return data;
}

export async function loadCatalog(token: string, signal: AbortSignal) {
  async function read(path: string) {
    const apps = await request<AppEntry[]>(path, token, "GET", signal);
    if (!Array.isArray(apps) || apps.some((app) => !app || typeof app.id !== "string" ||
      typeof app.name !== "string" || typeof app.path !== "string"))
      throw new ApiError("应用清单格式无效", 0);
    return apps.map((app) => ({ ...app, state: "unknown" as const }));
  }
  try {
    const entries = await read(token ? "/admin/api/apps" : "/_pagehub/api/apps");
    return { entries, snapshot: false };
  } catch (cause) {
    if (token || signal.aborted) throw cause;
    return { entries: await read("/_pagehub/catalog.json"), snapshot: true };
  }
}

const probeStates = new Set<AppState>(["unknown", "stopped", "starting", "healthy", "unhealthy", "stopping", "error"]);

async function loadStatus(
  id: string,
  token: string,
  signal: AbortSignal,
): Promise<AppState> {
  const base = token ? "/admin/api" : "/_pagehub/api";
  const result = await request<Pick<AppEntry, "id" | "state">>(
    `${base}/apps/${encodeURIComponent(id)}/status`, token, "GET", signal,
  );
  return result?.id === id && probeStates.has(result.state) ? result.state : "unknown";
}

export async function requestAudit(query: string, token: string, signal: AbortSignal) {
  const data = await request<{ jobs: Job[]; total: number; partial: boolean }>(
    "/admin/api/audit?" + query, token, "GET", signal,
  );
  // 审计还包含 Runner 收据和管理事件，记录号不受任务号格式限制。
  if (!Array.isArray(data?.jobs) || !Number.isSafeInteger(data.total) || data.total < data.jobs.length ||
    typeof data.partial !== "boolean" || data.jobs.some((job) => !job || typeof job.app_id !== "string" ||
      [job.id, job.action, job.state].some((value) => typeof value !== "string" || !value)))
    throw new ApiError("审计记录格式无效，请重新加载", 0);
  return data;
}

export class UnconfirmedJob extends Error {}

const jobStates = ["queued", "running", "succeeded", "error"];
function checkJob(job: Job, appId: string, action: Action, jobId?: string) {
  if (typeof job?.id !== "string" || !/^[a-f0-9]{32}$/.test(job.id) ||
    job.app_id !== appId || job.action !== action ||
    (jobId === undefined ? job.state !== "queued" : job.id !== jobId || !jobStates.includes(job.state)) ||
    (job.state === "succeeded" && (job.error || job.result?.error || (job.result?.state && job.result.state !== job.state))))
    throw new UnconfirmedJob("任务响应与提交记录不一致，请查看任务与审计");
  return job;
}

export async function runAction(
  id: string,
  action: Action,
  token: string,
  approval?: unknown,
  signal?: AbortSignal,
): Promise<Job> {
  const path = ["register", "replace", "remove"].includes(action)
    ? "/admin/api/registrations/apply"
    : `/admin/api/apps/${encodeURIComponent(id)}/${action}`;
  const job = await request<Job>(path, token, "POST", signal, approval).catch((cause) => {
    signal?.throwIfAborted();
    if (cause instanceof ApiError && cause.status >= 400 && cause.status < 500) throw cause;
    throw new UnconfirmedJob("未能确认任务是否已提交，请先查看任务与审计，避免重复操作");
  });
  return checkJob(job, id, action);
}

export interface TerminalScreen {
  state: Job["state"];
  output?: string;
  ready: boolean;
  seq: number;
  private?: boolean;
}

export async function requestTerminal(
  jobId: string, token: string, signal: AbortSignal, seq: number, payload?: { line: string } | { finish: true },
) {
  const next = await request<TerminalScreen>(
    `/admin/api/jobs/${encodeURIComponent(jobId)}/terminal`, token, payload ? "POST" : "GET",
    signal, payload && { seq, ...payload },
  );
  // 任务结束后进程会销毁终端。只有可输入的画面才能继续使用回答序号。
  const minimum = payload && "line" in payload ? seq + 1 : seq;
  if (!jobStates.includes(next?.state) || typeof next.ready !== "boolean" ||
    !Number.isSafeInteger(next.seq) || next.seq < 0 || next.seq > 128 ||
    (next.ready && (next.state !== "running" || next.seq < minimum)) ||
    (next.output !== undefined && typeof next.output !== "string") ||
    (next.private !== undefined && typeof next.private !== "boolean"))
    throw new ApiError("终端回执无效，请核对最新提示", 0);
  return next;
}

// 每次刷新拥有自己的工作队列，旧队列取消后不得回写新会话。
export async function refreshStatuses(
  apps: AppEntry[],
  token: string,
  parent: AbortSignal,
) {
  const queue = new AbortController();
  const signal = AbortSignal.any([parent, queue.signal]);
  let cursor = 0;
  async function worker() {
    while (!signal.aborted && cursor < apps.length) {
      const app = apps[cursor++]!;
      try {
        const state = await loadStatus(app.id, token, signal);
        if (!signal.aborted) app.state = state;
      } catch (cause) {
        if (signal.aborted) return;
        if (token && sessionExpired(cause)) {
          queue.abort();
          throw cause;
        }
        app.state = "unknown";
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(4, apps.length) }, worker));
}

function delay(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    signal.throwIfAborted();
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", cancel);
      resolve();
    }, ms);
    function cancel() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener("abort", cancel, { once: true });
  });
}

export async function waitForJob(
  job: Job,
  token: string,
  signal: AbortSignal,
  onProgress: (value: Job) => void,
) {
  const short = ["start", "stop", "restart"].includes(job.action);
  const deadline = Date.now() + (short ? 210_000 : 31 * 60_000);
  let interval = 1000;
  signal.throwIfAborted();
  while (job.state === "queued" || job.state === "running") {
    if (Date.now() >= deadline)
      throw new UnconfirmedJob("任务等待超时，请查看任务与审计并核对实际运行状态");
    await delay(interval, signal);
    const next = await request<Job>(`/admin/api/jobs/${encodeURIComponent(job.id)}`, token, "GET", signal).catch((cause) => {
      signal.throwIfAborted();
      if (sessionExpired(cause)) throw cause;
      throw new UnconfirmedJob("未能确认任务结果，请查看任务与审计");
    });
    signal.throwIfAborted();
    job = checkJob(next, job.app_id, job.action, job.id);
    onProgress(job);
    if (!short) interval = Math.min(5000, interval + 500);
  }
  if (job.state !== "succeeded") throw new Error(job.error || "任务执行失败");
  return job;
}
