<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { gsap } from "gsap";
import { bitesPerSlide } from "./background";
import { drawPixelHeart, type HeartProgress } from "./effects";

const props = defineProps<{ progress: HeartProgress; score?: number }>();
const bar = ref<HTMLElement>();
const displayed = ref(props.score ?? 0);
const animations = new Set<gsap.core.Timeline>();
let row: HTMLCanvasElement[] = [];

function addHeart() {
  const heart = document.createElement("canvas");
  heart.width = 7;
  heart.height = 6;
  heart.style.gridArea = `1 / ${row.length + 1}`;
  const colors = getComputedStyle(bar.value!);
  const ctx = heart.getContext("2d");
  if (ctx) drawPixelHeart(ctx, (name) => colors.getPropertyValue("--" + name).trim());
  bar.value!.append(heart);
  if (props.score === undefined) row.push(heart);
  return heart;
}

function pixels(heart: HTMLCanvasElement, count: number) {
  return Array.from({ length: count }, (_, i) => {
    const pixel = document.createElement("i");
    pixel.style.gridArea = heart.style.gridArea;
    if (i % 3 === 1) pixel.style.background = "var(--manual-head)";
    bar.value!.append(pixel);
    return pixel;
  });
}

function stop() {
  for (const animation of animations) animation.kill();
  animations.clear();
  bar.value!.replaceChildren();
  row = [];
}

// 暂停、返回首页或调整窗口时直接落位，不重播上一次进食。
function settle() {
  stop();
  displayed.value = props.score ?? 0;
  const count = props.score === undefined ? props.progress.bites : 1;
  for (let i = 0; i < count; i++) addHeart();
}

// 只清理本轮的爱心，下一轮可在碎光消散前飞入。
function burst(flight: gsap.core.Timeline, full: HTMLCanvasElement[], start: number) {
  full.forEach((item, index) => {
    const at = start + index * 0.06;
    flight.to(item, { y: -6, scale: 1.2, duration: 0.16, ease: "power2.out" }, at)
      .to(item, { scale: 0, opacity: 0, duration: 0.16, ease: "power2.in" }, at + 0.16);
    pixels(item, 6).forEach((pixel, i) => {
      const angle = i * Math.PI / 3 + 0.35;
      const radius = i % 2 ? 15 : 23;
      flight.fromTo(pixel, { y: -6, scale: 1, opacity: 1 }, {
        x: radius * Math.cos(angle), y: radius * Math.sin(angle) - 6,
        scale: 0, opacity: 0, duration: 0.42, ease: "power1.out", immediateRender: false,
        onComplete: () => pixel.remove(),
      }, at + 0.23);
    });
  });
  flight.call(() => full.forEach((item) => item.remove()));
}

function collect({ bites, from }: HeartProgress) {
  if (!from) return settle();
  const heart = addHeart();
  const target = heart.getBoundingClientRect();
  const x = from.x - target.left - target.width / 2;
  const y = from.y - target.top - target.height / 2;
  const size = from.size / target.width;
  const lift = from.size * (from.y < 3 * from.size ? 1.6 : -1.6);
  const flight = gsap.timeline({
    onComplete() {
      animations.delete(flight);
    },
  });
  animations.add(flight);

  // 先从食物中心弹起，靠近上边界时向下避让。尾迹沿同一条弧线跟随。
  const trail = pixels(heart, 4);
  const group = [heart, ...trail];
  const launch = 0.22;
  const stagger = Math.min(0.024, 9 / Math.hypot(x, y));
  const travel = { duration: 0.56, stagger, immediateRender: false };
  flight.fromTo(heart, { x, y, scale: 0.4 * size }, {
    y: y + lift, scale: 1.2 * size, duration: launch, ease: "back.out(1.6)",
  });
  flight.fromTo(group, { x }, { ...travel, x: 0, ease: "power1.inOut" }, launch)
    .fromTo(group, { y: y + lift }, { ...travel, y: 0, ease: "sine.out" }, launch)
    .fromTo(trail, { opacity: 1, scale: (i) => 1.4 - i * 0.25 }, {
      ...travel, opacity: 0, scale: 0, ease: "power2.in",
      onComplete: () => trail.forEach((pixel) => pixel.remove()),
    }, launch + stagger)
    .to(heart, { scale: 0.85, duration: travel.duration, ease: "power2.in" }, launch);
  const arrival = launch + travel.duration;
  const total = props.score;
  if (total !== undefined) {
    // 按本颗的到达时间入账，不等待尾迹，连续进食时也保持顺序。
    burst(flight, [heart], arrival);
    flight.call(() => { displayed.value = total; }, [], arrival + 0.25);
    return;
  }
  flight.to(heart, { scale: 1, duration: 0.2, ease: "back.out(3)", clearProps: "transform" }, arrival);
  if (!bites) {
    burst(flight, row, flight.duration() + 0.08);
    row = [];
  }
}

watch([() => props.progress, () => props.score], ([progress], [previous]) => {
  if (progress === previous) settle();
  else collect(progress);
});
onMounted(settle);
onBeforeUnmount(stop);
</script>

<template>
  <span
    ref="bar"
    class="bite-hearts"
    role="img"
    :aria-label="score === undefined ? `已收集 ${progress.bites} / ${bitesPerSlide} 颗爱心` : '爱心数'"
  ></span>
  <strong v-if="score !== undefined" :key="displayed" class="mono heart-count">
    {{ String(displayed).padStart(3, "0") }}
  </strong>
</template>
