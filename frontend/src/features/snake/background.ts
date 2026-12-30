export const bitesPerSlide = 3;
export const secondsPerSlide = 60;

// 复用蛇移动时钟，暂停期间不累计时间。两种触发条件共用一次重置。
export function createSlideClock() {
  let last: number | undefined;
  let elapsed = 0;
  let bites = 0;
  return {
    pause() {
      last = undefined;
    },
    tick(now: number, ate: boolean) {
      if (last !== undefined) elapsed += now - last;
      last = now;
      if (ate) bites++;
      if (bites < bitesPerSlide && elapsed < secondsPerSlide * 1000) return;
      const trigger = bites >= bitesPerSlide ? "bite" : "timer";
      elapsed = bites = 0;
      return trigger;
    },
  };
}

// 透明区域使用棋盘原色。上传缩略图与棋盘取样共用相同的灰度换算。
const neutral = 96;

export function grayLevel(pixels: Uint8ClampedArray, i: number) {
  const light = pixels[i] * 0.2126 + pixels[i + 1] * 0.7152 + pixels[i + 2] * 0.0722;
  return Math.round(neutral + (light - neutral) * (pixels[i + 3] / 255));
}

// 只在图片或棋盘尺寸变化时取样。内置风景顶部对齐以保留山峰，自定义图片居中裁切。
export function sampleBackground(image: HTMLImageElement, columns: number, rows: number, focus?: number) {
  const canvas = document.createElement("canvas");
  canvas.width = columns;
  canvas.height = rows;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  ctx.imageSmoothingQuality = "high";
  const scale = Math.max(columns / image.naturalWidth, rows / image.naturalHeight);
  const width = image.naturalWidth * scale;
  const height = image.naturalHeight * scale;
  const left = (columns - width) * (focus ?? 0.5);
  const top = focus === undefined ? (rows - height) / 2 : 0;
  ctx.drawImage(image, left, top, width, height);
  const pixels = ctx.getImageData(0, 0, columns, rows).data;
  const levels = new Uint8Array(columns * rows);
  for (let i = 0; i < levels.length; i++) levels[i] = grayLevel(pixels, i * 4);
  return levels;
}

// 亮部比暗部多留几级，避免山体和倒影都压成黑色。资料后方与反色阶段收窄色差。
export function tileShade(distance: number, level = neutral, strength = 1) {
  const center = Math.max(0, 1 - distance * 1.4);
  const detail =
    (neutral - level) * (level > neutral ? 0.57 : 0.26) * (1 - 0.8 * center * center) * strength;
  return Math.min(26, Math.round(16 * center + detail));
}
