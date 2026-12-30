<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { actionLabels, type Action, type AppEntry, type MaintenanceAction } from "../../models/app";
import { searchProjects } from "../projects/project-search";
import AppCatalog from "../app-catalog/AppCatalog.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import SearchField from "../../ui/SearchField.vue";
import Icon from "../../ui/Icon.vue";
import RecordPager from "./RecordPager.vue";
import SelectionBar from "./SelectionBar.vue";
import { appType, states, operations, typeOptions, type Operation } from "./applications";
import { pageSize } from "./record-filters";

const props = defineProps<{
  apps: AppEntry[];
  busy: Record<string, boolean>;
  loading: boolean;
  failed: boolean;
  batching: boolean;
}>();
const emit = defineEmits<{
  action: [app: AppEntry, action: Action];
  edit: [app: AppEntry, mode: "replace" | "remove", refresh?: boolean];
  maintenance: [app: AppEntry, action: MaintenanceAction];
  batch: [apps: AppEntry[], operation: Operation];
}>();
const query = ref("");
const kind = ref("all");
const state = ref("all");
const page = ref(1);
const selected = ref(new Set<string>());
const types = [{ title: "全部类型", value: "all", icon: "grid" }, ...typeOptions];
const filtered = computed(() => searchProjects(props.apps.filter(
  (app) => (kind.value === "all" || kind.value === appType(app)) &&
    (state.value === "all" || state.value === app.state),
), query.value));
const rows = computed(() => filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize));
const picked = computed(() => filtered.value.filter((app) => selected.value.has(app.id)));
watch([query, kind, state], () => {
  page.value = 1;
  selected.value.clear();
});
watch(filtered, (apps) => {
  page.value = Math.min(page.value, Math.max(1, Math.ceil(apps.length / pageSize)));
  const visible = new Set(apps.map((app) => app.id));
  for (const id of selected.value) if (!visible.has(id)) selected.value.delete(id);
});
watch(() => props.batching, (busy) => { if (!busy) selected.value.clear(); });
function clear() {
  query.value = "";
  kind.value = state.value = "all";
}
</script>

<template>
  <div class="toolbar">
    <SearchField v-model="query" label="搜索应用、ID 或路径" />
    <SelectMenu v-model="kind" label="应用类型" :options="types" icon="filter" />
    <SelectMenu v-model="state" label="运行状态" :options="states" />
  </div>
  <div class="collection-tools">
  <SelectionBar v-if="rows.length" paged v-model="selected" :ids="rows.map((app) => app.id)" :disabled="batching">
    <button v-for="op in operations" :key="op" class="text-button"
      :disabled="batching || !picked.some((app) => app.actions?.includes(op) && !busy[app.id])"
      @click="emit('batch', picked, op)">
        <Icon :name="op === 'start' ? 'play' : op === 'stop' ? 'stop' : 'reset'" :size="16" />批量{{ actionLabels[op] }}
      </button>
  </SelectionBar>
    <RecordPager v-model="page" :total="filtered.length" :limit="pageSize" :loading="loading" />
  </div>
  <AppCatalog v-if="rows.length" v-model:selected="selected" :apps="rows" :busy="busy"
    :batching="batching" @action="(app, op) => emit('action', app, op)"
    @edit="(app, mode, refresh) => emit('edit', app, mode, refresh)"
    @maintenance="(app, op) => emit('maintenance', app, op)" />
  <p v-else-if="loading" class="empty-copy" role="status"><Icon name="clock" />正在加载应用…</p>
  <p v-else-if="!failed" class="empty-copy">
    <Icon name="search" :size="28" />{{ apps.length ? "没有匹配的应用。" : "暂无已登记的应用。" }}
    <button v-if="apps.length" class="text-button" @click="clear">清空筛选</button>
  </p>
</template>
