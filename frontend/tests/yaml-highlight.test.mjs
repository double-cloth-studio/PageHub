import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { highlightYaml } = await loadModule("../src/ui/yaml-highlight.ts");

function tokens(text) {
  const result = highlightYaml(text);
  assert.equal(result.map(token => token.text).join(""), text);
  return result.filter(token => token.kind).map(({ kind, text }) => [kind, text]);
}

test("Compose 键名、镜像、端口和链接中的冒号按各自语义着色", () => {
  const text = [
    "services:",
    "  web: # 服务",
    "    image: registry.example.org:5000/web:1.2",
    '    ports: ["8080:80", 443]',
    "    environment: {DEBUG: false, URL: https://example.org/#home}",
    "    volumes:",
    "      - data:/app:ro",
  ].join("\n");
  assert.deepEqual(tokens(text), [
    ["key", "services"], ["key", "web"], ["comment", "# 服务"],
    ["key", "image"], ["string", "registry.example.org:5000/web:1.2"],
    ["key", "ports"], ["string", '"8080:80"'], ["number", "443"],
    ["key", "environment"], ["key", "DEBUG"], ["literal", "false"],
    ["key", "URL"], ["string", "https://example.org/#home"],
    ["key", "volumes"], ["string", "data:/app:ro"],
  ]);
});

test("区分引号内的注释符、转义字符、变量和 YAML 引用", () => {
  assert.deepEqual(tokens([
    "x-env: &env", "  <<: *base", '  "PORT": ${PORT:-80}',
    "  MSG: 'it''s #1'", '  NAME: "a \\"#\\" b" # 备注', "  VALUE: null",
  ].join("\n")), [
    ["key", "x-env"], ["anchor", "&env"], ["key", "<<"], ["anchor", "*base"],
    ["key", '"PORT"'], ["string", "${PORT:-80}"], ["key", "MSG"], ["string", "'it''s #1'"],
    ["key", "NAME"], ["string", '"a \\"#\\" b"'], ["comment", "# 备注"],
    ["key", "VALUE"], ["literal", "null"],
  ]);
});

test("未闭合的引号、空行、缩进和标签原样保留", () => {
  for (const text of ["", "\n\n", "  \t  \n", 'key: "未完成 #', "key: '未完成",
    "key: <img src=x> & </textarea>\n", "    command: [echo, ", " - 1234:80\n\n"]) tokens(text);
});

test("滚入多行命令中间时只返回可见行，缩进结束后恢复键名高亮", () => {
  const source = "services:\n  web:\n    command: |-\n      echo ok\n\n      # shell\n    init: true\n";
  const visible = highlightYaml(source, 5, 2);
  assert.equal(visible.map(token => token.text).join(""), "      # shell\n    init: true");
  assert.deepEqual(visible.filter(token => token.kind).map(token => token.kind), ["string", "key", "literal"]);
});

test("超长单行保留原文，下一行继续高亮", () => {
  const line = "ports: [" + "80, ".repeat(20000) + "443]";
  const result = highlightYaml(line + "\ninit: true");
  assert.equal(result.map(token => token.text).join(""), line + "\ninit: true");
  assert.ok(result.length < 10);
  assert.equal(result.at(-1).kind, "literal");
});
