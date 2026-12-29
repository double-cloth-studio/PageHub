<script setup lang="ts">
import { stateLabels, type AppState } from "../models/app";
import Icon from "./Icon.vue";
defineProps<{ state: AppState }>();
const icons: Record<AppState, string> = {
  healthy: "square",
  stopped: "stop",
  starting: "clock",
  stopping: "clock",
  unhealthy: "alert",
  error: "alert",
  unknown: "unknown",
};
</script>
<template>
  <span class="status" :data-state="state">
    <Icon :name="icons[state] || 'unknown'" :size="14" />
    {{ stateLabels[state] || stateLabels.unknown }}
  </span>
</template>
