// @ts-check

const { randomUUID } = require("node:crypto");
const { normalizeReportText, normalizeReportAllowedURL, normalizeReportImage, isTemporaryIdLink, isReportReferenceDefinition } = require("./report_ast.cjs");
const { buildAllowedDomains, buildAllowedGitHubReferences, getCurrentRepoSlug, sanitizeUrlProtocols, sanitizeUrlDomains } = require("./sanitize_content_core.cjs");
const { isRepoAllowed } = require("./repo_helpers.cjs");

/** @param {string} line */
function openingFence(line) {
  const match = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
  return match && (match[1][0] !== "`" || !match[2].includes("`")) ? match : undefined;
}

/**
 * Read a single-line HTML token without interpreting backticks or quoted ">" as delimiters.
 * The token is literal text unless explicitly imported as a supported typed element.
 * @param {string} source
 */
function htmlTag(source) {
  const opening = /^<\/?([A-Za-z][A-Za-z0-9-]*)(?=[\s/>])/.exec(source);
  if (!opening) return undefined;
  let quote = "";
  for (let index = opening[0].length; index < source.length && source[index] !== "\n"; index++) {
    const character = source[index];
    if (quote) {
      if (character === quote) quote = "";
    } else if (character === '"' || character === "'") quote = character;
    else if (character === "<") return undefined;
    else if (character === ">") return { raw: source.slice(0, index + 1), name: opening[1].toLowerCase() };
  }
  return undefined;
}

/**
 * Import only explicit image presentation fields. Unsupported or malformed HTML
 * remains visible, escaped text; it never becomes a raw-HTML AST node.
 * @param {string} raw
 * @param {(value: string) => string} substitute
 * @returns {import("./report_ast.cjs").ReportImage | undefined}
 */
function htmlImage(raw, substitute) {
  if (!/^<img(?=[\s/>])/i.test(raw)) return undefined;
  /** @type {Map<string, string>} */
  const attributes = new Map();
  const attribute = /[ \t]+(src|alt|width|height|align)[ \t]*=[ \t]*(?:"([^"]*)"|'([^']*)'|([^\s"'`=<>]+))/giy;
  let index = 4;
  while (!/^[ \t]*\/?>$/.test(raw.slice(index))) {
    attribute.lastIndex = index;
    const match = attribute.exec(raw);
    if (!match) return undefined;
    const name = match[1].toLowerCase();
    if (attributes.has(name)) return undefined;
    attributes.set(name, substitute((match[2] ?? match[3] ?? match[4]).replace(/&quot;/gi, '"').replace(/&apos;/gi, "'")));
    index = attribute.lastIndex;
  }
  const url = attributes.get("src");
  if (url === undefined) return undefined;
  /** @type {import("./report_ast.cjs").ReportImage} */
  const image = { type: "image", url, alt: attributes.get("alt") ?? "" };
  for (const name of /** @type {const} */ ["width", "height"]) {
    const value = attributes.get(name);
    if (value !== undefined) {
      if (!/^[1-9]\d{0,4}$/.test(value)) return undefined;
      image[name] = Number(value);
    }
  }
  const alignment = attributes.get("align");
  if (alignment !== undefined) {
    const align = alignment.toLowerCase();
    if (align !== "left" && align !== "right" && align !== "center") return undefined;
    image.align = align;
  }
  try {
    return normalizeReportImage(image);
  } catch (error) {
    if (!(error instanceof TypeError)) throw error;
    return undefined;
  }
}

/**
 * Index delimiters once so malformed links cannot repeatedly rescan the suffix.
 * @param {string} source
 */
function markdownDelimiters(source) {
  const brackets = new Uint32Array(source.length);
  const parentheses = new Uint32Array(source.length);
  /** @type {number[]} */
  const bracketStack = [];
  /** @type {number[]} */
  const parenthesisStack = [];
  for (let index = 0; index < source.length; index++) {
    const character = source[index];
    if (character === "\\") {
      index++;
      continue;
    }
    if (character === "\n") bracketStack.length = 0;
    if (/\s/.test(character)) parenthesisStack.length = 0;
    else if (character === "(") parenthesisStack.push(index);
    else if (character === ")") {
      const start = parenthesisStack.pop();
      if (start !== undefined) parentheses[start] = index;
    }
    if (character === "[") bracketStack.push(index);
    else if (character === "]") {
      const start = bracketStack.pop();
      if (start !== undefined) brackets[start] = index;
    }
  }
  return { brackets, parentheses };
}

/**
 * Read preindexed destinations before substitution, so scalar values cannot close a link.
 * @param {string} source
 * @param {number} offset
 * @param {ReturnType<typeof markdownDelimiters>} delimiters
 */
function markdownLink(source, offset, delimiters) {
  const image = source[offset] === "!";
  const start = offset + (image ? 1 : 0);
  if (source[start] !== "[") return undefined;
  const labelEnd = delimiters.brackets[start];
  if (!labelEnd || source[labelEnd + 1] !== "(") return undefined;
  const destinationEnd = delimiters.parentheses[labelEnd + 1];
  if (!destinationEnd) return undefined;
  return {
    raw: source.slice(offset, destinationEnd + 1),
    label: source.slice(start + 1, labelEnd),
    destination: source.slice(labelEnd + 2, destinationEnd).replace(/\\([\\()])/g, "$1"),
    destinationStart: labelEnd + 2,
    destinationEnd,
    end: destinationEnd + 1,
    image,
  };
}

/**
 * Transform inline Markdown link destinations without touching code spans or fenced blocks.
 * @param {string} markdown
 * @param {(destination: string, image: boolean) => string} transform
 * @returns {string}
 */
function transformMarkdownLinkDestinations(markdown, transform) {
  let fence;
  return markdown
    .split("\n")
    .map(line => {
      if (fence) {
        const closing = /^ {0,3}(`{3,}|~{3,})[ \t]*$/.exec(line);
        if (closing && closing[1][0] === fence.character && closing[1].length >= fence.length) fence = undefined;
        return line;
      }
      const opening = openingFence(line);
      if (opening) {
        fence = { character: opening[1][0], length: opening[1].length };
        return line;
      }

      const delimiters = markdownDelimiters(line);
      let output = "";
      let copiedThrough = 0;
      let changed = false;
      for (let index = 0; index < line.length; index++) {
        if (line[index] === "\\") {
          index++;
          continue;
        }
        if (line[index] === "`") {
          const openingTicks = /^`+/.exec(line.slice(index))?.[0] ?? "`";
          let closingIndex = line.indexOf("`", index + openingTicks.length);
          while (closingIndex >= 0) {
            const closingTicks = /^`+/.exec(line.slice(closingIndex))?.[0] ?? "`";
            if (closingTicks.length === openingTicks.length) {
              index = closingIndex + closingTicks.length - 1;
              break;
            }
            closingIndex = line.indexOf("`", closingIndex + closingTicks.length);
          }
          continue;
        }

        const link = markdownLink(line, index, delimiters);
        if (!link) continue;
        const destination = line.slice(link.destinationStart, link.destinationEnd);
        const replacement = transform(destination, link.image);
        if (replacement !== destination) {
          output += line.slice(copiedThrough, link.destinationStart) + replacement;
          copiedThrough = link.destinationEnd;
          changed = true;
        }
        index = link.end - 1;
      }
      return changed ? output + line.slice(copiedThrough) : line;
    })
    .join("\n");
}

/** @param {string} source */
function bareURL(source) {
  const match = /^https:\/\/[^\s<>"'`*]+/i.exec(source);
  if (!match) return undefined;
  const url = match[0];
  const balance = [0, 0, 0];
  for (const character of url) {
    const opening = "([{".indexOf(character);
    const closing = ")]}".indexOf(character);
    if (opening >= 0) balance[opening]--;
    else if (closing >= 0) balance[closing]++;
  }
  let end = url.length;
  while (end) {
    const character = url[end - 1];
    if (/[.,!?;:]/.test(character)) end--;
    else {
      const closing = ")]}".indexOf(character);
      if (closing < 0 || balance[closing] <= 0) break;
      balance[closing]--;
      end--;
    }
  }
  return url.slice(0, end);
}

/** @typedef {import("./report_ast.cjs").ReportInline} ReportInline */
/** @typedef {import("./report_ast.cjs").ReportBlock} ReportBlock */
/** @typedef {{type: "inline_slot", children: ReportInline[]}} ReportInlineSlot */
/** @typedef {Record<string, string | number | boolean | ReportBlock[] | ReportInlineSlot | undefined>} ReportContext */

/**
 * Import the small Markdown dialect used by runtime report templates into typed nodes.
 * Templates are parsed before scalar substitution; values cannot introduce markup.
 * Existing diagnostic fragments are imported separately, never passed through as raw HTML.
 * Inline slots do not enable scalar template substitution in surrounding Markdown.
 * onBlockSlot observes actual typed insertions, not literal placeholder text.
 * @param {string} markdown
 * @param {{context?: ReportContext, inlineSlots?: Record<string, ReportInline[]>, blockSlots?: Record<string, ReportBlock[]>, onBlockSlot?: (key: string) => void, agentTainted?: boolean, minimumHeadingLevel?: number, depth?: number, allowFlagMarkers?: boolean, allowMetadata?: boolean, allowedMentions?: string[], deferMentions?: boolean, allowTemporaryIdLinks?: boolean}} [options]
 * @returns {ReportBlock[]}
 */
function parseReportMarkdown(
  markdown,
  { context, inlineSlots, blockSlots, onBlockSlot, agentTainted, minimumHeadingLevel = 3, depth = 0, allowFlagMarkers = false, allowMetadata = false, allowedMentions = [], deferMentions = false, allowTemporaryIdLinks = false } = {}
) {
  if (depth > 16) throw new TypeError("Report template nesting exceeds the maximum depth");
  if (agentTainted !== undefined && typeof agentTainted !== "boolean") throw new TypeError("Report agent taint must be a boolean");
  const allowedReferences = agentTainted === false ? null : buildAllowedGitHubReferences();
  const currentRepo = getCurrentRepoSlug();
  const allowedRepos = new Set(allowedReferences?.map(repo => (repo === "repo" ? currentRepo : repo)));
  const referenceAllowed = repository => allowedReferences === null || isRepoAllowed((repository || currentRepo).toLowerCase(), allowedRepos);
  /**
   * Only source nodes receive this origin; inserted nodes keep their own provenance.
   * @template {ReportInline | ReportBlock} T
   * @param {T} node
   * @returns {T}
   */
  const fromSource = node => (agentTainted === undefined ? node : { ...node, agentTainted });
  /** @param {string} key */
  function valueFor(key) {
    const value = context && Object.hasOwn(context, key) ? context[key] : undefined;
    if (context && value === undefined && !Object.hasOwn(blockSlots || {}, key) && !Object.hasOwn(inlineSlots || {}, key)) throw new TypeError("Missing report template field");
    return value;
  }
  /** @param {string} source */
  function substitute(source) {
    return source.replace(/\{(\w+)\}/g, (match, key) => {
      const value = valueFor(key);
      if (value !== null && typeof value === "object") throw new TypeError("Report nodes cannot appear in scalar fields");
      return value === undefined ? match : String(value);
    });
  }
  /**
   * Summary content is HTML, not Markdown. Import only attribute-free formatting;
   * scalar substitutions and unsupported tags remain text.
   * @param {string} source
   * @returns {string | ReportInline[]}
   */
  function summary(source) {
    /** @type {Record<string, "strong" | "emphasis" | "strike" | "subscript">} */
    const formats = { b: "strong", strong: "strong", i: "emphasis", em: "emphasis", s: "strike", del: "strike", sub: "subscript" };
    /** @type {Array<{name: string, raw: string, children: ReportInline[]}>} */
    const stack = [{ name: "", raw: "", children: [] }];
    const text = value => {
      if (value) stack[stack.length - 1].children.push(fromSource({ type: "text", value: substitute(value) }));
    };
    while (source) {
      const start = source.indexOf("<");
      if (start < 0) {
        text(source);
        break;
      }
      text(source.slice(0, start));
      source = source.slice(start);
      const tag = htmlTag(source);
      if (!tag) {
        text("<");
        source = source.slice(1);
        continue;
      }
      source = source.slice(tag.raw.length);
      const token = /^<(\/?)(b|strong|i|em|s|del|sub|code)>$/i.exec(tag.raw);
      if (!token) {
        text(tag.raw);
        continue;
      }
      const name = token[2].toLowerCase();
      if (name === "code" && !token[1]) {
        const end = /<\/code>/i.exec(source);
        if (end) {
          stack[stack.length - 1].children.push(fromSource({ type: "code", value: substitute(source.slice(0, end.index)) }));
          source = source.slice(end.index + end[0].length);
        } else text(tag.raw);
      } else if (token[1] && stack.length > 1 && stack[stack.length - 1].name === name) {
        const frame = stack[stack.length - 1];
        stack.pop();
        stack[stack.length - 1].children.push(fromSource({ type: formats[name], children: frame.children }));
      } else if (!token[1]) {
        if (stack.length > 16) throw new TypeError("Report summary nesting exceeds the maximum depth");
        stack.push({ name, raw: tag.raw, children: [] });
      } else text(tag.raw);
    }
    while (stack.length > 1) {
      const frame = stack[stack.length - 1];
      stack.pop();
      stack[stack.length - 1].children.push(fromSource({ type: "text", value: frame.raw }), ...frame.children);
    }
    const nodes = stack[0].children;
    const plain = nodes.flatMap(node => (node.type === "text" ? [node.value] : []));
    return plain.length === nodes.length ? plain.join("") : nodes;
  }
  /**
   * @param {string} source
   * @param {number} [inlineDepth]
   * @param {boolean} [inLink]
   * @param {{entities: string[], markerPrefix?: string}} [literalEntityContext]
   * @returns {ReportInline[]}
   */
  function inline(source, inlineDepth = 0, inLink = false, literalEntityContext) {
    if (inlineDepth > 16) throw new TypeError("Report inline nesting exceeds the maximum depth");
    // Redact the complete fragment before references or formatting split a secret.
    const entityContext = literalEntityContext ?? { entities: [] };
    if (!entityContext.markerPrefix && /\\?&amp;(?:nbsp|mdash|ndash);/i.test(source)) entityContext.markerPrefix = `\uE000gh-aw-literal-entity-${randomUUID()}-`;
    const markerPrefix = entityContext.markerPrefix;
    if (markerPrefix && source.includes("&")) {
      source = source.replace(/\\?&amp;(nbsp|mdash|ndash);/gi, (_match, name) => {
        entityContext.entities.push(`&${name.toLowerCase()};`);
        return `${markerPrefix}${entityContext.entities.length - 1}\uE001`;
      });
    }
    source = normalizeReportText(source, { preserveImageAttributes: true });
    const original = source;
    const delimiters = source.includes("[") ? markdownDelimiters(source) : undefined;
    const inlineHTML = new Map();
    if (original.includes("<")) {
      const tagStacks = new Map();
      const tags = /<(\/?)(code|kbd|sup|sub|em|i|strong|b|s|del)>/gi;
      let tag;
      while ((tag = tags.exec(original))) {
        const name = tag[2].toLowerCase();
        const stack = tagStacks.get(name) ?? [];
        if (tag[1]) {
          const opening = stack.pop();
          if (opening) inlineHTML.set(opening.start, { name, content: original.slice(opening.end, tag.index), raw: original.slice(opening.start, tag.index + tag[0].length) });
        } else {
          stack.push({ start: tag.index, end: tags.lastIndex });
        }
        tagStacks.set(name, stack);
      }
    }
    const escapedPrefix = markerPrefix?.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const literalEntityAtStart = escapedPrefix ? new RegExp(`^${escapedPrefix}(\\d+)\\uE001`) : undefined;
    const restoreLiteralEntities = value => (escapedPrefix ? value.replace(new RegExp(`${escapedPrefix}(\\d+)\\uE001`, "g"), (_match, index) => entityContext.entities[Number(index)] ?? "") : value);
    /** @type {ReportInline[]} */
    const nodes = [];
    const text = value => {
      const previous = nodes.at(-1);
      if (previous?.type === "text" && !previous.entity && previous.agentTainted === agentTainted) previous.value += value;
      else nodes.push(fromSource({ type: "text", value }));
    };
    while (source) {
      let match;
      const html = inlineHTML.get(original.length - source.length);
      const literalEntity = literalEntityAtStart?.exec(source);
      const link = delimiters && markdownLink(original, original.length - source.length, delimiters);
      const autolink = bareURL(source);
      const tag = htmlTag(source);
      if (literalEntity) {
        text(entityContext.entities[Number(literalEntity[1])] ?? "");
        match = literalEntity;
      } else if ((match = /^(?: {2,}|\\)\n/.exec(source))) {
        nodes.push(fromSource({ type: "hard_break" }));
      } else if ((match = /^\n/.exec(source))) {
        nodes.push(fromSource({ type: "soft_break" }));
      } else if ((match = /^\\([\\`*_[\]{}()#+.!|<>~-]|&(?:nbsp|mdash|ndash);)/.exec(source))) {
        text(match[1]);
      } else if ((match = /^&(mdash|ndash);/i.exec(source))) {
        const entity = match[1].toLowerCase() === "mdash" ? "mdash" : "ndash";
        nodes.push(fromSource({ type: "text", value: entity === "mdash" ? "\u2014" : "\u2013", entity }));
      } else if ((match = /^(close[sd]?|fix(?:es|ed)?|resolve[sd]?)\s+((?:[a-zA-Z0-9_-][a-zA-Z0-9_.-]*\/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*)?)(\\?)#([1-9]\d*)\b/i.exec(source)) && !/\w/.test(original[original.length - source.length - 1] || "")) {
        const verb = match[1].toLowerCase();
        if (!referenceAllowed(match[2])) nodes.push(fromSource({ type: "code", value: substitute(match[0]) }));
        else
          nodes.push(
            fromSource({
              type: "closing_reference",
              action: verb.startsWith("clos") ? "closes" : verb.startsWith("fix") ? "fixes" : "resolves",
              target: { number: match[4], ...(match[2] ? { repository: match[2] } : {}) },
              enabled: !match[3],
            })
          );
      } else if (!/[A-Za-z0-9_./-]/.test(original[original.length - source.length - 1] || "") && (match = /^([a-zA-Z0-9_-][a-zA-Z0-9_.-]*\/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*)#([1-9]\d*)\b/.exec(source))) {
        if (referenceAllowed(match[1])) {
          text(match[1]);
          nodes.push(fromSource({ type: "issue_reference", number: match[2] }));
        } else nodes.push(fromSource({ type: "code", value: substitute(match[0]) }));
      } else if ((match = /^#\{(\w+)\}/.exec(source)) && /^[1-9]\d*$/.test(String(valueFor(match[1])))) {
        const number = String(valueFor(match[1]));
        nodes.push(fromSource(referenceAllowed("") ? { type: "issue_reference", number } : { type: "code", value: `#${number}` }));
      } else if ((match = /^#([1-9]\d*)\b/.exec(source))) {
        nodes.push(fromSource(referenceAllowed("") ? { type: "issue_reference", number: match[1] } : { type: "code", value: match[0] }));
      } else if ((match = /^\{(\w+)\}/.exec(source))) {
        if (inlineSlots && Object.hasOwn(inlineSlots, match[1])) nodes.push(...inlineSlots[match[1]].map(node => ({ ...node })));
        else {
          const value = valueFor(match[1]);
          if (Array.isArray(value)) throw new TypeError("Report blocks cannot appear inline");
          if (value !== null && typeof value === "object") nodes.push(...value.children.map(node => ({ ...node })));
          else text(value === undefined ? match[0] : String(value));
        }
      } else if (
        (match = /^@([A-Za-z0-9](?:[A-Za-z0-9_-]{0,37}[A-Za-z0-9])?(?:\/[A-Za-z0-9._-]+)?)(?![a-zA-Z0-9_/-])/.exec(source)) &&
        !/[A-Za-z0-9]/.test(original[original.length - source.length - 1] || "") &&
        (deferMentions || allowedMentions.some(alias => alias.replace(/^@/, "").toLowerCase() === match[1].toLowerCase()))
      ) {
        nodes.push(fromSource({ type: "mention", login: match[1] }));
      } else if ((match = /^(`+)(?!`)([\s\S]*?)(?<!`)\1(?!`)/.exec(source))) {
        nodes.push(fromSource({ type: "code", value: substitute(restoreLiteralEntities(match[2])) }));
      } else if ((match = /^`+/.exec(source))) {
        text(match[0]);
      } else if (link && (!inLink || link.image)) {
        /** @type {ReportInline[]} */
        const label = link.image ? [fromSource({ type: "text", value: substitute(restoreLiteralEntities(link.label)) })] : inline(link.label, inlineDepth + 1, true, entityContext);
        const url = substitute(restoreLiteralEntities(link.destination));
        try {
          nodes.push(
            fromSource(
              link.image
                ? normalizeReportImage({ type: "image", url, alt: substitute(restoreLiteralEntities(link.label).replace(/\\([\\`*_[\]{}()#+.!|>~-])/g, "$1")) })
                : { type: "link", url: allowTemporaryIdLinks && isTemporaryIdLink(url) ? url : normalizeReportAllowedURL(url), children: label }
            )
          );
        } catch (error) {
          if (!(error instanceof TypeError)) throw error;
          nodes.push(...label, fromSource({ type: "text", value: link.image ? " (image unavailable: URL must use an allowed HTTPS domain)" : " (link unavailable: invalid HTTPS URL)" }));
        }
        source = source.slice(link.raw.length);
        continue;
      } else if (!inLink && (match = /^<(https:\/\/[^<>\s]+)>/.exec(source))) {
        const url = substitute(restoreLiteralEntities(match[1]));
        try {
          nodes.push(fromSource({ type: "link", url: normalizeReportAllowedURL(url), children: [fromSource({ type: "text", value: url })] }));
        } catch (error) {
          if (!(error instanceof TypeError)) throw error;
          text("Link unavailable: invalid HTTPS URL");
        }
      } else if (!inLink && autolink && !/[A-Za-z0-9_]/.test(original[original.length - source.length - 1] || "")) {
        const url = substitute(restoreLiteralEntities(autolink));
        try {
          nodes.push(fromSource({ type: "link", url: normalizeReportAllowedURL(url), children: [fromSource({ type: "text", value: url })] }));
        } catch (error) {
          if (!(error instanceof TypeError)) throw error;
          text("Link unavailable: invalid HTTPS URL");
        }
        source = source.slice(autolink.length);
        continue;
      } else if (html) {
        match = [html.raw];
        if (html.name === "code") nodes.push(fromSource({ type: "code", value: substitute(restoreLiteralEntities(html.content)), html: true }));
        else {
          const type = html.name === "kbd" ? "keyboard" : html.name === "sup" ? "superscript" : html.name === "sub" ? "subscript" : ["em", "i"].includes(html.name) ? "emphasis" : ["strong", "b"].includes(html.name) ? "strong" : "strike";
          nodes.push(fromSource({ type, children: inline(html.content, inlineDepth + 1, inLink, entityContext) }));
        }
      } else if ((match = /^<br[ \t]*\/?>/i.exec(source))) {
        nodes.push(fromSource({ type: "line_break" }));
      } else if ((match = /^&nbsp;/.exec(source))) {
        nodes.push(fromSource({ type: "nonbreaking_space" }));
      } else if (tag) {
        const raw = restoreLiteralEntities(tag.raw);
        const image = tag.name === "img" ? htmlImage(raw, substitute) : undefined;
        if (image) nodes.push(fromSource(image));
        else text(sanitizeUrlDomains(sanitizeUrlProtocols(substitute(raw)), buildAllowedDomains()));
        source = source.slice(tag.raw.length);
        continue;
      } else if ((match = /^~~(?=\S)([\s\S]*?\S)~~/.exec(source))) {
        nodes.push(fromSource({ type: "strike", children: inline(match[1], inlineDepth + 1, inLink, entityContext) }));
      } else if ((match = /^(\*{3}|_{3})(?=\S)([\s\S]*?\S)\1/.exec(source))) {
        nodes.push(fromSource({ type: "strong", children: [fromSource({ type: "emphasis", children: inline(match[2], inlineDepth + 2, inLink, entityContext) })] }));
      } else if ((match = /^(\*\*|__)(?=\S)([\s\S]*?\S)\1/.exec(source))) {
        nodes.push(fromSource({ type: "strong", children: inline(match[2], inlineDepth + 1, inLink, entityContext) }));
      } else if ((match = /^([*_])(?=\S)((?:\{\w+\}|[^{\n]|\{(?!\w+\}))+?)(?<=\S)\1/.exec(source)) && (match[1] !== "_" || !/\w/.test(original[original.length - source.length - 1] || ""))) {
        nodes.push(fromSource({ type: "emphasis", children: inline(match[2], inlineDepth + 1, inLink, entityContext) }));
      } else {
        text(source[0]);
        source = source.slice(1);
        continue;
      }
      source = source.slice(match[0].length);
    }
    return nodes;
  }

  const lines = markdown.replace(/\r\n?/g, "\n").split("\n");
  let index = 0;
  let htmlSource;
  let htmlLineOffsets;
  let htmlTokenPositions;
  let htmlClosePositions;
  function indexHTMLBlocks() {
    if (htmlSource !== undefined) return;
    htmlSource = lines.join("\n");
    htmlLineOffsets = [];
    let offset = 0;
    for (const line of lines) {
      htmlLineOffsets.push(offset);
      offset += line.length + 1;
    }
    htmlTokenPositions = new Map();
    htmlClosePositions = new Map();
    const tokens = /<(\/?)(p|h[1-6]|blockquote|ul|ol|pre|table)(?=[\s>])/gi;
    let token;
    while ((token = tokens.exec(htmlSource))) {
      const name = token[2].toLowerCase();
      const positions = htmlTokenPositions.get(name) ?? [];
      positions.push(token.index);
      htmlTokenPositions.set(name, positions);
      if (token[1] && htmlSource.slice(token.index, token.index + name.length + 3).toLowerCase() === `</${name}>`) {
        const closingPositions = htmlClosePositions.get(name) ?? [];
        closingPositions.push(token.index);
        htmlClosePositions.set(name, closingPositions);
      }
    }
  }
  /** @param {number[]} positions @param {number} target */
  function nextPosition(positions, target) {
    let low = 0;
    let high = positions.length;
    while (low < high) {
      const middle = (low + high) >>> 1;
      if (positions[middle] < target) low = middle + 1;
      else high = middle;
    }
    return low;
  }
  const nested = source =>
    parseReportMarkdown(source, {
      context,
      inlineSlots,
      blockSlots,
      onBlockSlot,
      agentTainted,
      minimumHeadingLevel: Math.max(3, minimumHeadingLevel),
      depth: depth + 1,
      allowFlagMarkers,
      allowMetadata,
      allowedMentions,
      deferMentions,
      allowTemporaryIdLinks,
    });
  const blockSlot = line => /^\{(\w+)\}$/.exec(line.trim())?.[1];
  const isBlockSlot = line => blockSlots && Object.hasOwn(blockSlots, blockSlot(line) ?? "");
  const isFieldLine = line => /^(?:\{\w+\}\s*)+$/.test(line.trim()) && (!inlineSlots || [...line.matchAll(/\{(\w+)\}/g)].some(field => !Object.hasOwn(inlineSlots, field[1])));
  const isBlockStart = line =>
    openingFence(line) ||
    /^(?:#{1,6}\s|>|[-*+]\s|\d+\.\s|---\s*$)/.test(line) ||
    /^<details(?:\s+open)?>(?:\s*$|\s*<summary>)|^<\/details>\s*$/i.test(line.trim()) ||
    /^ {0,3}<(?:p|h[1-6]|blockquote|ul|ol|pre|hr|table)(?:>|\/>)/i.test(line) ||
    isFieldLine(line) ||
    isBlockSlot(line) ||
    (allowMetadata && (/^(?:<!--|\[gh-aw-workflow-call-id\]: # ")/.test(line.trim()) || isReportReferenceDefinition(line))) ||
    (allowFlagMarkers && /^<!-- (?:gh-aw-threat-detected|gh-aw-threat-engine-error) -->$/.test(line.trim()));
  /**
   * Import an exact, attribute-free block wrapper. Unsupported or nested wrappers
   * remain on the ordinary escaped-text path.
   * @param {string} name
   */
  function htmlBlock(name) {
    indexHTMLBlocks();
    const line = lines[index];
    const opening = /^ {0,3}<([a-z0-9]+)>/i.exec(line);
    if (!opening || opening[1].toLowerCase() !== name) return undefined;
    const start = htmlLineOffsets[index];
    const contentStart = start + opening[0].length;
    const closingPositions = htmlClosePositions.get(name) ?? [];
    const closingIndex = nextPosition(closingPositions, contentStart);
    if (closingIndex === closingPositions.length) return undefined;
    const closingStart = closingPositions[closingIndex];
    const tokenPositions = htmlTokenPositions.get(name) ?? [];
    const nestedIndex = nextPosition(tokenPositions, contentStart);
    if (nestedIndex < tokenPositions.length && tokenPositions[nestedIndex] < closingStart) return undefined;
    const closingEnd = closingStart + name.length + 3;
    let low = 0;
    let high = htmlLineOffsets.length;
    while (low < high) {
      const middle = (low + high) >>> 1;
      if (htmlLineOffsets[middle] <= closingStart) low = middle + 1;
      else high = middle;
    }
    const closingLine = low - 1;
    const lineEnd = htmlLineOffsets[closingLine] + lines[closingLine].length;
    if (!/^[ \t]*$/.test(htmlSource.slice(closingEnd, lineEnd))) return undefined;
    index = closingLine + 1;
    return { tag: name, content: htmlSource.slice(contentStart, closingStart), raw: htmlSource.slice(start, lineEnd) };
  }
  /** @param {string} source */
  function htmlTable(source) {
    /** @param {ReportInline} node @returns {boolean} */
    const hasLink = node => node.type === "link" || ("children" in node && node.children.some(hasLink));
    const rows = [...source.matchAll(/<tr>([\s\S]*?)<\/tr>/gi)];
    if (
      !rows.length ||
      source
        .replace(/<\/?(?:thead|tbody)>/gi, "")
        .replace(/<tr>[\s\S]*?<\/tr>/gi, "")
        .trim()
    )
      return undefined;
    const parsed = [];
    for (const row of rows) {
      const cells = [];
      const tags = [];
      const pattern = /<(th|td)>([\s\S]*?)<\/\1>/gi;
      let end = 0;
      for (const cell of row[1].matchAll(pattern)) {
        if (row[1].slice(end, cell.index).trim()) return undefined;
        tags.push(cell[1].toLowerCase());
        const value = cell[2]
          .split(/(<code>[\s\S]*?<\/code>)/gi)
          .map((part, index) => (index % 2 ? part : part.replace(/\r?\n[ \t]*/g, " ")))
          .join("");
        cells.push(inline(value.trim()));
        end = cell.index + cell[0].length;
      }
      if (row[1].slice(end).trim() || !cells.length) return undefined;
      parsed.push({ tags, cells });
    }
    const hasHeader = parsed[0].tags.every(tag => tag === "th");
    if (parsed.some((row, index) => (!(hasHeader && index === 0) && row.tags.some(tag => tag !== "td")) || row.cells.length !== parsed[0].cells.length)) return undefined;
    if (!hasHeader && parsed.some(row => row.cells.some(cell => cell.some(hasLink)))) return undefined;
    return { headers: hasHeader ? parsed[0].cells : [], rows: parsed.slice(hasHeader ? 1 : 0).map(row => row.cells) };
  }
  /** @param {string} line */
  function cells(line) {
    return line
      .trim()
      .replace(/^\|/, "")
      .replace(/(?<!\\)\|$/, "")
      .split(/(?<!\\)\|/)
      .map(cell => inline(cell.trim()));
  }
  /**
   * @param {boolean} inDetails
   * @param {number} detailsDepth
   * @returns {ReportBlock[]}
   */
  function blocks(inDetails = false, detailsDepth = depth) {
    if (detailsDepth > 16) throw new TypeError("Report details nesting exceeds the maximum depth");
    /** @type {ReportBlock[]} */
    const nodes = [];
    while (index < lines.length) {
      const line = lines[index];
      if (!line.trim()) {
        index++;
        continue;
      }
      const htmlTag = /^ {0,3}<(p|h[1-6]|blockquote|ul|ol|pre|table)>/i.exec(line)?.[1].toLowerCase();
      if (inDetails && line.trim() === "</details>") {
        index++;
        break;
      }
      let match;
      const slot = blockSlot(line);
      if (blockSlots && slot !== undefined && Object.hasOwn(blockSlots, slot)) {
        nodes.push(...blockSlots[slot].map(node => ({ ...node })));
        onBlockSlot?.(slot);
        index++;
      } else if (allowMetadata && (match = /^- \[[xX]\] expires <!-- gh-aw-expires: ([^<>]+) --> on .+$/.exec(line.trim()))) {
        nodes.push(fromSource({ type: "expiration", expiresAt: match[1].trim() }));
        index++;
      } else if (allowMetadata && (match = /^\[gh-aw-workflow-call-id\]: # "([^"]+)"$/.exec(line.trim()))) {
        try {
          nodes.push(fromSource({ type: "review_marker", workflowCallId: decodeURIComponent(match[1]) }));
        } catch (error) {
          if (!(error instanceof URIError)) throw error;
          nodes.push(fromSource({ type: "paragraph", children: inline(line) }));
        }
        index++;
      } else if (allowMetadata && isReportReferenceDefinition(line)) {
        nodes.push(fromSource({ type: "reference_definition", value: line }));
        index++;
      } else if (allowMetadata && (match = /^<!-- ([a-zA-Z][a-zA-Z0-9_-]*)(?:: ?([\s\S]*))? -->$/.exec(line.trim()))) {
        if (["gh-aw-execution", "aw-essential-meta"].includes(match[1])) {
          if (match[2] === undefined) throw new TypeError("JSON report metadata requires a value");
          nodes.push(fromSource({ type: "json_marker", name: match[1], data: JSON.parse(match[2]) }));
        } else if (["gh-aw-agentic-workflow", "gh-aw-failure-issue"].includes(match[1]) && match[2] !== undefined) {
          const [value, ...parts] = match[2].split(/,\s+(?=[a-zA-Z0-9_-]+: )/);
          const fields = parts.map(part => {
            const separator = part.indexOf(": ");
            return { key: part.slice(0, separator), value: part.slice(separator + 2) };
          });
          nodes.push(fromSource({ type: "xml_marker", name: match[1], value: substitute(value), fields: fields.map(field => ({ ...field, value: substitute(field.value) })) }));
        } else {
          nodes.push(fromSource({ type: "xml_marker", name: match[1], ...(match[2] === undefined ? {} : { value: substitute(match[2]), ...(!line.includes(`${match[1]}: `) ? { compact: true } : {}) }) }));
        }
        index++;
      } else if (/^(?:-{3,}|\*{3,}|_{3,})\s*$/.test(line)) {
        nodes.push(fromSource({ type: "separator" }));
        index++;
      } else if (context && isFieldLine(line)) {
        for (const field of line.matchAll(/\{(\w+)\}/g)) {
          const value = valueFor(field[1]);
          if (Array.isArray(value)) nodes.push(...value);
          else if (value !== null && typeof value === "object") nodes.push(fromSource({ type: "paragraph", children: value.children }));
          else if (String(value).trim()) nodes.push(fromSource({ type: "paragraph", children: [fromSource({ type: "text", value: String(value) })] }));
        }
        index++;
      } else if (allowFlagMarkers && (match = /^<!-- (gh-aw-threat-detected|gh-aw-threat-engine-error) -->$/.exec(line.trim()))) {
        nodes.push(fromSource({ type: "marker", name: match[1] === "gh-aw-threat-detected" ? "gh-aw-threat-detected" : "gh-aw-threat-engine-error" }));
        index++;
      } else if ((match = openingFence(line))) {
        const fence = match[1];
        const language = match[2].trim();
        const content = [];
        index++;
        while (index < lines.length) {
          const closing = /^ {0,3}(`+|~+)[ \t]*$/.exec(lines[index]);
          if (closing && closing[1][0] === fence[0] && closing[1].length >= fence.length) break;
          content.push(lines[index++]);
        }
        if (index < lines.length) index++;
        const value = substitute(content.join("\n"));
        if (language === "json") {
          try {
            nodes.push(fromSource({ type: "structured_data", data: JSON.parse(value) }));
            continue;
          } catch (error) {
            if (!(error instanceof SyntaxError)) throw error;
            // Invalid JSON examples remain literal code.
          }
        }
        // Only trusted persistence may construct ledger blocks as typed nodes.
        // Markdown imports include ordinary comments published by the same bot.
        const safeLanguage = !language.startsWith("gh-aw-comment-ledger:") && /^[a-zA-Z0-9_+:-]*$/.test(language) ? language : "text";
        nodes.push(fromSource({ type: "code_block", language: safeLanguage, value, ...(fence[0] === "`" && fence.length > 3 ? { fenceLength: Math.min(fence.length, 128) } : {}) }));
      } else if ((match = /^(#{1,6})\s+(.+)$/.exec(line))) {
        nodes.push(fromSource({ type: "heading", level: Math.max(minimumHeadingLevel, match[1].length), children: inline(match[2]) }));
        index++;
      } else if (/^<hr\s*\/?>$/i.test(line.trim())) {
        nodes.push(fromSource({ type: "separator" }));
        index++;
      } else if (htmlTag === "p" && (match = htmlBlock("p"))) {
        nodes.push(fromSource({ type: "paragraph", children: inline(match.content) }));
      } else if (htmlTag?.startsWith("h") && (match = htmlBlock(htmlTag))) {
        const level = Number(match.tag[1]);
        nodes.push(fromSource({ type: "heading", level: Math.max(minimumHeadingLevel, level), children: inline(match.content.replace(/\r?\n[ \t]*/g, " ")) }));
      } else if (htmlTag === "blockquote" && (match = htmlBlock("blockquote"))) {
        nodes.push(fromSource({ type: "quote", children: nested(match.content) }));
      } else if ((htmlTag === "ul" || htmlTag === "ol") && (match = htmlBlock(htmlTag))) {
        const ordered = match.tag === "ol";
        const pattern = /<li>([\s\S]*?)<\/li>/gi;
        const items = [];
        let end = 0;
        let item;
        let valid = true;
        while ((item = pattern.exec(match.content))) {
          if (match.content.slice(end, item.index).trim() || /<li(?:\s|>)/i.test(item[1])) {
            valid = false;
            break;
          }
          items.push(nested(item[1]));
          end = item.index + item[0].length;
        }
        if (!items.length || match.content.slice(end).trim()) valid = false;
        nodes.push(valid ? fromSource({ type: "list", ordered, items }) : fromSource({ type: "paragraph", children: inline(match.raw) }));
      } else if (htmlTag === "pre" && (match = htmlBlock("pre"))) {
        const code = /^([\s\S]*?)<code>([\s\S]*?)<\/code>([\s\S]*)$/i.exec(match.content);
        const wrappedCode = code && !code[1].trim() && !code[3].trim();
        const value = wrappedCode ? `${code[1]}${substitute(code[2])}${code[3]}` : substitute(match.content);
        nodes.push(fromSource({ type: "code_block", language: "", value }));
      } else if (htmlTag === "table" && (match = htmlBlock("table"))) {
        const table = htmlTable(match.content);
        nodes.push(table ? fromSource({ type: "table", ...table }) : fromSource({ type: "paragraph", children: inline(match.raw) }));
      } else if ((match = /^<details(\s+open)?>\s*<summary>(.*)<\/summary>$/.exec(line.trim()))) {
        index++;
        nodes.push(fromSource({ type: "details", ...(match[1] ? { open: true } : {}), summary: summary(match[2]), children: blocks(true, detailsDepth + 1) }));
      } else if ((match = /^<details(\s+open)?>$/.exec(line.trim())) && /^<summary>.*<\/summary>$/.test(lines[index + 1]?.trim() || "")) {
        const summarySource = lines[index + 1].trim().slice("<summary>".length, -"</summary>".length);
        index += 2;
        nodes.push(fromSource({ type: "details", ...(match[1] ? { open: true } : {}), summary: summary(summarySource), children: blocks(true, detailsDepth + 1) }));
      } else if (/^>/.test(line)) {
        const quoted = [];
        while (index < lines.length && /^>/.test(lines[index])) quoted.push(lines[index++].replace(/^> ?/, ""));
        const alert = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]$/.exec(quoted[0]);
        nodes.push(fromSource(alert ? { type: "alert", kind: alert[1], children: nested(quoted.slice(1).join("\n")) } : { type: "quote", children: nested(quoted.join("\n")) }));
      } else if ((match = /^([-*+]|\d+\.)\s+(.+)$/.exec(line))) {
        const ordered = /^\d/.test(match[1]);
        /** @type {ReportBlock[][]} */
        const items = [];
        while (index < lines.length) {
          const item = /^([-*+]|\d+\.)\s+(.+)$/.exec(lines[index]);
          if (!item || /^\d/.test(item[1]) !== ordered) break;
          const content = [item[2]];
          index++;
          while (index < lines.length && /^\s{2,}\S/.test(lines[index])) content.push(lines[index++].replace(/^ {2,4}/, ""));
          const task = /^\[([ xX])\] (.*)$/.exec(content[0]);
          if (task) items.push([fromSource({ type: "task", checked: task[1] !== " ", children: inline(task[2]) }), ...nested(content.slice(1).join("\n"))]);
          else items.push(nested(content.join("\n")));
        }
        nodes.push(fromSource({ type: "list", ordered, items }));
      } else if (line.includes("|") && /^\|?[\s:|-]+\|[\s:|-]*$/.test(lines[index + 1] || "")) {
        const tableLines = [line, lines[index + 1]];
        const headers = cells(line);
        /** @type {ReportInline[][][]} */
        const rows = [];
        index += 2;
        while (index < lines.length && lines[index].includes("|") && lines[index].trim()) {
          tableLines.push(lines[index]);
          rows.push(cells(lines[index++]));
        }
        if (rows.every(row => row.length === headers.length)) nodes.push(fromSource({ type: "table", headers, rows }));
        else nodes.push(fromSource({ type: "paragraph", children: [fromSource({ type: "text", value: substitute(tableLines.join("\n")) })] }));
      } else {
        const content = [line];
        index++;
        while (index < lines.length && lines[index].trim() && !isBlockStart(lines[index])) {
          if (lines[index].includes("|") && /^\|?[\s:|-]+\|[\s:|-]*$/.test(lines[index + 1] || "")) break;
          content.push(lines[index++]);
        }
        nodes.push(fromSource({ type: "paragraph", children: inline(content.join("\n")) }));
      }
    }
    return nodes;
  }
  return blocks();
}

module.exports = { parseReportMarkdown, transformMarkdownLinkDestinations };
