import assert from "node:assert/strict";
import test from "node:test";
import { loadModule } from "./load-module.mjs";

const { highlightCode } = await loadModule("../src/ui/code-highlight.ts");

function tokens(text, language = "yaml") {
  const result = highlightCode(text, language);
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
    ["key", '"PORT"'], ["variable", "${PORT:-80}"], ["key", "MSG"], ["string", "'it''s #1'"],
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
  const visible = highlightCode(source, "yaml", 5, 2);
  assert.equal(visible.map(token => token.text).join(""), "      # shell\n    init: true");
  assert.deepEqual(visible.filter(token => token.kind).map(token => token.kind), ["comment", "key", "literal"]);
});

test("超长单行保留原文，下一行继续高亮", () => {
  const line = "ports: [" + "80, ".repeat(20000) + "443]";
  const result = highlightCode(line + "\ninit: true", "yaml");
  assert.equal(result.map(token => token.text).join(""), line + "\ninit: true");
  assert.ok(result.length < 10);
  assert.equal(result.at(-1).kind, "literal");
});

test("紧凑 JSON 和缩进 JSON 的键、转义字符串、数字和字面量着色一致", () => {
  const data = { '带"引号': 'https://example.org/#"x"\\', items: [-2.75e-12, 0, true, false, null, { name: "中文" }] };
  for (const indent of [0, 2]) {
    assert.deepEqual(tokens(JSON.stringify(data, null, indent), "json"), [
      ["key", '"带\\"引号"'], ["string", JSON.stringify(data['带"引号'])],
      ["key", '"items"'], ["number", "-2.75e-12"], ["number", "0"],
      ["literal", "true"], ["literal", "false"], ["literal", "null"],
      ["key", '"name"'], ["string", '"中文"'],
    ]);
  }
});

test("JSONC 区分字符串和注释，跨屏注释结束后恢复高亮", () => {
  const source = '{\n  "path": "/* 目录 */", // 名称\n  /* 跨行\n   "ignored": 2\n  */ "v": 1\n}';
  const visible = highlightCode(source, "json", 3, 2);
  assert.equal(visible.map(t => t.text).join(""), source.split("\n").slice(3, 5).join("\n"));
  assert.deepEqual(visible.filter(t => t.kind).map(t => t.kind), ["comment", "comment", "key", "number"]);
  assert.deepEqual(tokens(source, "json").slice(0, 3), [
    ["key", '"path"'], ["string", '"/* 目录 */"'], ["comment", "// 名称"],
  ]);
});

test("不完整 JSON 和超长图片数据保持原文，下一行继续着色", () => {
  for (const text of ['{\n\n  "a": ', '{"a":"</textarea><b>未结束\\', '[false, null, "']) tokens(text, "json");
  const line = '  "avatar": "' + "a".repeat(120000) + '",';
  const result = highlightCode('{\n' + line + '\n  "v": 1\n}', "json", 1, 2);
  assert.deepEqual(result[0], { text: line });
  assert.equal(result.at(-1).kind, "number");
});

test("Compose 变量、命令和普通多行文本分别着色", () => {
  const source = [
    "services:", "  web:", '    image: "web:${TAG:-latest}"',
    "    command: |-", '      echo "$PORT $$HOME"', "    description: >",
    "      # 原文", "    init: true",
  ].join("\n");
  assert.deepEqual(tokens(source, "json").slice(3), [
    ["string", '"web:'], ["variable", "${TAG:-latest}"], ["string", '"'],
    ["key", "command"], ["string", "|-"], ["keyword", "echo"],
    ["string", '"'], ["variable", "$PORT"], ["string", ' $$HOME"'],
    ["key", "description"], ["string", ">"], ["string", "      # 原文"],
    ["key", "init"], ["literal", "true"],
  ]);
});

test("粘贴环境变量、INI 和 TOML 时识别赋值、分组、注释和数组", () => {
  assert.deepEqual(tokens("# 本地\nPORT=8080\nHOST=${DOMAIN:-localhost}", "json"), [
    ["comment", "# 本地"], ["key", "PORT"], ["number", "8080"],
    ["key", "HOST"], ["variable", "${DOMAIN:-localhost}"],
  ]);
  assert.deepEqual(tokens('[web]\nname = "域名; #1" ; 说明\nports = [80, 443]'), [
    ["key", "web"], ["key", "name"], ["string", '"域名; #1"'], ["comment", "; 说明"],
    ["key", "ports"], ["number", "80"], ["number", "443"],
  ]);
  assert.deepEqual(tokens("[[services.web]]\nenabled = true"), [
    ["key", "services.web"], ["key", "enabled"], ["literal", "true"],
  ]);
});

test("单个数字或字面量构成的 JSON 数组不当作配置分组", () => {
  assert.deepEqual(tokens("[[true]]", "json"), [["literal", "true"]]);
  assert.deepEqual(tokens("[1e-3]", "json"), [["number", "1e-3"]]);
  assert.deepEqual(tokens("[null]", "yaml"), [["literal", "null"]]);
});

test("Compose 列表赋值和行内命令区分变量、命令和注释", () => {
  assert.deepEqual(tokens('environment:\n  - PORT=8080\ncommand: node server.js "$PORT" # 服务'), [
    ["key", "environment"], ["key", "PORT"], ["number", "8080"],
    ["key", "command"], ["keyword", "node"], ["string", "server.js"],
    ["string", '"'], ["variable", "$PORT"], ["string", '"'], ["comment", "# 服务"],
  ]);
});

test("自动识别常见部署和前端片段，原样保留每一行", () => {
  for (const [source, expected] of [
    ["#!/bin/sh\nexport PORT=80\necho $PORT", ["keyword", "export"]],
    ["FROM node:22 AS build\nRUN npm ci", ["keyword", "FROM"]],
    ["const port: number = 80; // 本地", ["keyword", "const"]],
    ["export default { enabled: true }", ["literal", "true"]],
    ['<div class="hero">示例</div>', ["key", "class"]],
    [".hero { color: #fff; }", ["key", "color"]],
    ['{"items":[123]}', ["key", '"items"']],
  ]) {
    for (const language of ["yaml", "json"]) assert.ok(tokens(source, language).some(
      ([kind, text]) => kind === expected[0] && text === expected[1]), source);
  }
});
