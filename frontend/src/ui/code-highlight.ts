export type CodeLanguage = "json" | "yaml" | "properties" | "shell" | "dockerfile" | "javascript" | "html" | "css";
type Kind = "key" | "string" | "number" | "literal" | "anchor" | "comment" | "variable" | "keyword";
type Token = { text: string; kind?: Kind };
const maxLineLength = 8192;

// 只识别开头特征明确的片段，识别结果仅用于着色，不改变表单的校验格式。
function detect(source: string, fallback: CodeLanguage): CodeLanguage {
  const head = source.slice(0, 2048).trimStart();
  if (/^<(?:!doctype|!--|\/?[a-z][\w-]*[\s/>])/i.test(head)) return "html";
  if (/^(?:[.#:@][\w-]|[a-z][\w-]*\s*\{)/i.test(head) && head.includes("{")) return "css";
  const first = head.split("\n").map(line => line.trim())
    .find(line => line.startsWith("#!") || (line && !/^(?:#|;|\/\/)/.test(line))) || "";
  if (/^(?:---|-\s|[\w.-]+\s*:|\{\s*[\w.-]+\s*:)/.test(first)) return "yaml";
  if (/^(?:import|const|let|var|function|async|class|interface|type|export\s+(?:default|const|function|class|type))\s/.test(first) ||
      /^(?:console|module|require|process)[.(]/.test(first)) return "javascript";
  // 以 [ 开头的 JSON 数组和 INI / TOML 分组不能只靠括号区分。
  const group = /^\[\[?([a-z_][\w.-]*)\]\]?\s*(?:[#;]|$)/i.exec(first);
  if ((group && !literal.test(group[1]!)) || /^[\w.-]+\s*=/.test(first)) return "properties";
  if (/^(?:[{\[]|\/\*)/.test(first) || head.startsWith("//")) return "json";
  if (/^(?:FROM|ARG|RUN|COPY|ENV|CMD|WORKDIR|ENTRYPOINT|EXPOSE)\s/i.test(first)) return "dockerfile";
  if (first.startsWith("#!") || commands.test(first.split(/\s/, 1)[0]!)) return "shell";
  return fallback;
}

const number = /^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i;
const literal = /^(?:true|false|null|~)$/i;

// 变量使用单独的颜色，保留引号、默认值及转义的 $$。
function scalar(tokens: Token[], text: string) {
  const kind = literal.test(text) ? "literal" : number.test(text) ? "number" : undefined;
  if (kind) {
    tokens.push({ text, kind });
    return;
  }
  let start = 0;
  if (!text.startsWith("'") && text.includes("$")) {
    for (const match of text.matchAll(/\$\$|\$(?:\{[^{}]*\}|[A-Za-z_]\w*)/g)) {
      if (match[0] === "$$") continue;
      if (match.index > start) tokens.push({ text: text.slice(start, match.index), kind: "string" });
      tokens.push({ text: match[0], kind: "variable" });
      start = match.index + match[0].length;
    }
  }
  if (start < text.length) tokens.push({ text: text.slice(start), kind: "string" });
}

// 冒号后必须有空白或行尾，镜像标签和端口映射保持完整。
const yamlParts = /\s+|#.*|"(?:\\.|[^"\\])*"?|'(?:''|[^'])*'?|[-:](?=\s|$)|[[\]{},]|(?:\$\{[^{}]*\}|[^\s[\]{},:]|:(?!\s|$))+/g;

function yamlLine(tokens: Token[], line: string) {
  // Compose 支持列表形式的环境变量，以及直接写在字段后的命令。
  const assignment = /^\s*-\s+(?=[A-Za-z_]\w*=)/.exec(line);
  if (assignment) {
    tokens.push({ text: assignment[0] });
    commandLine(tokens, line.slice(assignment[0].length), "properties");
    return;
  }
  const inline = /^(\s*(?:-\s+)?)(command|entrypoint|test|run|script)(:\s+)(?=[\w$./-])/.exec(line);
  if (inline) {
    const [prefix, indent, key, separator] = inline;
    tokens.push({ text: indent }, { text: key, kind: "key" }, { text: separator });
    commandLine(tokens, line.slice(prefix.length), "shell");
    return;
  }
  for (const match of line.matchAll(yamlParts)) {
    const text = match[0];
    let kind: Kind | undefined;
    if (/^\s|^[-:[\]{},]$/.test(text)) kind = undefined;
    else if (text.startsWith("#")) kind = "comment";
    else if (/^[ \t]*:(?:\s|$)/.test(line.slice(match.index + text.length))) kind = "key";
    else if (/^[&*!]/.test(text)) kind = "anchor";
    else {
      scalar(tokens, text);
      continue;
    }
    tokens.push({ text, kind });
  }
}

// 同时用于环境变量、INI/TOML 赋值、Shell 和 Dockerfile 指令。
const words = /\s+|"(?:\\.|[^"\\])*"?|'[^']*'?|(?:\$\{[^{}]*\}|[^\s="'[\]{},;|&])+|[\s\S]/g;
const commands = /^(?:if|then|else|elif|fi|case|esac|for|in|do|done|while|function|export|set|source|exec|echo|printf|exit|return|cd|sudo|npm|pnpm|yarn|node|docker|git|curl|wget|bash|sh|env|python3?)$/;

function commandLine(tokens: Token[], line: string, language: CodeLanguage) {
  const properties = language === "properties";
  const section = properties && line.trimStart().startsWith("[");
  const directive = language === "dockerfile" ? line.search(/\S/) : -1;
  for (const match of line.matchAll(words)) {
    const text = match[0];
    const rest = line.slice(match.index + text.length);
    let kind: Kind | undefined;
    if (text.startsWith("#") || (properties && text === ";")) {
      tokens.push({ text: line.slice(match.index), kind: "comment" });
      return;
    }
    if (/^\s|^[=[\]{},;|&]$/.test(text)) kind = undefined;
    else if (/^\s*=/.test(rest) || (section && rest.startsWith("]"))) kind = "key";
    else if (match.index === directive || (directive >= 0 && text === "AS") || (!properties && commands.test(text))) kind = "keyword";
    else {
      scalar(tokens, text);
      continue;
    }
    tokens.push({ text, kind });
  }
}

// JSON 和脚本优先匹配完整字符串，字符串中的 //、冒号和转义引号不参与分词。
const jsonParts = /"(?:\\[\s\S]|[^"\\])*"?|\/\/.*|\/\*.*?(?:\*\/|$)|-?\d+(?:\.\d+)?(?:[Ee][+-]?\d+)?|\b(?:true|false|null)\b/g;
const scriptParts = /"(?:\\[\s\S]|[^"\\])*"?|'(?:\\[\s\S]|[^'\\])*'?|`(?:\\[\s\S]|[^`\\])*`?|\/\/.*|\/\*.*?(?:\*\/|$)|-?\d+(?:\.\d+)?(?:[Ee][+-]?\d+)?|[\w$]+/g;
const keywords = /^(?:const|let|var|import|export|from|default|function|class|new|return|async|await|if|else|for|while|throw|try|catch|type|interface|extends|as|typeof)$/;

const htmlParts = /<!--.*?(?:-->|$)|<\/?[\w:-]+|\b[\w:-]+(?=\s*=)|"[^"]*"?|'[^']*'?/g;
const cssParts = /\/\*.*?(?:\*\/|$)|"(?:\\.|[^"\\])*"?|'[^']*'?|[.#@]?[\w-]+/g;
const patterns = { json: jsonParts, javascript: scriptParts, html: htmlParts, css: cssParts };

function scriptLine(tokens: Token[], line: string, language: keyof typeof patterns, comment: boolean) {
  const closing = language === "html" ? "-->" : "*/";
  if (comment) {
    const end = line.indexOf(closing);
    if (end < 0) {
      tokens.push({ text: line, kind: "comment" });
      return true;
    }
    tokens.push({ text: line.slice(0, end + closing.length), kind: "comment" });
    line = line.slice(end + closing.length);
    comment = false;
  }
  let offset = 0;
  for (const match of line.matchAll(patterns[language])) {
    const text = match[0];
    if (match.index > offset) tokens.push({ text: line.slice(offset, match.index) });
    offset = match.index + text.length;
    let kind: Kind | undefined;
    if (/^(?:\/\/|\/\*|<!--)/.test(text)) {
      kind = "comment";
      comment = !text.startsWith("//") && !text.endsWith(closing);
    } else if (language === "html") kind = text.startsWith("<") ? "keyword" : /^["']/.test(text) ? "string" : "key";
    else if (/^\s*:/.test(line.slice(offset))) kind = "key";
    else if (/^["'`]/.test(text)) kind = "string";
    else if (number.test(text)) kind = "number";
    else if (language === "css") kind = /^-?\d/.test(text) ? "number" : /^[.#@:]/.test(text) ? "keyword" : "string";
    else if (literal.test(text) || text === "undefined") kind = "literal";
    else if (keywords.test(text)) kind = "keyword";
    tokens.push({ text, kind });
  }
  if (offset < line.length) tokens.push({ text: line.slice(offset) });
  return comment;
}

export function highlightCode(source: string, fallback: CodeLanguage, first = 0, rows = Infinity): Token[] {
  const language = detect(source, fallback);
  const tokens: Token[] = [];
  let blockIndent = -1;
  let command = false;
  let comment = false;
  let offset = 0;
  for (let i = 0; i < first + rows && offset <= source.length; i++) {
    const end = source.indexOf("\n", offset);
    const line = source.slice(offset, end < 0 ? source.length : end);
    offset = end < 0 ? source.length + 1 : end + 1;
    if (i > first) tokens.push({ text: "\n" });
    // 超长行直接显示原文，限制粘贴图片数据或密集数组时的节点数量。
    if (line.length > maxLineLength) {
      if (i >= first) tokens.push({ text: line });
      if (comment && line.includes(language === "html" ? "-->" : "*/")) comment = false;
      continue;
    }
    // 可见范围之前只跟踪多行字符串、命令和块注释。
    if (language === "yaml") {
      if (i < first && blockIndent < 0 && !/[|>]/.test(line)) continue;
      const indent = line.search(/\S/);
      if (indent < 0 || (blockIndent >= 0 && indent > blockIndent)) {
        if (i < first) continue;
        if (command && indent >= 0) commandLine(tokens, line, "shell");
        else tokens.push({ text: line, kind: indent < 0 ? undefined : "string" });
        continue;
      }
      const block = /^(?:-\s+)?(?:([^\s:#][^:#]*):\s*)?[|>][+-]?\d?\s*(?:#.*)?$/.exec(line.slice(indent));
      blockIndent = block ? indent : -1;
      command = /^(?:command|entrypoint|test|run|script)$/.test(block?.[1] || "");
      if (i >= first) yamlLine(tokens, line);
    } else if (language === "properties" || language === "shell" || language === "dockerfile") {
      if (i >= first) commandLine(tokens, line, language);
    } else {
      if (i < first) {
        const marker = language === "html" ? (comment ? "-->" : "<!--") : (comment ? "*/" : "/*");
        if (!line.includes(marker)) continue;
      }
      comment = scriptLine(i >= first ? tokens : [], line, language, comment);
    }
  }
  return tokens;
}
