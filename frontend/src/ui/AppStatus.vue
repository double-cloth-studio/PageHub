<script setup lang="ts">
import { stateIcons, stateLabels, type AppState } from "../models/app";
import Icon from "./Icon.vue";
defineProps<{ state: AppState }>();
</script>
<template>
  <span class="status" :data-state="state">
    <Icon :name="stateIcons[state] || 'unknown'" :size="14" />
    {{ stateLabels[state] || stateLabels.unknown }}
  </span>
</template>
