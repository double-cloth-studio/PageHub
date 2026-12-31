<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { gsap } from "gsap";
import { bitesPerSlide } from "./background";
import { appendPixelHeart, heartFlight, type HeartProgress } from "./effects";
import BrokenHeart from "./BrokenHeart.vue";

const props = defineProps<{ progress: HeartProgress; score?: number; broken?: boolean }>();
const bar = ref<HTMLElement>();
const displayed = ref(props.score ?? 0);
const count = computed(() => props.score === undefined ? props.progress.bites : 1);
const animations = new Set<gsap.core.Timeline>();
let row: HTMLCanvasElement[] = [];
let lastLanding = 0;

function addHeart() {
  const heart = appendPixelHeart(bar.value!);
  heart.style.gridArea = `1 / ${row.length + 1}`;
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
  lastLanding = 0;
}

// 暂停、返回首页或调整窗口时直接落位，不重播上一次进食。
function settle() {
  stop();
  displayed.value = props.score ?? 0;
  if (props.broken) return;
  for (let i = 0; i < count.value; i++) addHeart();
}

function scatter(flight: gsap.core.Timeline, heart: HTMLCanvasElement, y: number, at: number) {
  pixels(heart, 6).forEach((pixel, i) => {
    const angle = i * Math.PI / 3 + 0.35;
    const radius = i % 2 ? 15 : 23;
    flight.fromTo(pixel, { y, scale: 1, opacity: 1 }, {
      x: radius * Math.cos(angle), y: y + radius * Math.sin(angle),
      scale: 0, opacity: 0, duration: 0.42, ease: "power1.out", immediateRender: false,
      onComplete: () => pixel.remove(),
    }, at);
  });
}

function collect({ bites, from }: HeartProgress) {
  if (!from) return settle();
  const heart = addHeart();
  const target = heart.getBoundingClientRect();
  const x = from.x - target.left - target.width / 2;
  const y = from.y - target.top - target.height / 2;
  const size = from.size / target.width;
  const manual = props.score !== undefined;
  // 手动模式让飞来的爱心在图标下沿碎开，给常驻爱心和数字留出空间。
  const landing = manual ? target.height + 2 : 0;
  const nearTop = from.y < 3 * from.size || (manual && y < landing + 2.4 * from.size);
  const lift = from.size * (nearTop ? 1.6 : -1.6);
  const flight = gsap.timeline({
    onComplete() {
      animations.delete(flight);
    },
  });
  animations.add(flight);

  // 先从食物中心弹起，靠近上边界时向下避让。尾迹沿同一条弧线跟随。
  const trail = pixels(heart, 4);
  const group = [heart, ...trail];
  const launch = 0.18;
  const { length, duration, easeX, easeY } = heartFlight(x, y + lift - landing);
  const stagger = Math.min(0.024, 9 * duration / Math.max(1, length));
  const travel = { duration, stagger, immediateRender: false };
  flight.fromTo(heart, { x, y, scale: 0.4 * size }, {
    y: y + lift, scale: 1.2 * size, duration: launch, ease: "back.out(1.6)",
  });
  flight.fromTo(group, { x }, { ...travel, x: 0, ease: easeX }, launch)
    .fromTo(group, { y: y + lift }, { ...travel, y: landing, ease: easeY }, launch)
    .fromTo(trail, { opacity: 1, scale: (i) => 1.4 - i * 0.25 }, {
      ...travel, opacity: 0, scale: 0, ease: "power2.in",
      onComplete: () => trail.forEach((pixel) => pixel.remove()),
    }, launch + stagger)
    .to(heart, { scale: manual ? 0.65 : 0.85, duration, ease: "power2.in" }, launch);
  const arrival = launch + duration;
  if (manual) {
    flight.to(heart, {
      scale: 0, duration: 0.09, ease: "power2.in",
      onComplete() {
        heart.remove();
        displayed.value++;
      },
    }, arrival);
    scatter(flight, heart, landing, arrival + 0.05);
    return;
  }
  flight.to(heart, { scale: 1, duration: 0.2, ease: "back.out(3)", clearProps: "transform" }, arrival);
  // 先吃到的爱心可能飞得更远，等本轮最晚落位的那颗再清空。
  lastLanding = Math.max(lastLanding, flight.endTime());
  if (!bites) {
    // 只清理本轮的爱心，下一轮可在碎光消散前飞入。
    const full = row;
    row = [];
    const start = lastLanding - flight.startTime() + 0.08;
    lastLanding = 0;
    full.forEach((item, index) => {
      const at = start + index * 0.06;
      flight.to(item, { y: -6, scale: 1.2, duration: 0.16, ease: "power2.out" }, at)
        .to(item, { scale: 0, opacity: 0, duration: 0.16, ease: "power2.in" }, at + 0.16);
      scatter(flight, item, -6, at + 0.23);
    });
    flight.call(() => full.forEach((item) => item.remove()));
  }
}

watch([() => props.progress, () => props.score, () => props.broken], ([progress], [previous]) => {
  // 退出游戏时棋盘可能在首页计数栏挂载前同步进度，由 onMounted 统一落位。
  if (!bar.value) return;
  if (props.broken || progress === previous) settle();
  else collect(progress);
});
onMounted(settle);
onBeforeUnmount(stop);
</script>

<template>
  <span
    class="bite-hearts"
    role="img"
    :aria-label="score === undefined ? `已收集 ${progress.bites} / ${bitesPerSlide} 颗爱心` : '爱心数'"
  >
    <span ref="bar" class="heart-sprites"></span>
    <template v-if="broken">
      <BrokenHeart v-for="n in count" :key="n" />
    </template>
  </span>
  <strong v-if="score !== undefined" :key="displayed" class="mono heart-count">
    {{ String(displayed).padStart(3, "0") }}
  </strong>
</template>
