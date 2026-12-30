import { request } from "../../api/client";
import { imagePrefix, type ImageUpload } from "../../models/presentation";
import { grayLevel } from "../snake/background";

async function prepareImage(file: File, limit: number, background = false) {
  if (!["image/png", "image/jpeg", "image/webp"].includes(file.type))
    throw new Error("请选择 PNG、JPG 或 WebP 图片");
  if (file.size > 5 * 1024 * 1024) throw new Error("图片不能超过 5 MB");
  const bitmap = await createImageBitmap(file).catch(() => {
    throw new Error("无法读取图片，请检查文件或重新选择");
  });
  try {
    const scale = Math.min(1, limit / Math.max(bitmap.width, bitmap.height));
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(bitmap.width * scale));
    canvas.height = Math.max(1, Math.round(bitmap.height * scale));
    const context = canvas.getContext("2d");
    if (!context) throw new Error("无法处理图片，请检查浏览器设置");
    context.imageSmoothingQuality = "high";
    context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    if (background) {
      // 只上传棋盘需要的灰度缩略图，不把原始彩照作为公开资源。
      const image = context.getImageData(0, 0, canvas.width, canvas.height);
      const pixels = image.data;
      for (let i = 0; i < pixels.length; i += 4) {
        pixels[i] = pixels[i + 1] = pixels[i + 2] = grayLevel(pixels, i);
        pixels[i + 3] = 255;
      }
      context.putImageData(image, 0, 0);
    }
    return canvas.toDataURL("image/png");
  } finally {
    bitmap.close();
  }
}

export async function uploadImage(file: File, token: string, signal: AbortSignal, target: Omit<ImageUpload, "png">) {
  const preview = await prepareImage(file, target.appId || target.background ? 256 : 512, target.background);
  const body: ImageUpload = { ...target, png: preview.split(",")[1] };
  const { path } = await request<{ path: string }>(
    "/admin/api/portal/images",
    token,
    "POST",
    signal,
    body,
  );
  if (!path?.startsWith(imagePrefix)) throw new Error("图片保存失败，请重试");
  return { path, preview };
}
