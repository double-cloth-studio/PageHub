import { cpSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";
import vue from "@vitejs/plugin-vue";
import { uiFixtures } from "./dev/ui-fixtures";

// Vite 默认会把 public 下被 Git 忽略的个人头像也复制到发布目录。
const publicDir = fileURLToPath(new URL("./public", import.meta.url));
const publicAssets: Plugin = {
  name: "pagehub-public-assets",
  apply: "build",
  config: () => ({ build: { copyPublicDir: false } }),
  writeBundle({ dir }) {
    if (!dir) return;
    cpSync(publicDir, dir, {
      recursive: true,
      filter: (path) => path !== join(publicDir, "assets", "avatar.webp"),
    });
  },
};

export default defineConfig(({ mode }) => ({
  plugins: [vue(), publicAssets, ...(mode === "ui" ? [uiFixtures()] : [])],
  ...(mode === "example" && {
    base: "./",
    appType: "mpa" as const,
    envDir: false as const,
    build: { outDir: "../dist/example", emptyOutDir: true },
  }),
  server: {
    proxy: mode === "ui" || mode === "example" ? undefined : {
      "/_pagehub/api": "http://127.0.0.1:8091",
      "/_pagehub/social": "http://127.0.0.1:8091",
      "/admin/api": "http://127.0.0.1:8091",
    },
  },
}));
