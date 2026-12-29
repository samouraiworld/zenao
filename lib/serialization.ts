import { z } from "zod";

// Strict, zero-eval front-matter serialization/deserialization.
// Wire format matches legacy gray-matter JSON output:
//   ---\n<JSON>\n---\n<content>

const FORBIDDEN_KEYS = new Set(["__proto__", "constructor", "prototype"]);

function sanitizeValue(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map(sanitizeValue);
  }
  if (value !== null && typeof value === "object") {
    const clean: Record<string, unknown> = {};
    for (const [key, entry] of Object.entries(
      value as Record<string, unknown>,
    )) {
      if (FORBIDDEN_KEYS.has(key)) {
        continue;
      }
      clean[key] = sanitizeValue(entry);
    }
    return clean;
  }
  return value;
}

function splitFrontMatter(
  serialized: string,
): { frontMatter: string; content: string } | null {
  let openEnd: number;
  if (serialized.startsWith("---\n")) {
    openEnd = 4;
  } else if (serialized.startsWith("---\r\n")) {
    openEnd = 5;
  } else {
    // Strictly reject language fences such as ---js / ---javascript and plain text.
    return null;
  }

  let cursor = openEnd;
  while (cursor <= serialized.length) {
    const nextLF = serialized.indexOf("\n", cursor);
    const lineEnd = nextLF === -1 ? serialized.length : nextLF;
    const rawLine = serialized.slice(cursor, lineEnd);
    const line = rawLine.endsWith("\r") ? rawLine.slice(0, -1) : rawLine;

    if (line === "---") {
      const frontMatter = serialized.slice(openEnd, cursor);
      const content = nextLF === -1 ? "" : serialized.slice(nextLF + 1);
      return { frontMatter, content };
    }

    if (nextLF === -1) {
      break;
    }
    cursor = nextLF + 1;
  }

  return null;
}

function parseYamlScalar(
  raw: string,
): { ok: true; value: unknown } | { ok: false } {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return { ok: true, value: "" };
  }
  // Refuse YAML tags (e.g. !!js/function), anchors, and aliases outright.
  if (
    trimmed.startsWith("!") ||
    trimmed.startsWith("&") ||
    trimmed.startsWith("*")
  ) {
    return { ok: false };
  }
  if (trimmed === "[]") {
    return { ok: true, value: [] };
  }
  if (trimmed === "{}") {
    return { ok: true, value: {} };
  }
  if (trimmed === "true") {
    return { ok: true, value: true };
  }
  if (trimmed === "false") {
    return { ok: true, value: false };
  }
  if (trimmed === "null" || trimmed === "~") {
    return { ok: true, value: null };
  }
  if (trimmed.startsWith('"')) {
    if (!trimmed.endsWith('"') || trimmed.length < 2) {
      return { ok: false };
    }
    try {
      const parsed: unknown = JSON.parse(trimmed); // eslint-disable-line no-restricted-syntax
      return { ok: true, value: parsed };
    } catch {
      return { ok: false };
    }
  }
  if (trimmed.startsWith("'")) {
    if (!trimmed.endsWith("'") || trimmed.length < 2) {
      return { ok: false };
    }
    return { ok: true, value: trimmed.slice(1, -1).replace(/''/g, "'") };
  }
  // Reject unclosed or complex flow collections.
  if (
    trimmed.startsWith("[") ||
    trimmed.startsWith("{") ||
    trimmed.startsWith("|") ||
    trimmed.startsWith(">")
  ) {
    return { ok: false };
  }
  if (/^-?(?:0|[1-9]\d*)(?:\.\d+)?$/.test(trimmed)) {
    const num = Number(trimmed);
    if (Number.isFinite(num)) {
      return { ok: true, value: num };
    }
  }
  return { ok: true, value: trimmed };
}

function splitKeyValue(line: string): { key: string; rest: string } | null {
  const colonIdx = line.indexOf(":");
  if (colonIdx <= 0) {
    return null;
  }
  const key = line.slice(0, colonIdx).trim();
  if (!/^[A-Za-z0-9_.-]+$/.test(key)) {
    return null;
  }
  const after = line.slice(colonIdx + 1);
  if (after.length > 0 && after[0] !== " " && after[0] !== "\t") {
    return null;
  }
  return { key, rest: after.trim() };
}

interface IndentedLine {
  indent: number;
  text: string;
}

function parseSafeYamlBlock(
  lines: IndentedLine[],
  startIdx: number,
  baseIndent: number,
  depth: number,
): { value: unknown; nextIdx: number } | null {
  if (depth > 8 || startIdx >= lines.length) {
    return null;
  }

  const first = lines[startIdx];
  if (first.indent < baseIndent) {
    return null;
  }
  const blockIndent = first.indent;

  if (first.text.startsWith("- ") || first.text === "-") {
    const arr: unknown[] = [];
    let i = startIdx;
    while (i < lines.length && lines[i].indent === blockIndent) {
      const text = lines[i].text;
      if (!text.startsWith("- ") && text !== "-") {
        return null;
      }
      const itemText = text === "-" ? "" : text.slice(2).trim();
      i++;

      if (itemText === "") {
        if (i < lines.length && lines[i].indent > blockIndent) {
          const nested = parseSafeYamlBlock(
            lines,
            i,
            blockIndent + 1,
            depth + 1,
          );
          if (!nested) {
            return null;
          }
          arr.push(nested.value);
          i = nested.nextIdx;
        } else {
          arr.push(null);
        }
        continue;
      }

      const inlineKV = splitKeyValue(itemText);
      if (inlineKV) {
        const obj: Record<string, unknown> = {};
        if (inlineKV.rest === "") {
          if (i < lines.length && lines[i].indent > blockIndent + 2) {
            const nested = parseSafeYamlBlock(
              lines,
              i,
              blockIndent + 3,
              depth + 1,
            );
            if (!nested) {
              return null;
            }
            if (!FORBIDDEN_KEYS.has(inlineKV.key)) {
              obj[inlineKV.key] = nested.value;
            }
            i = nested.nextIdx;
          } else if (!FORBIDDEN_KEYS.has(inlineKV.key)) {
            obj[inlineKV.key] = "";
          }
        } else {
          const scalar = parseYamlScalar(inlineKV.rest);
          if (!scalar.ok) {
            return null;
          }
          if (!FORBIDDEN_KEYS.has(inlineKV.key)) {
            obj[inlineKV.key] = scalar.value;
          }
        }

        // Consume sibling keys belonging to the same list-item object.
        if (i < lines.length && lines[i].indent > blockIndent) {
          const propIndent = lines[i].indent;
          while (i < lines.length && lines[i].indent === propIndent) {
            const kv = splitKeyValue(lines[i].text);
            if (!kv) {
              return null;
            }
            i++;
            if (kv.rest === "") {
              if (i < lines.length && lines[i].indent > propIndent) {
                const nested = parseSafeYamlBlock(
                  lines,
                  i,
                  propIndent + 1,
                  depth + 1,
                );
                if (!nested) {
                  return null;
                }
                if (!FORBIDDEN_KEYS.has(kv.key)) {
                  obj[kv.key] = nested.value;
                }
                i = nested.nextIdx;
              } else if (!FORBIDDEN_KEYS.has(kv.key)) {
                obj[kv.key] = "";
              }
            } else {
              const scalar = parseYamlScalar(kv.rest);
              if (!scalar.ok) {
                return null;
              }
              if (!FORBIDDEN_KEYS.has(kv.key)) {
                obj[kv.key] = scalar.value;
              }
            }
          }
        }
        arr.push(obj);
        continue;
      }

      const scalar = parseYamlScalar(itemText);
      if (!scalar.ok) {
        return null;
      }
      arr.push(scalar.value);
    }
    return { value: arr, nextIdx: i };
  }

  const obj: Record<string, unknown> = {};
  let i = startIdx;
  while (i < lines.length && lines[i].indent === blockIndent) {
    const kv = splitKeyValue(lines[i].text);
    if (!kv) {
      return null;
    }
    i++;
    if (kv.rest === "") {
      if (i < lines.length && lines[i].indent > blockIndent) {
        const nested = parseSafeYamlBlock(lines, i, blockIndent + 1, depth + 1);
        if (!nested) {
          return null;
        }
        if (!FORBIDDEN_KEYS.has(kv.key)) {
          obj[kv.key] = nested.value;
        }
        i = nested.nextIdx;
      } else if (!FORBIDDEN_KEYS.has(kv.key)) {
        obj[kv.key] = "";
      }
    } else {
      const scalar = parseYamlScalar(kv.rest);
      if (!scalar.ok) {
        return null;
      }
      if (!FORBIDDEN_KEYS.has(kv.key)) {
        obj[kv.key] = scalar.value;
      }
    }
  }
  return { value: obj, nextIdx: i };
}

function parseSafeLegacyYaml(raw: string): Record<string, unknown> | null {
  const indentedLines: IndentedLine[] = [];
  for (const rawLine of raw.split(/\r?\n/)) {
    const trimmed = rawLine.trim();
    if (trimmed === "" || trimmed.startsWith("#")) {
      continue;
    }
    let indent = 0;
    while (indent < rawLine.length && rawLine[indent] === " ") {
      indent++;
    }
    if (indent < rawLine.length && rawLine[indent] === "\t") {
      return null;
    }
    indentedLines.push({ indent, text: trimmed });
  }

  if (indentedLines.length === 0) {
    return {};
  }
  if (indentedLines[0].indent !== 0) {
    return null;
  }

  const parsed = parseSafeYamlBlock(indentedLines, 0, 0, 0);
  if (
    !parsed ||
    parsed.nextIdx !== indentedLines.length ||
    parsed.value === null ||
    typeof parsed.value !== "object" ||
    Array.isArray(parsed.value)
  ) {
    return null;
  }
  return sanitizeValue(parsed.value) as Record<string, unknown>;
}

function parseFrontMatterBlock(raw: string): Record<string, unknown> | null {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return {};
  }

  try {
    const parsed: unknown = JSON.parse(trimmed); // eslint-disable-line no-restricted-syntax
    if (
      parsed === null ||
      typeof parsed !== "object" ||
      Array.isArray(parsed)
    ) {
      return null;
    }
    return sanitizeValue(parsed) as Record<string, unknown>;
  } catch {
    // Fallback for legacy key:value/list YAML bios stored before JSON frontmatter.
    return parseSafeLegacyYaml(trimmed);
  }
}

export function serializeWithFrontMatter<T extends object>(
  main: string,
  data: T,
): string {
  const json = JSON.stringify(data ?? {}, null, 2);
  return `---\n${json}\n---\n${main}`;
}

export function deserializeWithFrontMatter<U extends z.ZodType>({
  serialized,
  schema,
  defaultValue,
  contentFieldName = "content",
}: {
  serialized: string;
  schema: U;
  defaultValue?: z.infer<U>;
  contentFieldName?: string;
}): z.infer<U> {
  const fallback = (): z.infer<U> => {
    const plainResult = schema.safeParse({ [contentFieldName]: serialized });
    if (plainResult.success) {
      return plainResult.data;
    }
    return defaultValue ?? ({} as z.infer<U>);
  };

  const split = splitFrontMatter(serialized);
  if (!split) {
    return fallback();
  }

  const parsedData = parseFrontMatterBlock(split.frontMatter);
  if (parsedData === null) {
    return fallback();
  }

  const result = schema.safeParse({
    ...parsedData,
    [contentFieldName]: split.content,
  });

  if (!result.success) {
    return defaultValue ?? ({} as z.infer<U>);
  }

  return result.data;
}
