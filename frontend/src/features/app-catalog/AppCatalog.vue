<script setup lang="ts">
import { ref } from "vue";
import type { Action, AppEntry, MaintenanceAction } from "../../models/app";
import { actionLabels, kindLabels } from "../../models/app";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import AppStatus from "../../ui/AppStatus.vue";
import Icon from "../../ui/Icon.vue";
defineProps<{ apps: AppEntry[]; busy: Record<string, boolean> }>();
defineEmits<{
  action: [app: AppEntry, action: Action];
  maintenance: [app: AppEntry, action: MaintenanceAction];
}>();
const expanded = ref("");
const operations = ["start", "stop", "restart"] as const;
</script>
<template>
  <div class="app-table">
    <div class="app-columns" aria-hidden="true">
      <span>应用</span><span>类型与路径</span><span>运行状态</span><span>操作</span>
    </div>
    <ul class="app-list" aria-label="应用列表">
      <li
        v-for="(app, index) in apps"
        :key="app.id"
        :style="{ '--order': Math.min(index, 6) }"
        :aria-busy="busy[app.id]"
      >
        <div class="app-row">
          <div class="app-info">
            <ProjectIcon :src="app.iconPath" :name="app.name" :id="app.id" />
            <div>
              <h2>
                <a :href="app.publicUrl || app.path" target="_blank" rel="noopener">{{
                  app.name
                }}</a>
              </h2>
              <p v-if="app.description">{{ app.description }}</p>
            </div>
          </div>
          <div class="app-path">
            <p>{{ kindLabels[app.kind] }} · {{ app.startup === "always" ? "常驻" : "按需" }}</p>
            <code>{{ app.path }}</code>
          </div>
          <AppStatus :state="app.state" />
          <div class="app-actions">
            <a
              class="text-button"
              :href="app.publicUrl || app.path"
              target="_blank"
              rel="noopener"
              :aria-label="`访问 ${app.name}`"
              ><Icon name="external" :size="15" />访问</a
            >
            <button
              v-for="action in operations.filter((op) => app.actions?.includes(op))"
              :key="action"
              :disabled="busy[app.id]"
              class="text-button"
              @click="$emit('action', app, action)"
            >
              <Icon
                :name="action === 'start' ? 'play' : action === 'stop' ? 'stop' : 'reset'"
                :size="16"
              />{{ actionLabels[action] }}
            </button>
            <button
              v-if="app.managed"
              class="text-button"
              :aria-expanded="expanded === app.id"
              @click="expanded = expanded === app.id ? '' : app.id"
            >
              <Icon name="more" :size="16" />更多
            </button>
          </div>
        </div>
        <div v-if="app.managed && expanded === app.id" class="app-maintenance">
          <p>
            托管版本 <code>{{ app.commit || "未知" }} · {{ app.driver }}</code>
          </p>
          <div>
            <button
              v-for="operation in ['update', 'backup'] as const"
              :key="operation"
              class="button"
              :disabled="busy[app.id]"
              @click="$emit('maintenance', app, operation)"
            >
              <Icon :name="operation === 'backup' ? 'archive' : 'upload'" :size="16" />{{
                actionLabels[operation]
              }}
            </button>
          </div>
          <div class="risk-actions">
            <button
              v-if="app.kind === 'compose'"
              class="text-button danger"
              :disabled="busy[app.id]"
              @click="$emit('maintenance', app, 'restore')"
            >
              <Icon name="restore" :size="16" />恢复备份
            </button>
            <button
              class="text-button danger"
              :disabled="busy[app.id]"
              @click="$emit('maintenance', app, 'rollback')"
            >
              <Icon name="reset" :size="16" />回滚
            </button>
            <button
              class="text-button danger"
              :disabled="busy[app.id]"
              @click="$emit('maintenance', app, 'uninstall')"
            >
              <Icon name="trash" :size="16" />卸载
            </button>
          </div>
        </div>
      </li>
    </ul>
  </div>
</template>
