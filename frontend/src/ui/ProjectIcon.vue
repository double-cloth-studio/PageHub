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
      <!-- 打开的书，封面与两侧纸页错开一格。 -->
      <path fill="var(--brick)" d="M0 5h20v12h-8v1H8v-1H0z" />
      <path fill="var(--coral)" d="M0 4h20v12h-8v1H8v-1H0z" />
      <path fill="var(--sand)" d="M1 4h18v11h-7v1H8v-1H1z" />
      <path fill="var(--paper)" d="M2 3h5v1h2v1h2V4h2V3h5v11h-6v1H8v-1H2z" />
      <path fill="var(--white)" d="M2 3h5v1h2v1h1v10H9v-1H8v-1H2zm10 1h1V3h5v1h-5v1h-1z" />
      <path fill="var(--sand)" d="M9 5h2v10H9z" />
      <path fill="var(--ink)" d="M3 6h4v1H3zm0 3h5v1H3zm0 2h4v1H3zm9-2h5v1h-5zm0 2h4v1h-4z" />
      <path fill="var(--pine)" d="M14 3h3v5h-1V7h-1v1h-1z" />
    </g>
    <g v-else-if="kind === 1">
      <!-- 调色板和斜放的画笔。 -->
      <path fill="var(--copper)" d="M6 3h6v1h3v2h2v2h1v5h-2v1h-5v3h-1v1H5v-1H3v-2H1V8h1V6h2V4h2z" />
      <path fill="var(--paper)" d="M6 2h6v1h2v1h2v2h1v2h1v4h-2v1h-5v1h-1v2H9v1H5v-1H3v-2H2v-2H1V8h1V6h1V4h2V3h1z" />
      <path fill="var(--white)" d="M6 2h6v1H6v1H5v1H3V4h2V3h1zM2 6h1v2H2V6z" />
      <path fill="var(--coral)" d="M4 5h3v3H4z" />
      <path fill="var(--gold)" d="M9 4h3v3H9z" />
      <path fill="var(--pine)" d="M3 10h3v3H3z" />
      <path fill="var(--ocean)" d="M9 9h3v3H9z" />
      <path fill="var(--ink)" d="M6 13h3v2H6z" />
      <path fill="var(--steel)" d="M12 13h1v-2h1V9h1V7h1V5h1V3h2v3h-1v2h-1v2h-1v2h-1v2h-3z" />
      <path fill="var(--coral)" d="M14 9h1V7h1V5h1V3h1V2h1v3h-1v2h-1v2h-1v1h-2z" />
      <path fill="var(--ice)" d="M13 11h1v-1h1v2h-1v1h-1z" />
      <path fill="var(--sky)" d="M12 14h1v-1h2v3h-1v1h-1v1h-3v-1h1v-2h1z" />
      <path fill="var(--ocean)" d="M10 17h2v-1h1v-1h2v1h-1v1h-1v1h-3z" />
    </g>
    <g v-else-if="kind === 2">
      <!-- 相纸里的日出和两座雪山。 -->
      <path fill="var(--steel)" d="M2 3h16v1h1v13h-1v1H2v-1H1V4h1z" />
      <path fill="var(--ice)" d="M2 2h16v1h1v13h-1v1H2v-1H1V3h1z" />
      <path fill="var(--sky)" d="M2 4h16v11H2z" />
      <path fill="var(--gold)" d="M13 5h2v1h1v2h-1v1h-2V8h-1V6h1z" />
      <path fill="var(--white)" d="M4 6h3v1H4zm9-1h2v1h-2z" />
      <path fill="var(--ocean)" d="M2 13h1v-1h1v-1h1v-1h1V9h1V8h2v1h1v1h1v1h1v1h1v1h1v2H2z" />
      <path fill="var(--ice)" d="M5 10h1V9h1V8h2v1h1v1h1v1H9v-1H7v1H5z" />
      <path fill="var(--pine)" d="M8 15v-1h1v-1h2v-1h1v-1h1v-1h2v1h1v1h1v1h1v2z" />
      <path fill="var(--mint)" d="M2 13h3v-1h2v1h2v1h2v1H2zm10-2h1v-1h2v1h1v1h-4z" />
    </g>
    <g v-else-if="kind === 3">
      <!-- 线装笔记本和铅笔，斜线也按整数像素铺排。 -->
      <path fill="var(--brick)" d="M3 2h12v1h1v15H3v-1H2V3h1z" />
      <path fill="var(--coral)" d="M3 2h12v14H3z" />
      <path fill="var(--sand)" d="M5 3h10v14H5z" />
      <path fill="var(--paper)" d="M5 2h9v14H5z" />
      <path fill="var(--white)" d="M5 2h9v1H5zM3 5h3v1H3zm0 4h3v1H3zm0 4h3v1H3z" />
      <path fill="var(--ink)" d="M7 5h5v1H7zm0 3h4v1H7zm0 3h2v1H7zM9 16v-2h1v-1h1v-1h1v-1h1v-1h1v6z" />
      <path fill="var(--gold)" d="M10 15v-2h1v-1h1v-1h1v-1h1V9h1V8h1V7h2v3h-1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-2z" />
      <path fill="var(--copper)" d="M12 15h1v-1h1v-1h1v-1h1v-1h1v-1h1v1h-1v1h-1v1h-1v1h-1v1h-1v1h-1z" />
      <path fill="var(--ice)" d="M10 14h1v1h1v1H9v-1h1zm5-6h1V7h2v1h1v2h-2V9h-2z" />
      <path fill="var(--coral)" d="M16 6h1V5h2v1h1v2h-2V7h-2z" />
      <path fill="var(--ink)" d="M9 16h1v1H9z" />
    </g>
    <g v-else-if="kind === 4">
      <!-- 工具箱的金属提手、搭扣和箱盖。 -->
      <path fill="var(--steel)" d="M6 7V3h1V2h6v1h1v4h-2V4H8v3z" />
      <path fill="var(--ice)" d="M7 2h6v1H7zM6 4h1v2H6z" />
      <path fill="var(--navy)" d="M1 8h18v9h-1v1H2v-1H1z" />
      <path fill="var(--ocean)" d="M1 12h17v4H2v-1H1z" />
      <path fill="var(--sky)" d="M2 6h16v1h1v4H1V7h1z" />
      <path fill="var(--ice)" d="M2 6h16v1H2zM1 7h1v3H1z" />
      <path fill="var(--navy)" d="M4 9h3v5H4zm9 0h3v5h-3z" />
      <path fill="var(--gold)" d="M4 9h3v4H4zm9 0h3v4h-3z" />
      <path fill="var(--white)" d="M4 9h3v1H4zm9 0h3v1h-3z" />
    </g>
    <g v-else-if="kind === 5">
      <!-- 烧瓶、溶液与气泡。 -->
      <path fill="var(--mint)" d="M7 1h2v2H7zm5-1h1v1h-1zM15 4h2v2h-2z" />
      <path fill="var(--sky)" d="M6 4h8v2h-1v4h1v1h1v1h1v2h1v1h1v3h-1v1H3v-1H2v-3h1v-1h1v-2h1v-1h1v-1h1V6H6z" />
      <path fill="var(--ice)" d="M6 4h8v1H6zm1 2h2v5H8v1H7v1H6v1H5v2H4v1h12v1H3v-3h1v-2h1v-1h1v-1h1z" />
      <path fill="var(--navy)" d="M9 6h2v4h1v1h1v2H7v-1h1v-1h1z" />
      <path fill="var(--pine)" d="M7 12h3v1h3v-1h1v1h1v2h1v2H4v-2h1v-1h1v-1h1z" />
      <path fill="var(--mint)" d="M7 12h3v1h3v-1h1v2h1v2H5v-2h1v-1h1z" />
      <path fill="var(--white)" d="M8 13h2v2H8zm4 2h1v1h-1zm-2-6h1v1h-1z" />
    </g>
    <g v-else-if="kind === 6">
      <!-- 带标签、文件夹和分层盒盖的归档箱。 -->
      <path fill="var(--copper)" d="M2 3h6v1h2v1h8v12h-1v1H3v-1H2z" />
      <path fill="var(--paper)" d="M4 4h4v1h8v3H4z" />
      <path fill="var(--gold)" d="M2 9h15v8H3v-1H2z" />
      <path fill="var(--ink)" d="M2 9h16v1H2z" />
      <path fill="var(--copper)" d="M1 6h18v3H1zM6 12h8v4H6z" />
      <path fill="var(--gold)" d="M1 6h17v2H1z" />
      <path fill="var(--white)" d="M1 6h17v1H1zM6 11h8v4H6z" />
      <path fill="var(--ink)" d="M8 12h4v1H8z" />
    </g>
    <g v-else-if="kind === 7">
      <!-- 反向堆放的书与垂下的书签。 -->
      <path fill="var(--copper)" d="M3 12h15v6H3v-1H2v-4h1z" />
      <path fill="var(--gold)" d="M3 12h15v1H5v3h13v1H3v-1H2v-3h1z" />
      <path fill="var(--ocean)" d="M1 7h15v1h1v4h-1v1H1z" />
      <path fill="var(--sky)" d="M1 7h15v1h1v3h-1v1H1z" />
      <path fill="var(--brick)" d="M4 2h15v6H4V7H3V3h1z" />
      <path fill="var(--coral)" d="M4 2h15v1H6v3h13v1H4V6H3V3h1z" />
      <path fill="var(--sand)" d="M6 3h12v3H6zM2 8h12v3H2zm3 5h12v3H5z" />
      <path fill="var(--paper)" d="M6 4h12v2H6zM2 9h12v2H2zm3 5h12v2H5z" />
      <path fill="var(--pine)" d="M12 4h3v5h-1V8h-1v1h-1z" />
    </g>
    <g v-else>
      <path :fill="tint" fill-opacity=".18" d="M1 4h1V2h2V1h12v1h2v2h1v12h-1v2h-2v1H4v-1H2v-2H1z" />
      <path :fill="tint" fill-opacity=".4" d="M4 1h12v1H4zM2 2h2v1H2zm14 0h2v1h-2zM1 4h1v12H1z" />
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
  --white: #fff8e9;
  --sand: #debf94;
  --ink: #756558;
  --sky: #88bce8;
  --ice: #e1eff6;
  --steel: #a8bac7;
  --mint: #91d4aa;
  --pine: #459472;
  --gold: #f6c66f;
  --copper: #c98e56;
  --ocean: #4786bb;
  --navy: #325879;
  --coral: #df776c;
  --brick: #ac5154;
}
</style>
