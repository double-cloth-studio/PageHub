import type { Action, AppEntry, AppState, Job } from "../models/app";

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public retryAfter = 0,
  ) {
    super(message);
  }
}

export async function request<T>(
  path: string,
  token = "",
  method = "GET",
  signal?: AbortSignal,
  body?: unknown,
): Promise<T> {
  const timeout = AbortSignal.timeout(25_000);
  const response = await fetch(path, {
    method,
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
    headers: {
      ...(token.startsWith("session:")
        ? { "X-CSRF-Token": token.slice(8) }
        : token
          ? { Authorization: `Bearer ${token}` }
          : {}),
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
  }).catch((cause: unknown) => {
    if (signal?.aborted) throw cause;
    throw new ApiError(timeout.aborted ? "请求超时，请稍后重试" : "无法连接服务，请检查网络", 0);
  });
  if (!response.ok) {
    const body = (await response.json().catch(() => ({}))) as {
      error?: string;
    };
    throw new ApiError(
      body?.error || `请求失败（${response.status}）`,
      response.status,
      Number(response.headers.get("Retry-After")) || 0,
    );
  }
  return response.json() as Promise<T>;
}

export function loadApps(token: string): Promise<AppEntry[]> {
  return request<AppEntry[]>(
    token ? "/admin/api/apps" : "/_pagehub/api/apps",
    token,
  );
}

function loadStatus(
  id: string,
  token: string,
  signal: AbortSignal,
): Promise<{ state: AppState }> {
  const base = token ? "/admin/api" : "/_pagehub/api";
  return request(`${base}/apps/${encodeURIComponent(id)}/status`, token, "GET", signal);
}

export function runAction(
  id: string,
  action: Action,
  token: string,
  approval?: unknown,
  signal?: AbortSignal,
): Promise<Job> {
  return request(
    `/admin/api/apps/${encodeURIComponent(id)}/${action}`,
    token,
    "POST",
    signal,
    approval,
  );
}

// 每次刷新拥有自己的工作队列，旧队列取消后不得回写新会话。
export async function refreshStatuses(
  apps: AppEntry[],
  token: string,
  signal: AbortSignal,
) {
  let cursor = 0;
  async function worker() {
    while (!signal.aborted && cursor < apps.length) {
      const app = apps[cursor++]!;
      try {
        const status = await loadStatus(app.id, token, signal);
        if (!signal.aborted) app.state = status.state;
      } catch (cause) {
        if (signal.aborted) return;
        if (token && cause instanceof ApiError && cause.status === 401)
          throw cause;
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
  while (job.state === "queued" || job.state === "running") {
    if (Date.now() >= deadline)
      throw new Error("任务等待超时，请查看任务记录和实际运行状态");
    await delay(interval, signal);
    job = await request<Job>(`/admin/api/jobs/${encodeURIComponent(job.id)}`, token, "GET", signal);
    onProgress(job);
    if (!short) interval = Math.min(5000, interval + 500);
  }
  if (job.state !== "succeeded") throw new Error(job.error || "任务执行失败");
  return job;
}
