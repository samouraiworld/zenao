import { z } from "zod";

// Strict, zero-eval front-matter serialization/deserialization.
// Wire format matches legacy gray-matter JSON output:
//   ---\n<JSON>\n---\n<content>

const FORBIDDEN_KEYS = new Set(["__proto__", "constructor", "prototype"]);

// Linear-time edge trimmer (avoids quadratic regex backtracking on long inner whitespace runs).
function trimChars(value: string, chars: string): string {
  let start = 0;
  let end = value.length;
  while (start < end && chars.includes(value[start])) {
    start++;
  }
  while (end > start && chars.includes(value[end - 1])) {
    end--;
  }
  return value.slice(start, end);
}

// YAML 1.2 whitespace (s-white) is strictly ASCII space (0x20) and tab (0x09).
// Avoid String.prototype.trim(), which also strips U+00A0 (NBSP) and other Unicode spaces.
function trimYamlSpaces(value: string): string {
  return trimChars(value, " \t");
}

function isHexString(value: string): boolean {
  return /^[0-9A-Fa-f]+$/.test(value);
}

function parseYamlDoubleQuotedString(
  raw: string,
): { ok: true; value: string } | { ok: false } {
  if (raw.length < 2 || !raw.startsWith('"') || !raw.endsWith('"')) {
    return { ok: false };
  }
  const end = raw.length - 1;
  let out = "";
  let i = 1;
  while (i < end) {
    const ch = raw[i];
    if (ch === '"') {
      return { ok: false };
    }
    if (ch !== "\\") {
      out += ch;
      i++;
      continue;
    }
    if (i + 1 >= end) {
      return { ok: false };
    }
    const esc = raw[i + 1];
    switch (esc) {
      case "0":
        out += "\u0000";
        i += 2;
        break;
      case "a":
        out += "\u0007";
        i += 2;
        break;
      case "b":
        out += "\u0008";
        i += 2;
        break;
      case "t":
      case "\t":
        out += "\u0009";
        i += 2;
        break;
      case "n":
        out += "\u000A";
        i += 2;
        break;
      case "v":
        out += "\u000B";
        i += 2;
        break;
      case "f":
        out += "\u000C";
        i += 2;
        break;
      case "r":
        out += "\u000D";
        i += 2;
        break;
      case "e":
        out += "\u001B";
        i += 2;
        break;
      case " ":
        out += " ";
        i += 2;
        break;
      case '"':
        out += '"';
        i += 2;
        break;
      case "/":
        out += "/";
        i += 2;
        break;
      case "\\":
        out += "\\";
        i += 2;
        break;
      case "N":
        out += "\u0085";
        i += 2;
        break;
      case "_":
        out += "\u00A0";
        i += 2;
        break;
      case "L":
        out += "\u2028";
        i += 2;
        break;
      case "P":
        out += "\u2029";
        i += 2;
        break;
      case "x": {
        const hex = raw.slice(i + 2, i + 4);
        if (hex.length !== 2 || i + 4 > end || !isHexString(hex)) {
          return { ok: false };
        }
        out += String.fromCharCode(parseInt(hex, 16));
        i += 4;
        break;
      }
      case "u": {
        const hex = raw.slice(i + 2, i + 6);
        if (hex.length !== 4 || i + 6 > end || !isHexString(hex)) {
          return { ok: false };
        }
        out += String.fromCharCode(parseInt(hex, 16));
        i += 6;
        break;
      }
      case "U": {
        const hex = raw.slice(i + 2, i + 10);
        if (hex.length !== 8 || i + 10 > end || !isHexString(hex)) {
          return { ok: false };
        }
        const cp = parseInt(hex, 16);
        if (cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) {
          return { ok: false };
        }
        out += String.fromCodePoint(cp);
        i += 10;
        break;
      }
      default:
        return { ok: false };
    }
  }
  return { ok: true, value: out };
}

function parseYamlSingleQuotedString(
  raw: string,
): { ok: true; value: string } | { ok: false } {
  if (raw.length < 2 || !raw.startsWith("'") || !raw.endsWith("'")) {
    return { ok: false };
  }
  const end = raw.length - 1;
  let out = "";
  let i = 1;
  while (i < end) {
    if (raw[i] === "'") {
      if (i + 1 >= end || raw[i + 1] !== "'") {
        return { ok: false };
      }
      out += "'";
      i += 2;
      continue;
    }
    out += raw[i];
    i++;
  }
  return { ok: true, value: out };
}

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
  const trimmed = trimYamlSpaces(raw);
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
    return parseYamlDoubleQuotedString(trimmed);
  }
  if (trimmed.startsWith("'")) {
    return parseYamlSingleQuotedString(trimmed);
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
  const key = trimYamlSpaces(line.slice(0, colonIdx));
  if (!/^[A-Za-z0-9_.-]+$/.test(key)) {
    return null;
  }
  const after = line.slice(colonIdx + 1);
  if (after.length > 0 && after[0] !== " " && after[0] !== "\t") {
    return null;
  }
  return { key, rest: trimYamlSpaces(after) };
}

interface RawYamlLine {
  raw: string;
  indent: number;
  text: string;
  isBlank: boolean;
  isComment: boolean;
}

interface BlockScalarHeader {
  style: "|" | ">";
  chomp: "" | "-" | "+";
  explicitIndent: number;
}

function parseBlockScalarHeader(raw: string): BlockScalarHeader | null {
  const trimmed = trimYamlSpaces(raw);
  const match = /^([>|])(?:([+-])([1-9])?|([1-9])([+-])?)?(?:[ \t]+#.*)?$/.exec(
    trimmed,
  );
  if (!match) {
    return null;
  }
  const style = match[1] as "|" | ">";
  const chomp = (match[2] || match[5] || "") as "" | "-" | "+";
  const indentStr = match[3] || match[4] || "";
  const explicitIndent = indentStr ? Number(indentStr) : 0;
  return { style, chomp, explicitIndent };
}

function nextSignificantIndex(lines: RawYamlLine[], idx: number): number {
  let i = idx;
  while (i < lines.length && (lines[i].isBlank || lines[i].isComment)) {
    i++;
  }
  return i;
}

function parseYamlBlockScalar(
  lines: RawYamlLine[],
  startIdx: number,
  parentIndent: number,
  header: BlockScalarHeader,
): { value: string; nextIdx: number } | null {
  let contentIndent =
    header.explicitIndent > 0 ? parentIndent + header.explicitIndent : -1;

  if (contentIndent === -1) {
    for (let k = startIdx; k < lines.length; k++) {
      if (lines[k].isBlank) {
        continue;
      }
      if (lines[k].indent <= parentIndent) {
        // Empty block scalar (next non-blank line is at or shallower than parent).
        return {
          value: header.chomp === "+" ? "\n".repeat(k - startIdx) : "",
          nextIdx: k,
        };
      }
      contentIndent = lines[k].indent;
      break;
    }
    if (contentIndent === -1) {
      return {
        value: header.chomp === "+" ? "\n".repeat(lines.length - startIdx) : "",
        nextIdx: lines.length,
      };
    }
  }

  const captured: { content: string; isBlank: boolean }[] = [];
  let i = startIdx;
  while (i < lines.length) {
    const line = lines[i];
    if (line.isBlank) {
      // Blank lines with more spaces than contentIndent carry those spaces in literal mode,
      // otherwise they are empty separator lines.
      const extra =
        line.raw.length > contentIndent ? line.raw.slice(contentIndent) : "";
      captured.push({ content: extra, isBlank: extra === "" });
      i++;
      continue;
    }
    if (line.indent < contentIndent) {
      break;
    }
    captured.push({ content: line.raw.slice(contentIndent), isBlank: false });
    i++;
  }

  let trailingBlanks = 0;
  while (captured.length > 0 && captured[captured.length - 1].isBlank) {
    captured.pop();
    trailingBlanks++;
  }

  if (captured.length === 0) {
    return {
      value: header.chomp === "+" ? "\n".repeat(trailingBlanks) : "",
      nextIdx: i,
    };
  }

  let body: string;
  if (header.style === "|") {
    body = captured.map((c) => c.content).join("\n");
  } else {
    // YAML 1.2 folded scalar (>): fold single line breaks between normal lines into
    // spaces, preserve blank-line paragraph breaks, and keep more-indented lines literal.
    // Accumulate chunks in an array to keep decoding strictly linear O(n).
    const parts: string[] = [];
    let hasOutput = false;
    let endsWithNewline = false;
    let idx = 0;
    while (idx < captured.length) {
      const cur = captured[idx];
      if (cur.isBlank) {
        let blankRun = 0;
        while (idx < captured.length && captured[idx].isBlank) {
          blankRun++;
          idx++;
        }
        // In folded scalars, N empty lines between normal lines emit N newlines.
        // If adjacent to a more-indented line after an existing line, the preceding break
        // is also preserved. Leading blank lines at the start of the scalar (!hasOutput)
        // never have a preceding line break to preserve.
        const prevMoreIndented =
          hasOutput &&
          idx - blankRun - 1 >= 0 &&
          /^[ \t]/.test(captured[idx - blankRun - 1].content);
        const nextMoreIndented =
          hasOutput &&
          idx < captured.length &&
          /^[ \t]/.test(captured[idx].content);
        const nlCount =
          blankRun + (prevMoreIndented || nextMoreIndented ? 1 : 0);
        if (nlCount > 0) {
          parts.push("\n".repeat(nlCount));
          hasOutput = true;
          endsWithNewline = true;
        }
        continue;
      }

      const curMoreIndented = /^[ \t]/.test(cur.content);
      if (hasOutput && !endsWithNewline) {
        const prevMoreIndented =
          idx > 0 &&
          !captured[idx - 1].isBlank &&
          /^[ \t]/.test(captured[idx - 1].content);
        parts.push(curMoreIndented || prevMoreIndented ? "\n" : " ");
      }
      parts.push(cur.content);
      if (cur.content.length > 0) {
        hasOutput = true;
        endsWithNewline = cur.content.endsWith("\n");
      }
      idx++;
    }
    body = parts.join("");
  }

  if (header.chomp === "-") {
    return { value: body, nextIdx: i };
  }
  if (header.chomp === "+") {
    return { value: body + "\n" + "\n".repeat(trailingBlanks), nextIdx: i };
  }
  // Default clip chomping: single trailing newline for non-empty content.
  return { value: body + "\n", nextIdx: i };
}

function consumePlainScalarContinuations(
  lines: RawYamlLine[],
  startIdx: number,
  keyIndent: number,
  initialValue: string,
): { value: string; nextIdx: number } {
  let out = initialValue;
  let i = startIdx;
  while (i < lines.length) {
    let blankRun = 0;
    let k = i;
    while (k < lines.length && lines[k].isBlank) {
      blankRun++;
      k++;
    }
    if (
      k >= lines.length ||
      lines[k].isComment ||
      lines[k].indent <= keyIndent
    ) {
      break;
    }
    const text = lines[k].text;
    if (text.startsWith("- ") || text === "-" || splitKeyValue(text) !== null) {
      break;
    }
    out += blankRun > 0 ? "\n".repeat(blankRun) + text : " " + text;
    i = k + 1;
  }
  return { value: out, nextIdx: i };
}

function parseYamlValueFromRest(
  lines: RawYamlLine[],
  nextLineIdx: number,
  parentIndent: number,
  rest: string,
  depth: number,
): { value: unknown; nextIdx: number } | null {
  if (rest === "") {
    const sig = nextSignificantIndex(lines, nextLineIdx);
    if (sig < lines.length && lines[sig].indent > parentIndent) {
      return parseSafeYamlBlock(lines, sig, parentIndent + 1, depth + 1);
    }
    return { value: "", nextIdx: sig };
  }

  const blockHeader = parseBlockScalarHeader(rest);
  if (blockHeader) {
    return parseYamlBlockScalar(lines, nextLineIdx, parentIndent, blockHeader);
  }

  const scalar = parseYamlScalar(rest);
  if (!scalar.ok) {
    return null;
  }

  // Support multi-line wrapped plain scalars emitted by legacy js-yaml dumps.
  const trimmed = trimYamlSpaces(rest);
  const isPlainString =
    typeof scalar.value === "string" &&
    !trimmed.startsWith('"') &&
    !trimmed.startsWith("'");
  if (isPlainString) {
    const folded = consumePlainScalarContinuations(
      lines,
      nextLineIdx,
      parentIndent,
      scalar.value as string,
    );
    return { value: folded.value, nextIdx: folded.nextIdx };
  }

  return { value: scalar.value, nextIdx: nextLineIdx };
}

function parseSafeYamlBlock(
  lines: RawYamlLine[],
  startIdx: number,
  baseIndent: number,
  depth: number,
): { value: unknown; nextIdx: number } | null {
  const firstIdx = nextSignificantIndex(lines, startIdx);
  if (depth > 8 || firstIdx >= lines.length) {
    return null;
  }

  const first = lines[firstIdx];
  if (first.indent < baseIndent) {
    return null;
  }
  const blockIndent = first.indent;

  if (first.text.startsWith("- ") || first.text === "-") {
    const arr: unknown[] = [];
    let i = firstIdx;
    while (true) {
      i = nextSignificantIndex(lines, i);
      if (i >= lines.length || lines[i].indent !== blockIndent) {
        break;
      }
      const text = lines[i].text;
      if (!text.startsWith("- ") && text !== "-") {
        return null;
      }
      const itemText = text === "-" ? "" : trimYamlSpaces(text.slice(2));
      i++;

      if (itemText === "") {
        const sig = nextSignificantIndex(lines, i);
        if (sig < lines.length && lines[sig].indent > blockIndent) {
          const nested = parseSafeYamlBlock(
            lines,
            sig,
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
          i = sig;
        }
        continue;
      }

      const itemBlockHeader = parseBlockScalarHeader(itemText);
      if (itemBlockHeader) {
        const scalar = parseYamlBlockScalar(
          lines,
          i,
          blockIndent,
          itemBlockHeader,
        );
        if (!scalar) {
          return null;
        }
        arr.push(scalar.value);
        i = scalar.nextIdx;
        continue;
      }

      const inlineKV = splitKeyValue(itemText);
      if (inlineKV) {
        const obj: Record<string, unknown> = {};
        const seenItemKeys = new Set<string>([inlineKV.key]);
        const parsedFirstVal = parseYamlValueFromRest(
          lines,
          i,
          blockIndent + 2,
          inlineKV.rest,
          depth,
        );
        if (!parsedFirstVal) {
          return null;
        }
        if (!FORBIDDEN_KEYS.has(inlineKV.key)) {
          obj[inlineKV.key] = parsedFirstVal.value;
        }
        i = parsedFirstVal.nextIdx;

        // Consume sibling keys belonging to the same list-item object.
        const sigProp = nextSignificantIndex(lines, i);
        if (sigProp < lines.length && lines[sigProp].indent > blockIndent) {
          const propIndent = lines[sigProp].indent;
          i = sigProp;
          while (true) {
            i = nextSignificantIndex(lines, i);
            if (i >= lines.length || lines[i].indent !== propIndent) {
              break;
            }
            const kv = splitKeyValue(lines[i].text);
            if (!kv || seenItemKeys.has(kv.key)) {
              return null;
            }
            seenItemKeys.add(kv.key);
            i++;
            const parsedVal = parseYamlValueFromRest(
              lines,
              i,
              propIndent,
              kv.rest,
              depth,
            );
            if (!parsedVal) {
              return null;
            }
            if (!FORBIDDEN_KEYS.has(kv.key)) {
              obj[kv.key] = parsedVal.value;
            }
            i = parsedVal.nextIdx;
          }
        }
        arr.push(obj);
        continue;
      }

      const parsedItem = parseYamlValueFromRest(
        lines,
        i,
        blockIndent,
        itemText,
        depth,
      );
      if (!parsedItem) {
        return null;
      }
      arr.push(parsedItem.value);
      i = parsedItem.nextIdx;
    }
    return { value: arr, nextIdx: i };
  }

  const obj: Record<string, unknown> = {};
  const seenKeys = new Set<string>();
  let i = firstIdx;
  while (true) {
    i = nextSignificantIndex(lines, i);
    if (i >= lines.length || lines[i].indent !== blockIndent) {
      break;
    }
    const kv = splitKeyValue(lines[i].text);
    if (!kv || seenKeys.has(kv.key)) {
      return null;
    }
    seenKeys.add(kv.key);
    i++;
    const parsedVal = parseYamlValueFromRest(
      lines,
      i,
      blockIndent,
      kv.rest,
      depth,
    );
    if (!parsedVal) {
      return null;
    }
    if (!FORBIDDEN_KEYS.has(kv.key)) {
      obj[kv.key] = parsedVal.value;
    }
    i = parsedVal.nextIdx;
  }
  return { value: obj, nextIdx: i };
}

function parseSafeLegacyYaml(raw: string): Record<string, unknown> | null {
  const normalized = raw.endsWith("\r\n")
    ? raw.slice(0, -2)
    : raw.endsWith("\n")
      ? raw.slice(0, -1)
      : raw;
  const rawLines: RawYamlLine[] = [];
  for (const rawLine of normalized.split(/\r?\n/)) {
    const trimmed = trimYamlSpaces(rawLine);
    if (trimmed === "") {
      rawLines.push({
        raw: rawLine,
        indent: 0,
        text: "",
        isBlank: true,
        isComment: false,
      });
      continue;
    }
    let indent = 0;
    while (indent < rawLine.length && rawLine[indent] === " ") {
      indent++;
    }
    if (indent < rawLine.length && rawLine[indent] === "\t") {
      return null;
    }
    rawLines.push({
      raw: rawLine,
      indent,
      text: trimmed,
      isBlank: false,
      isComment: trimmed.startsWith("#"),
    });
  }

  const firstSig = nextSignificantIndex(rawLines, 0);
  if (firstSig >= rawLines.length) {
    return {};
  }
  if (rawLines[firstSig].indent !== 0) {
    return null;
  }

  const parsed = parseSafeYamlBlock(rawLines, firstSig, 0, 0);
  if (!parsed) {
    return null;
  }
  const trailingSig = nextSignificantIndex(rawLines, parsed.nextIdx);
  if (
    trailingSig !== rawLines.length ||
    parsed.value === null ||
    typeof parsed.value !== "object" ||
    Array.isArray(parsed.value)
  ) {
    return null;
  }
  return sanitizeValue(parsed.value) as Record<string, unknown>;
}

function parseFrontMatterBlock(raw: string): Record<string, unknown> | null {
  const trimmed = trimChars(raw, " \t\r\n");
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
    // Fallback for legacy key:value/list/block-scalar YAML bios stored before JSON frontmatter.
    return parseSafeLegacyYaml(raw);
  }
}

export function serializeWithFrontMatter<T extends object>(
  main: string,
  data: T,
): string {
  const json = JSON.stringify(data ?? {}, null, 2);
  return `---\n${json}\n---\n${main}`;
}

export function tryDeserializeWithFrontMatter<U extends z.ZodType>({
  serialized,
  schema,
  defaultValue,
  contentFieldName = "content",
}: {
  serialized: string;
  schema: U;
  defaultValue?: z.infer<U>;
  contentFieldName?: string;
}): { data: z.infer<U>; ok: boolean } {
  const fallback = (
    splitContent: string | null,
    ok: boolean,
  ): { data: z.infer<U>; ok: boolean } => {
    const plainResult = schema.safeParse({ [contentFieldName]: serialized });
    if (plainResult.success) {
      return { data: plainResult.data, ok };
    }
    if (splitContent !== null) {
      const contentOnly = schema.safeParse({
        [contentFieldName]: splitContent,
      });
      if (contentOnly.success) {
        return { data: contentOnly.data, ok: false };
      }
    }
    return { data: defaultValue ?? ({} as z.infer<U>), ok: false };
  };

  const split = splitFrontMatter(serialized);
  if (!split) {
    const looksLikeUnsupportedFence =
      serialized.startsWith("---\n") ||
      serialized.startsWith("---\r\n") ||
      /^---[A-Za-z]/.test(serialized);
    return fallback(null, !looksLikeUnsupportedFence);
  }

  const parsedData = parseFrontMatterBlock(split.frontMatter);
  if (parsedData === null) {
    return fallback(split.content, false);
  }

  const result = schema.safeParse({
    ...parsedData,
    [contentFieldName]: split.content,
  });

  if (!result.success) {
    return { data: defaultValue ?? ({} as z.infer<U>), ok: false };
  }

  return { data: result.data, ok: true };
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
  return tryDeserializeWithFrontMatter({
    serialized,
    schema,
    defaultValue,
    contentFieldName,
  }).data;
}
