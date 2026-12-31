<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { request, sessionExpired } from "../../api/client";
import type { CertificateAction, DeploymentPlan, Job } from "../../models/app";
import { auditStates } from "./record-filters";
import Icon from "../../ui/Icon.vue";
import Brand from "../../ui/Brand.vue";
import CertificatePanel from "./CertificatePanel.vue";

const props = defineProps<{ token: string; busy: boolean }>();
const emit = defineEmits<{ notify: [message: string, tone: "error"]; expired: []; review: [plan: DeploymentPlan]; certificate: [plan: DeploymentPlan, action: CertificateAction]; audit: [] }>();
const controller = new AbortController();
const { signal } = controller;
const recent = ref<Job[]>([]);
const unavailable = ref(false);
const loading = ref(false);
const plan = ref<DeploymentPlan>();
const checked = ref("");
const change = computed(() => plan.value?.changes.find((c) => c.id === "self"));
const current = computed(() => change.value?.action === "noop");
async function check() {
  if (loading.value || props.busy) return;
  loading.value = true;
  plan.value = undefined;
  checked.value = "";
  try {
    const result = await request<DeploymentPlan>("/admin/api/apps/self/plan", props.token, "GET", signal);
    if (!result.sha256 || !result.changes.some((c) => c.id === "self"))
      throw new Error("计划缺少平台目标，请重新检查");
    plan.value = result;
    checked.value = new Date().toLocaleTimeString("zh-CN");
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    emit("notify", cause instanceof Error ? cause.message : "更新计划读取失败", "error");
  } finally {
    loading.value = false;
  }
}
onMounted(async () => {
  try {
    const result = await request<{ jobs: Job[]; partial?: boolean }>("/admin/api/audit?action=update-self&limit=3", props.token, "GET", signal);
    recent.value = result.jobs;
    unavailable.value = !!result.partial;
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) emit("expired");
    unavailable.value = true;
  }
});
onBeforeUnmount(() => controller.abort());
</script>

<template>
  <section class="platform">
    <div class="release">
      <header>
        <Brand />
        <svg class="release-snake" viewBox="0 0 190 60" fill="currentColor" aria-hidden="true" shape-rendering="crispEdges">
          <path opacity=".25" d="M1 41h14v14H1zm17 0h14v14H18z" />
          <path opacity=".5" d="M35 41h14v14H35zm0-17h14v14H35z" />
          <path opacity=".75" d="M35 7h14v14H35zm17 0h14v14H52z" />
          <path d="M69 7h14v14H69zm17 0h14v14H86zm0 17h14v14H86zm17 0h14v14h-14z" />
          <path fill="var(--page)" d="M112 27h2v2h-2zm0 6h2v2h-2z" />
          <path fill="var(--brand)" d="M154 24h14v14h-14z" />
        </svg>
        <button class="button" :class="{ primary: !checked }" :disabled="busy || loading" @click="check">
          <Icon name="reset" :size="16" />{{ loading ? "检查中…" : checked ? "重新检查" : "检查更新" }}
        </button>
      </header>
      <div v-if="checked && change" class="check-status" role="status">
        <h2 :class="{ latest: current }"><Icon :name="current ? 'check' : 'branch'" :size="19" />
          {{ current ? "已是最新版本" : "有可用更新" }}</h2>
        <span>最近检查 {{ checked }}</span>
      </div>
      <p v-else class="muted" role="status">
        {{ busy ? "平台维护任务执行中" : loading ? "正在核对本地和远程版本…" : "检查更新只会读取计划，不会重启服务。" }}
      </p>
      <div v-if="change" class="versions">
        <div>当前版本<code :title="change?.current_commit">{{ change?.current_commit?.slice(0, 12) || (checked ? "未提供" : "等待检查") }}</code></div>
        <Icon name="arrow" :size="18" />
        <div>目标版本<code :title="change?.target_commit">{{ change?.target_commit?.slice(0, 12) || (checked ? "未提供" : "等待检查") }}</code></div>
      </div>
      <button v-if="plan && !current" class="button primary" :disabled="busy" @click="emit('review', plan)">
        核对计划并更新<Icon name="arrow" :size="16" />
      </button>
    </div>
    <aside>
      <h2>维护前准备</h2>
      <ul>
        <li><Icon name="archive" :size="18" /><div><strong>保存与备份</strong>保存展示草稿，核对可用备份。</div></li>
        <li><Icon name="calendar" :size="18" /><div><strong>选择维护时间</strong>避开应用更新和备份时段。</div></li>
        <li><Icon name="logout" :size="18" /><div><strong>重新登录</strong>管理服务会重启，完成后可查任务收据。</div></li>
      </ul>
    </aside>
    <CertificatePanel :token="token" :busy="busy" @expired="emit('expired')" @certificate="(plan, action) => emit('certificate', plan, action)" />
    <div class="history">
      <header>
        <h2><Icon name="history" :size="18" />最近的平台更新</h2>
        <button class="text-button" @click="emit('audit')">任务与审计<Icon name="arrow" :size="16" /></button>
      </header>
      <p v-if="!recent.length" class="muted no-receipt">{{ unavailable ? "暂时无法读取记录" : "暂无平台更新记录" }}</p>
      <p v-for="job in recent" :key="job.id" class="receipt">
        <time>{{ new Date(job.created_at!).toLocaleString("zh-CN") }}</time>
        <code>{{ job.result?.request_id || job.id }}</code>
        <span :class="{ error: job.state === 'error' }">{{ auditStates[job.state] }}</span>
      </p>
    </div>
  </section>
</template>

<style scoped>
.platform {
  display: grid;
  grid-template-columns: minmax(0, 1.8fr) minmax(280px, 1fr);
  align-items: start;
  gap: 16px;
}
.platform > * {
  padding: clamp(16px, 2vw, 28px);
  background: var(--sheet);
  border: 1px solid var(--line);
  border-radius: 10px;
}
.platform .release {
  position: relative;
  background: var(--sheet);
  overflow: clip;
}
.release header {
  margin: calc(-1 * clamp(16px, 2vw, 28px));
  margin-bottom: 20px;
  min-height: 108px;
  padding: clamp(16px, 2vw, 28px);
  border-bottom: 1px solid var(--line);
  background: var(--raised);
}
.release-snake {
  width: clamp(76px, 11vw, 164px);
  color: var(--success);
}
.check-status {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}
.check-status span { font-size: 13px; color: var(--muted); }
.latest { color: var(--success); }
.platform aside {
  grid-column: 2;
  grid-row: 1 / 4;
  background: none;
  border: none;
  padding-block: 12px;
}
header, h2, .receipt, .versions {
  display: flex;
  align-items: center;
  gap: 12px;
  justify-content: space-between;
}
h2 {
  font-size: 17px;
  justify-content: start;
}
p, ul, .versions {
  margin-top: 16px;
}
.versions, ul {
  line-height: 1.7;
  color: var(--muted);
}
.versions {
  padding: 16px 18px;
  background: var(--surface);
  border-radius: var(--radius);
  font-size: 13px;
}
.versions > div {
  min-width: 0;
  flex: 1;
}
.versions code {
  color: var(--fg);
  display: block;
  margin-top: 6px;
}
.release > .primary { margin-top: 20px; }
li { display: flex; gap: 12px; padding-block: 16px; }
li + li { border-top: 1px solid var(--line); }
li svg { margin-top: 4px; }
li strong { display: block; color: var(--fg); margin-bottom: 4px; }
.history { grid-column: 1; }
.no-receipt { border-top: 1px solid var(--line); padding-top: 20px; }
.receipt { border-top: 1px solid var(--line); padding-top: 16px; flex-wrap: wrap; }
@media (max-width: 800px) {
  .platform { grid-template-columns: minmax(0, 1fr); }
  .platform aside { grid-column: 1; grid-row: 4; }
  .release header { min-height: 88px; }
  header { flex-wrap: wrap; }
  .versions { padding: 12px; gap: 10px; }
  .versions code { font-size: 12px; }
}
@media (max-width: 520px) {
  .release-snake { display: none; }
}
@media (max-width: 340px) {
  .versions { display: grid; }
  .versions svg { transform: rotate(90deg); }
}
</style>
