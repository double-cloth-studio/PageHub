import { execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";

const { values } = parseArgs({ options: { build: { type: "boolean" }, port: { type: "string" } } });
const port = Number(values.port ?? 15175);
if (!Number.isInteger(port) || port < 0 || port > 65535) throw new Error("请指定有效端口");

process.chdir(fileURLToPath(new URL("../", import.meta.url)));
if (!existsSync("node_modules/vite/package.json")) {
  console.log("首次启动，正在按 frontend/package-lock.json 安装前端依赖…");
  execFileSync(process.execPath, [process.env.npm_execpath, "ci"], { stdio: "inherit" });
}

// 本地预览和 Pages 使用同一份静态构建，避免依赖 Vite 开发服务器的模拟接口。
const { build, preview } = await import("vite");
await build({ mode: "example" });
if (!values.build) {
  const server = await preview({
    mode: "example",
    preview: { host: "127.0.0.1", port, strictPort: values.port !== undefined },
  });
  console.log("PageHub 示例已启动。修改仅在当前标签页生效，刷新即可还原。");
  server.printUrls();
}
