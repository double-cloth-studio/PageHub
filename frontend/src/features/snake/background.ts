export const bitesPerSlide = 5;
export const secondsWithoutFood = 90;

// 超时只重置计时，进食次数攒满一轮才清零。
export function createSlideClock() {
  let last: number | undefined;
  let idleMs = 0;
  let bites = 0;
  return {
    get bites() {
      return bites;
    },
    pause() {
      last = undefined;
    },
    tick(now: number, ate: boolean) {
      if (ate) {
        bites++;
        idleMs = 0;
      } else if (last !== undefined) {
        idleMs += now - last;
      }
      last = now;
      if (bites === bitesPerSlide) {
        bites = 0;
        return "bite";
      }
      if (idleMs >= secondsWithoutFood * 1000) {
        idleMs = 0;
        return "timer";
      }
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

// 首页阴影按椭圆内的距离平方柔和衰减，手动游戏保留原图。
export function tileShade(distanceSquared: number | null, level = neutral, strength = 1) {
  const shadow = distanceSquared === null ? 0 : Math.max(0, 1 - distanceSquared) ** 3;
  const detail = (neutral - level) * (level > neutral ? 0.57 : 0.26) * strength;
  // 亮部多压一点，暗部最多收窄四成色差，避免深色山体在文字后方反而变亮。
  const reduction = level > neutral ? 0.6 : 0.4;
  return Math.min(26, Math.round(10 * shadow + detail * (1 - reduction * shadow)));
}
