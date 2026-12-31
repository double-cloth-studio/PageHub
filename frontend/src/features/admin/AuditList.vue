<script setup lang="ts">
import { ref, watch } from "vue";
import RecordPager from "./RecordPager.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import SearchField from "../../ui/SearchField.vue";
import { pageSize, timeOptions, auditStates as states } from "./record-filters";
import { actionLabels, certificateMethods, type Job } from "../../models/app";
import Icon from "../../ui/Icon.vue";
defineProps<{ jobs: Job[]; total: number; loading: boolean; failed: boolean; partial: boolean }>();
const emit = defineEmits<{ filter: [query: string]; terminal: [job: Job] }>();
const labels: Record<string, string> = {
  ...actionLabels,
  "cert-setup": "配置证书",
  "cert-import": "导入证书",
  "cert-stage": "准备证书材料",
  "cert-unstage": "撤销备用材料",
  apply: "应用托管计划",
  "portal.update": "保存展示配置",
  "portal.image": "上传展示图片",
  "social.manage": "管理弹幕",
};
const query = ref("");
const state = ref("");
const action = ref("");
const days = ref("0");
const page = ref(1);
const expanded = ref(new Set<string>());
function options(values: Record<string, string>, all: string) {
  return [{ value: "", title: all, icon: "filter" }, ...Object.entries(values)
    .map(([value, title]) => ({ value, title, icon: "tasks" }))];
}
const stateOptions = options(states, "全部状态");
const actions = options(labels, "全部操作");
watch([query, state, action, days], () => { page.value = 1; });
watch([query, state, action, days, page], (_, previous, cleanup) => {
  expanded.value.clear();
  const params = new URLSearchParams({
    q: query.value.trim(), state: state.value, action: action.value, days: days.value,
    page: String(page.value), limit: String(pageSize),
  });
  const timer = setTimeout(() => emit("filter", params.toString()), previous[0] === query.value ? 0 : 260);
  cleanup(() => clearTimeout(timer));
});
function toggle(id: string) {
  if (expanded.value.has(id)) expanded.value.delete(id);
  else expanded.value.add(id);
}
function clear() {
  query.value = state.value = action.value = "";
  days.value = "0";
}
function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString("zh-CN") : "时间未知";
}
</script>
<template>
  <section class="audit-panel" aria-label="最近任务与审计" :aria-busy="loading">
    <div class="toolbar">
      <SearchField v-model="query" label="搜索应用、任务 ID、错误或操作人" />
      <SelectMenu v-model="state" label="任务状态" :options="stateOptions" />
      <SelectMenu v-model="action" label="任务操作" :options="actions" />
      <SelectMenu v-model="days" label="任务时间" :options="timeOptions" />
    </div>
    <p v-if="partial && !failed" class="message" role="status">
      <Icon name="alert" :size="17" />部分运维记录暂不可用，请稍后刷新。
    </p>
    <div class="collection-tools">
      <button v-if="query || state || action || days !== '0'" class="text-button muted" @click="clear">
        <Icon name="close" :size="15" />清空筛选
      </button>
      <RecordPager v-model="page" :total="total" :limit="pageSize" :loading="loading" />
    </div>
    <p v-if="!jobs.length && !failed" class="empty-copy" role="status">
      <Icon :name="loading ? 'clock' : 'tasks'" :size="28" />{{
        loading ? "正在读取任务…" : "没有匹配的任务记录。"
      }}
    </p>
    <div v-if="jobs.length" class="audit-table">
      <div class="audit-columns" aria-hidden="true">
        <span></span><span>操作</span><span>目标</span><span>结果</span><span>创建时间</span>
      </div>
    <article v-for="job in jobs" :key="job.id">
      <button class="audit-summary" :aria-expanded="expanded.has(job.id)" @click="toggle(job.id)">
        <Icon name="down" :size="16" />
        <strong>{{ labels[job.action] || job.action }}</strong>
        <span>{{ job.app_id === "self" ? "PageHub" : job.app_id }}</span>
        <span
          class="status"
          :data-state="
            job.state === 'succeeded' ? 'healthy' : job.state === 'error' ? 'error' : 'starting'
          "
        >
          <Icon
            :name="job.state === 'error' ? 'alert' : job.state === 'succeeded' ? 'check' : 'clock'"
            :size="16"
          />
          {{
            job.state === "running" && job.result?.request_id
              ? "状态确认中"
              : states[job.state] || job.state
          }}
        </span>
        <time :datetime="job.created_at">{{ formatTime(job.created_at) }}</time>
      </button>
      <Transition name="details">
        <div v-if="expanded.has(job.id)" class="project-details">
          <div class="details-clip">
      <dl class="facts">
        <dt>任务 ID</dt>
        <dd>
          <code>{{ job.id }}</code>
        </dd>
        <template v-if="job.terminal && ['queued','running'].includes(job.state)">
          <dt>部署交互</dt>
          <dd><button class="button" @click="emit('terminal',job)"><Icon name="terminal" :size="16" />打开终端</button></dd>
        </template>
        <template v-if="job.actor"
          ><dt>操作人</dt>
          <dd>{{ job.actor }}</dd></template
        >
        <template v-if="job.updated_at"
          ><dt>最后更新</dt>
          <dd>
            <time>{{ formatTime(job.updated_at) }}</time>
          </dd></template
        >
        <template v-if="job.error"
          ><dt>错误信息</dt>
          <dd class="error">{{ job.error }}</dd></template
        >
        <template v-if="job.result?.method && (job.action === 'cert-switch' || job.action === 'cert-issue')">
          <dt>证书策略</dt><dd>{{ certificateMethods[job.result.method as keyof typeof certificateMethods] }}</dd>
        </template>
        <template v-if="job.result?.backup"
          ><dt>已验证备份</dt>
          <dd>
            <code>{{ job.result.backup }}</code>
          </dd></template
        >
        <template v-if="job.result?.plan_sha256">
          <dt>计划摘要</dt><dd><code>{{ job.result.plan_sha256 }}</code></dd>
        </template>
        <template v-if="job.result?.request_id"
          ><dt>更新收据</dt>
          <dd>
            <code>{{ job.result.request_id }}</code>
          </dd></template
        >
        <template v-if="job.commit || job.result?.commit"
          ><dt>提交版本</dt>
          <dd>
            <code>{{ job.commit || job.result?.commit }}</code>
          </dd></template
        >
        <template v-for="change in job.changes" :key="change.id">
          <dt>{{ change.id }}</dt>
          <dd>
            {{ change.action }} · {{ change.path }}<br />
            <code>{{ change.current_commit || "未记录" }}</code> <Icon name="arrow" :size="16" />
            <code>{{ change.target_commit || "未记录" }}</code>
          </dd>
        </template>
      </dl>
          </div>
        </div>
      </Transition>
    </article>
    </div>
  </section>
</template>
