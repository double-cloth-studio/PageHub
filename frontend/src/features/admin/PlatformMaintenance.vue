<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { request, sessionExpired } from "../../api/client";
import type { DeploymentPlan, Job } from "../../models/app";
import { auditStates } from "./record-filters";
import Icon from "../../ui/Icon.vue";
import Brand from "../../ui/Brand.vue";

const props = defineProps<{ token: string; busy: boolean }>();
const emit = defineEmits<{ expired: []; review: [plan: DeploymentPlan]; audit: [] }>();
const controller = new AbortController();
const { signal } = controller;
const recent = ref<Job[]>([]);
const unavailable = ref(false);
const loading = ref(false);
const plan = ref<DeploymentPlan>();
const checked = ref("");
const error = ref("");
const change = computed(() => plan.value?.changes.find((c) => c.id === "self"));
async function check() {
  if (loading.value || props.busy) return;
  loading.value = true;
  plan.value = undefined;
  checked.value = error.value = "";
  try {
    const result = await request<DeploymentPlan>("/admin/api/apps/self/plan", props.token, "GET", signal);
    if (!result.sha256 || !result.changes.some((c) => c.id === "self"))
      throw new Error("计划缺少平台目标，请重新检查");
    plan.value = result;
    checked.value = new Date().toLocaleTimeString("zh-CN");
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    error.value = cause instanceof Error ? cause.message : "更新计划读取失败";
  } finally {
    loading.value = false;
  }
}
onMounted(async () => {
  try {
    const result = await request<{ jobs: Job[] }>("/admin/api/audit?action=update-self&limit=3", props.token, "GET", signal);
    recent.value = result.jobs;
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
        <button class="button" :disabled="busy || loading" @click="check">
          <Icon name="reset" :size="16" />{{ loading ? "检查中…" : checked ? "重新检查" : "检查更新" }}
        </button>
      </header>
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <p v-else class="muted" role="status">
        {{ busy ? "已提交更新任务" : checked ? "最近检查 " + checked : "检查更新只会读取计划，不会重启服务。" }}
      </p>
      <div class="versions">
        <div>当前版本<code :title="change?.current_commit">{{ change?.current_commit?.slice(0, 12) || (checked ? "未提供" : "等待检查") }}</code></div>
        <Icon name="arrow" :size="18" />
        <div>目标版本<code :title="change?.target_commit">{{ change?.target_commit?.slice(0, 12) || (checked ? "未提供" : "等待检查") }}</code></div>
      </div>
      <button v-if="plan" class="button primary" :disabled="busy" @click="emit('review', plan)">
        核对计划并更新<Icon name="arrow" :size="16" />
      </button>
    </div>
    <aside>
      <h2><Icon name="tools" />更新前确认</h2>
      <ul>
        <li>保存展示草稿，核对可用备份。</li>
        <li>确认目标提交，避开应用维护和备份时段。</li>
        <li>更新会重启管理服务。重新登录后可在任务与审计中查看结果和收据。</li>
      </ul>
    </aside>
    <div class="history">
      <header>
        <h2>最近的平台更新</h2>
        <button class="text-button" @click="emit('audit')">任务与审计<Icon name="arrow" :size="16" /></button>
      </header>
      <p v-if="!recent.length" class="muted">{{ unavailable ? "暂时无法读取记录" : "暂无平台更新记录" }}</p>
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
  grid-template-columns: minmax(0, 1.8fr) minmax(260px, 1fr);
  gap: 16px;
}
.platform > * {
  padding: clamp(16px, 2vw, 28px);
  background: var(--sheet);
  border: 1px solid var(--line);
  border-radius: 10px;
}
.platform .release {
  background: linear-gradient(120deg, var(--raised), var(--sheet) 75%);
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
.versions > div {
  min-width: 0;
  flex: 1;
}
.versions code {
  color: var(--fg);
  display: block;
  margin-top: 6px;
}
.release .primary { margin-top: 20px; }
ul { list-style: square; padding-left: 16px; }
li + li { margin-top: 10px; }
li::marker { color: var(--success); }
.history { grid-column: 1 / -1; }
.receipt { border-top: 1px solid var(--line); padding-top: 16px; flex-wrap: wrap; }
@media (max-width: 800px) {
  .platform { grid-template-columns: minmax(0, 1fr); }
  header { flex-wrap: wrap; }
  .versions { display: grid; }
  .versions svg { transform: rotate(90deg); }
}
</style>
