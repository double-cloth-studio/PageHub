<script setup lang="ts">
import { actionLabels, type Job } from "../../models/app";
import Icon from "../../ui/Icon.vue";
defineProps<{ jobs: Job[]; loading: boolean; failed: boolean }>();
const labels: Record<string, string> = {
  ...actionLabels,
  "portal.update": "保存展示配置",
  "portal.image": "上传展示图片",
  "social.manage": "管理弹幕",
};
const states = { queued: "排队中", running: "执行中", succeeded: "成功", error: "失败" };
function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString("zh-CN") : "时间未知";
}
</script>
<template>
  <section class="audit-panel" aria-label="最近任务与审计" :aria-busy="loading">
    <p v-if="!jobs.length && !failed" class="empty-copy" role="status">
      <Icon :name="loading ? 'clock' : 'tasks'" :size="28" />{{
        loading ? "正在读取任务…" : "暂无任务记录。"
      }}
    </p>
    <details v-for="job in jobs" :key="job.id">
      <summary>
        <Icon name="down" :size="16" />
        <strong>{{ job.app_id }}</strong>
        <span>{{ labels[job.action] || job.action }}</span>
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
        <time>{{ formatTime(job.created_at) }}</time>
      </summary>
      <dl class="facts">
        <dt>任务 ID</dt>
        <dd>
          <code>{{ job.id }}</code>
        </dd>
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
        <template v-if="job.result?.backup"
          ><dt>已验证备份</dt>
          <dd>
            <code>{{ job.result.backup }}</code>
          </dd></template
        >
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
    </details>
  </section>
</template>
