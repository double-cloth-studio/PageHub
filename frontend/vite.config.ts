import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import { uiFixtures } from "./dev/ui-fixtures";

export default defineConfig(({ mode }) => ({
  plugins: [vue(), ...(mode === "ui" ? [uiFixtures()] : [])],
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
