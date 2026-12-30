<script setup lang="ts">
defineProps<{ name: string; size?: number }>();
const paths: Record<string, string> = {
  expand: "M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5",
  shrink: "M4 9h5V4m6 0v5h5m0 6h-5v5m-6 0v-5H4",
  terminal: "M2 4h20v16H2zM6 9l3 3-3 3m6 0h5",
  site: "M3 4h18v16H3zM3 9h18M6 6.5h.1M9 6.5h.1M7 13h5M7 16h10",
  npm: "m12 2 9 5v10l-9 5-9-5V7zM8.5 15V9h7v6M12 9v6",
  network: "M9 3h6v6H9zM3 15h6v6H3zM15 15h6v6h-6zM12 9v3m-6 3v-3h12v3",
  folder: "M3 5h7l2 3h9v12H3zM3 11h18",
  home: "M3 11 12 3l9 8M5 10v11h5v-7h4v7h5V10",
  edit: "m15 5 4 4M4 20l4-1 13-13-4-4L4 15zM13 20h8",
  top: "M4 4h16M12 21V9m-5 5 5-5 5 5",
  bottom: "M4 20h16M12 3v12m-5-5 5 5 5-5",
  eye: "M2 12q10-16 20 0-10 16-20 0ZM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0",
  hidden: "M3 3l18 18M5 7q-2 2-3 5 7 11 15 5M9 5q8-2 13 7l-2 3",
  calendar: "M4 5h16v16H4zM8 3v4m8-4v4M4 10h16M8 14h2m4 0h2M8 17h2",
  history: "M3 12a9 9 0 1 0 2-6L3 8m0-5v5h5m4-1v6l4 2",
  branch: "M6 3v13m0 4a2 2 0 1 0 0-4 2 2 0 1 0 0 4Zm12-12a2 2 0 1 0 0-4 2 2 0 1 0 0 4Zm0 0c0 8-8 3-11 8",
  filter: "M3 4h18l-7 8v8l-4-2v-6z",
  key: "M14 13a5.5 5.5 0 1 0-3-3l-8 8v3h4v-3h3v-2zM16 7h.01",
  box: "m3 7 9-5 9 5v10l-9 5-9-5zM3 7l9 5 9-5M12 12v10",
  layers: "m2 7 10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5",
  trash: "M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7",
  archive: "M3 4h18v5H3zM5 9v11h14V9m-9 4h4",
  upload: "M12 16V3m-6 6 6-6 6 6M4 15v5h16v-5",
  camera: "M3 6h4l2-3h6l2 3h4a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1Zm13 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0Z",
  restore: "M12 3v13m-6-6 6 6 6-6M4 15v5h16v-5",
  speed: "M3 18a10 10 0 1 1 18 0H3zm9-4 5-6",
  trophy: "M7 3h10v6a5 5 0 1 1-10 0zM7 5H3v2a5 5 0 0 0 5 5M17 5h4v2a5 5 0 0 1-5 5M12 14v6m-5 1h10",
  list: "M8 6h13M8 12h13M8 18h13M3 6h1m-1 6h1m-1 6h1",
  square: "M5 5h14v14H5z",
  stop: "M5 5h14v14H5z",
  unknown: "M12 17h.01M9 9a3 3 0 1 1 4 2.8q-1 .3-1 2M3 3h18v18H3z",
  alert: "M12 3 1.5 21h21L12 3ZM12 10v4m0 3v.2",
  partial: "M3 3h18v18H3zM3 21 21 3M10 21 21 10M16 21l5-5",
  clock: "M12 7v5l4 2M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0",
  northeast: "M5 19 19 5M6 5h13v13",
  center: "M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5M10 10h4v4h-4z",
  move: "M12 2v20M2 12h20M9 5l3-3 3 3M9 19l3 3 3-3M5 9l-3 3 3 3m14-6 3 3-3 3",
  settings: "M3 7h4m4 0h10M3 17h10m4 0h4M7 5h4v4H7zm6 10h4v4h-4z",
  tasks: "M8 5H4v16h16V5h-4M8 3h8v4H8zM8 12h8m-8 4h5",
  tools: "M21 5l-4 4-2-2 4-4a6 6 0 0 0-8 7L3 18a2.1 2.1 0 0 0 3 3l8-8a6 6 0 0 0 7-8Z",
  logout: "M10 4H4v16h6m-1-8h12m-5-5 5 5-5 5",
  more: "M4 12h.3m7.4 0h.3m7.4 0h.3",
  grip: "M9 5v.4M9 12v.4M9 19v.4M15 5v.4M15 12v.4M15 19v.4",
  arrowUp: "M12 20V4m-7 7 7-7 7 7",
  arrowDown: "M12 4v16m-7-7 7 7 7-7",
  arrow: "M5 12h14m-6-6 6 6-6 6",
  back: "M19 12H5m6-6-6 6 6 6",
  close: "m6 6 12 12M6 18 18 6",
  plus: "M12 5v14M5 12h14",
  minus: "M5 12h14",
  search: "m16 16 4 4M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0",
  grid: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  reset: "M4 10a8 8 0 1 1 2 8M4 3v7h7",
  pause: "M8 5v14M16 5v14",
  play: "m8 5 11 7-11 7Z",
  external: "M14 3h7v7m0-7L10 14M10 3H3v18h18v-7",
  message: "M4 4h16v12H9l-5 4Z",
  check: "m5 12 4 4L19 6",
  code: "m8 5-7 7 7 7m8-14 7 7-7 7m-3-17-2 20",
  github:
    "M9 19c-4 1-4-2-6-2m12 4v-3.4c0-1 .1-1.8-.5-2.5 3.1-.4 6.5-1.5 6.5-7a5.5 5.5 0 0 0-1.5-3.8c.2-.7.6-2.4-.2-3.8 0 0-1.3-.4-4.3 1.5a15 15 0 0 0-8 0C4 .1 2.7.5 2.7.5c-.8 1.4-.4 3.1-.2 3.8A5.5 5.5 0 0 0 1 8.1c0 5.5 3.4 6.6 6.5 7-.6.7-.6 1.5-.5 2.5V21",
  up: "m6 14 6-6 6 6",
  down: "m6 10 6 6 6-6",
  lock: "M5 10h14v11H5ZM8 10V6a4 4 0 0 1 8 0v4M12 14v3",
};
</script>
<template>
  <svg
    :data-icon="name"
    :width="size || 20"
    :height="size || 20"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    :stroke-width="name === 'more' || name === 'grip' ? 3 : 1.7"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path :d="paths[name]" :fill="name === 'square' ? 'currentColor' : 'none'" />
  </svg>
</template>
