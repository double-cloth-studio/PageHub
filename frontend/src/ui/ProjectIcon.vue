<script setup lang="ts">
import { computed, ref } from "vue";
import { assetUrl } from "../models/presentation";
const props = defineProps<{ src?: string; name: string; id?: string }>();
const failed = ref("");
const kind = computed(() => {
  const key = props.name + " " + (props.id || "");
  return [
    /文档|docs?|wiki/i,
    /创作|studio|design/i,
    /影像|相册|gallery|photo/i,
    /随手|日记|笔记|notes?|diary/i,
    /工具|计算|tools?|calc|algebra/i,
    /实验|lab/i,
    /旧作|档案|归档|archive/i,
    /阅读|读书|read|book/i,
  ].findIndex((pattern) => pattern.test(key));
});
const initial = computed(() =>
  Array.from(props.name)
    .find((c) => /[\p{L}\p{N}]/u.test(c))
    ?.toUpperCase(),
);
const tint = computed(() => {
  const key = props.id || props.name;
  const index = Array.from(key).reduce((total, c) => total + c.codePointAt(0)!, 0) % 5;
  return ["var(--mint)", "var(--sky)", "var(--gold)", "var(--coral)", "var(--ice)"][index];
});
</script>

<template>
  <img
    v-if="src && failed !== src"
    class="project-icon"
    :key="src"
    :src="assetUrl(src)"
    alt=""
    width="40"
    height="40"
    @error="failed = src"
  />
  <svg
    v-else
    class="project-icon"
    viewBox="0 0 20 20"
    width="40"
    height="40"
    aria-hidden="true"
    shape-rendering="crispEdges"
  >
    <g v-if="kind === 0">
      <path fill="var(--coral)" d="M0 5h20v12h-8v1H8v-1H0z" />
      <path fill="var(--paper)" d="M2 2h5v1h2v1h2V3h2V2h5v13h-6v1H8v-1H2z" />
      <path
        fill="var(--ink)"
        d="M4 6h4v1H4zm0 3h4v1H4zm0 3h3v1H4zm8-6h4v1h-4zm0 3h4v1h-4zm0 3h3v1h-3zM9 4h2v12H9z"
      />
    </g>
    <g v-else-if="kind === 1">
      <path
        fill="var(--paper)"
        d="M6 1h7v1h2v1h2v2h1v2h1v5h-1v1h-5v1h-1v3h-1v1H6v-1H4v-1H3v-2H2v-2H1V7h1V5h1V3h2V2h1z"
      />
      <path fill="var(--ink)" d="M6 12h3v3H6z" />
      <path fill="var(--coral)" d="M4 6h3v3H4z" />
      <path fill="var(--gold)" d="M9 3h3v3H9z" />
      <path fill="var(--sky)" d="M13 7h3v3h-3z" />
    </g>
    <g v-else-if="kind === 2">
      <path fill="var(--gold)" d="M14 2h3v1h1v3h-1v1h-3V6h-1V3h1z" />
      <path fill="var(--pine)" d="M0 16h1v-2h2v-3h2V8h2V5h2v3h2v3h2v3h2v4H0z" />
      <path fill="var(--mint)" d="M7 18v-2h2v-2h2v-2h2v-2h2v2h2v2h1v2h2v2z" />
      <path fill="var(--ice)" d="M5 8h2V5h2v3h2v3H9v-1H7v1H5zm8 2h2v2h2v2h-2v-1h-2v1h-2v-2h2z" />
    </g>
    <g v-else-if="kind === 3" transform="rotate(45 10 10)">
      <path fill="var(--coral)" d="M7 -1h6v4H7z" />
      <path fill="var(--ice)" d="M7 2h6v2H7z" />
      <path fill="var(--gold)" d="M7 4h6v12H7z" />
      <path fill="var(--paper)" d="M8 4h1v12H8zm-1 12h6v1h-1v2H8v-2H7z" />
      <path fill="var(--steel)" d="M9 19h2v2H9z" />
    </g>
    <g v-else-if="kind === 4">
      <path fill="var(--sky)" d="M6 3h8v4h5v10H1V7h5zm2 2v2h4V5z" fill-rule="evenodd" />
      <path fill="var(--ocean)" d="M1 12h18v5H1z" />
      <path fill="var(--ice)" d="M9 10h2v4H9zM1 7h18v1H1z" />
    </g>
    <g v-else-if="kind === 5">
      <path fill="var(--sky)" d="M12 0h2v2h-2zM7 1h2v2H7z" />
      <path fill="var(--ice)" d="M6 4h8v2h-1v4h1v1h1v2h2v2h1v4H2v-4h1v-2h2v-2h1v-1h1V6H6z" />
      <path fill="var(--ocean)" d="M9 6h2v6H9z" />
      <path fill="var(--mint)" d="M7 12h6v2h2v2h1v1H4v-1h1v-2h2z" />
      <path fill="var(--ice)" d="M11 14h2v2h-2z" />
    </g>
    <g v-else-if="kind === 6">
      <path fill="var(--copper)" d="M2 6h16v12H2z" />
      <path fill="var(--gold)" d="M0 4h2V3h16v1h2v4H0z" />
      <path fill="var(--paper)" d="M0 5h20v1H0z" />
      <path fill="var(--ink)" d="M2 8h16v1H2zm5 3h6v2H7z" />
    </g>
    <g v-else-if="kind === 7">
      <path fill="var(--gold)" d="M2 13h16v5H2z" />
      <path fill="var(--sky)" d="M1 8h16v5H1z" />
      <path fill="var(--coral)" d="M3 2h16v6H3z" />
      <path fill="var(--paper)" d="M5 4h14v2H5zM3 10h14v2H3zm1 5h14v2H4z" />
    </g>
    <g v-else>
      <path :fill="tint" fill-opacity=".18" d="M1 3h2V1h14v2h2v14h-2v2H3v-2H1z" />
      <text x="10" y="14.5" text-anchor="middle" font-size="13" font-weight="600" :fill="tint">
        {{ initial || "P" }}
      </text>
    </g>
  </svg>
</template>
<style scoped>
.project-icon {
  display: block;
  object-fit: contain;
  flex: none;
  width: var(--icon-size, 40px);
  height: var(--icon-size, 40px);
  --paper: #f4e7c9;
  --ink: #756558;
  --sky: #88bce8;
  --ice: #e1eff6;
  --steel: #a8bac7;
  --mint: #91d4aa;
  --pine: #459472;
  --gold: #f6c66f;
  --copper: #c98e56;
  --ocean: #4786bb;
  --coral: #df776c;
}
</style>
