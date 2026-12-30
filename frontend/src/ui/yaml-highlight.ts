type Kind = "key" | "string" | "number" | "literal" | "anchor" | "comment";
type Token = { text: string; kind?: Kind };

// 先匹配注释和成对引号，未闭合的引号只影响当前行。
// 冒号后必须有空白或行尾，镜像标签和端口映射保持完整。
const parts = /\s+|#.*|"(?:\\.|[^"\\])*"?|'(?:''|[^'])*'?|[-:](?=\s|$)|[[\]{},]|(?:\$\{[^{}]*\}|[^\s[\]{},:]|:(?!\s|$))+/g;
const maxLineLength = 8192;

function classify(text: string, rest: string): Kind | undefined {
  if (/^\s|^[-:[\]{},]$/.test(text)) return;
  if (text.startsWith("#")) return "comment";
  if (/^[ \t]*:(?:\s|$)/.test(rest)) return "key";
  if (/^[&*!]/.test(text)) return "anchor";
  if (/^(true|false|null|~)$/i.test(text)) return "literal";
  if (/^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(text)) return "number";
  return "string";
}

export function highlightYaml(source: string, first = 0, rows = Infinity): Token[] {
  const tokens: Token[] = [];
  let blockIndent = -1;
  let offset = 0;
  for (let i = 0; i < first + rows && offset <= source.length; i++) {
    const end = source.indexOf("\n", offset);
    const line = source.slice(offset, end < 0 ? source.length : end);
    offset = end < 0 ? source.length + 1 : end + 1;
    if (i > first) tokens.push({ text: "\n" });
    // 屏幕上方只跟踪多行字符串，避免滚动后将脚本内容误作配置。
    if (i < first && blockIndent < 0 && !/[|>]/.test(line)) continue;
    const indent = line.search(/\S/);
    if (indent < 0 || (blockIndent >= 0 && indent > blockIndent)) {
      if (i >= first) tokens.push({ text: line, kind: indent < 0 ? undefined : "string" });
      continue;
    }
    blockIndent = -1;
    // 超长行直接显示原文，限制粘贴密集行内数组时产生的节点数量。
    if (line.length > maxLineLength) {
      if (i >= first) tokens.push({ text: line });
      continue;
    }
    for (const match of line.matchAll(parts)) {
      const text = match[0];
      if (i >= first) tokens.push({ text, kind: classify(text, line.slice(match.index + text.length)) });
      if (/^[|>][+-]?\d?$/.test(text)) blockIndent = indent;
    }
  }
  return tokens;
}
