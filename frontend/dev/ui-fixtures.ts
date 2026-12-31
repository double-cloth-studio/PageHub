import type { Plugin } from "vite";
import { bodyLimit, createDemoApi } from "./demo-api";

// 仅供 dev:ui 联调。客户端示例不启动 HTTP 接口或订阅跨标签页的事件。
export function uiFixtures(): Plugin {
  const streams = new Set<import("node:http").ServerResponse>();
  const handle = createDemoApi({
    emit(event, data) {
      for (const stream of streams) stream.write("event: " + event + "\ndata: " + data + "\n\n");
    },
  });
  return {
    name: "pagehub-ui-fixtures",
    apply: "serve",
    configureServer(server) {
      server.httpServer?.on("close", () => {
        streams.forEach((stream) => stream.end());
        streams.clear();
      });
      server.middlewares.use(async (req, res, next) => {
        const url = req.url?.split("?")[0] || "";
        if (
          !/^\/(?:admin\/api|_pagehub\/api|_pagehub\/social)\//.test(url) &&
          url !== "/_pagehub/catalog.json"
        )
          return next();
        res.setHeader("Cache-Control", "no-store");
        if (url === "/_pagehub/social/events" && req.method === "GET") {
          res.writeHead(200, { "Content-Type": "text/event-stream" });
          res.write(": connected\n\n");
          streams.add(res);
          res.on("close", () => streams.delete(res));
          return;
        }
        let body = "";
        if (req.method === "POST" || req.method === "PUT") {
          try {
            req.setEncoding("utf8");
            for await (const chunk of req) {
              body += chunk;
              if (body.length > bodyLimit(url)) throw new Error("请求过大");
            }
          } catch {
            res.writeHead(400, { "Content-Type": "application/json" });
            res.end(JSON.stringify({ error: "请求格式无效" }));
            return;
          }
        }
        const response = await handle(req.url || url, {
          method: req.method,
          headers: {
            Authorization: req.headers.authorization ?? "",
            Cookie: req.headers.cookie ?? "",
            "X-CSRF-Token": String(req.headers["x-csrf-token"] ?? ""),
          },
          body,
        });
        res.writeHead(response.status, Object.fromEntries(response.headers));
        res.end(new Uint8Array(await response.arrayBuffer()));
      });
    },
  };
}
