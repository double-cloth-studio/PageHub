import { createServer } from "node:http";

const port = Number(process.env.PORT || 3000);
createServer((request, response) => {
  response.setHeader("Content-Type", "text/plain; charset=utf-8");
  response.end(request.url === "/health" ? "ok" : "PageHub · npm start\n");
}).listen(port, process.env.HOST || "127.0.0.1");
