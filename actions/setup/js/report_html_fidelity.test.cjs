import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { createRequire } from "module";
import { Parser } from "commonmark";

const require = createRequire(import.meta.url);
const { normalizeReport, normalizeReportImage, redactReportForRendering, assertRedactedReport, renderReport } = require("./report_ast.cjs");
const { parseReportMarkdown } = require("./report_markdown.cjs");
const { redactReport } = require("./report_redaction.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { clearRedactedDomains } = require("./sanitize_content_core.cjs");

const report = children => ({ type: "report", title: "HTML fidelity", agentTainted: true, children });
const parse = (source, agentTainted = true) => report(parseReportMarkdown(source, { agentTainted }));
const image = fields => ({ type: "image", url: "https://github.com/o/r/image.png", alt: "Mascot", ...fields });
const attribute = value => value.replace(/[&<>"']/g, character => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&apos;" })[character]);

beforeEach(() => {
  vi.stubGlobal("core", { info: () => {}, warning: () => {}, debug: () => {} });
  vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com");
  vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", "allowed-only");
  vi.stubEnv("GITHUB_SERVER_URL", "");
  vi.stubEnv("GITHUB_API_URL", "");
  vi.stubEnv("GH_AW_SECRET_NAMES", "");
});

afterEach(() => {
  clearRedactedDomains();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
});

describe("typed report image presentation", () => {
  it("renders only validated fields and escapes attribute text rather than accepting raw HTML", () => {
    const node = image({
      width: 120,
      height: 80,
      align: "right",
      alt: '"Mascot" <img src=x onerror=attack()> @user | & data',
      url: "https://github.com/o/r/image.png?a=1&b=2",
      onerror: "attack()",
      style: "display:none",
      agentTainted: true,
    });
    const input = report([{ type: "paragraph", agentTainted: true, children: [node] }]);
    const copy = structuredClone(input);
    const normalized = normalizeReport(input);
    expect(normalized.children[0].children[0]).toEqual({
      type: "image",
      url: node.url,
      alt: node.alt,
      width: 120,
      height: 80,
      align: "right",
      agentTainted: true,
    });
    const body = renderReport(input).body;
    expect(body).toBe('<img src="https://github.com/o/r/image.png?a=1&amp;b=2" alt="&quot;Mascot&quot; &lt;img src=x onerror=attack()&gt; &#64;user &#124; &amp; data" width="120" height="80" align="right">\n');
    expect(input).toEqual(copy);
    expect(normalizeReport(normalized)).toEqual(normalized);
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("retains Markdown serialization for images without layout fields", () => {
    expect(renderReport(report([{ type: "paragraph", children: [image({})] }])).body).toBe("![Mascot](https://github.com/o/r/image.png)\n");
  });

  it.each([
    "https://outside.invalid/image.png?data=sentinel",
    "https://github.com.outside.invalid/image.png",
    "https://github.com@outside.invalid/image.png",
    "https://%6futside.invalid/image.png",
    "https://[::1]/image.png",
    "//github.com/image.png",
    "http://github.com/image.png",
    "data:image/png;base64,c2VudGluZWw=",
    "DATA:image/svg+xml,<svg/>",
    "data&#58;image/png;base64,c2VudGluZWw=",
    "d&#97;ta:image/png;base64,c2VudGluZWw=",
    "data%3Aimage/png;base64,c2VudGluZWw=",
    "javascript:attack()",
  ])("rejects untrusted image sources in typed AST nodes without layout fields: %s", url => {
    for (const agentTainted of [true, false, undefined]) {
      const input = report([{ type: "paragraph", children: [image({ url, agentTainted })] }]);
      expect(() => normalizeReport(input)).toThrow(TypeError);
      expect(() => renderReport(input)).toThrow(TypeError);
    }
  });

  it("rejects image destinations introduced through inline AST slots", () => {
    const children = parseReportMarkdown("Framework {image}", { inlineSlots: { image: [image({ url: "https://outside.invalid/leak", agentTainted: false })] }, agentTainted: false });
    expect(() => renderReport(report(children))).toThrow("Report URLs must use an allowed HTTPS domain");
  });

  it("revalidates image domains after policy changes before rendering", () => {
    const input = redactReportForRendering(report([{ type: "paragraph", children: [image({})] }]));
    vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "trusted.invalid");
    expect(() => renderReport(input)).toThrow("Report URLs must use an allowed HTTPS domain");
  });

  it.each([0, -1, 10001, 1.5, NaN, Infinity, "120", '120" onerror="attack()', null, {}, []])("rejects invalid image dimensions %j without echoing them", dimension => {
    for (const field of ["width", "height"]) {
      expect(() => normalizeReportImage(image({ [field]: dimension }))).toThrow("Report image dimensions must be integers between 1 and 10000");
    }
  });

  it("requires primitive numbers for both dimensions without coercion", () => {
    const valueOf = vi.fn(() => 120);
    for (const dimension of [true, false, 120n, Object(120), { valueOf }, () => 120, Symbol("dimension")]) {
      for (const field of ["width", "height"]) {
        expect(() => normalizeReportImage(image({ [field]: dimension }))).toThrow("Report image dimensions must be integers between 1 and 10000");
      }
    }
    expect(valueOf).not.toHaveBeenCalled();
  });

  it.each([1, 120, 10000])("retains valid width and height as numbers: %i", dimension => {
    const normalized = normalizeReportImage(image({ width: dimension, height: dimension }));
    expect(normalized.width).toBe(dimension);
    expect(normalized.height).toBe(dimension);
    expect(typeof normalized.width).toBe("number");
    expect(typeof normalized.height).toBe("number");
  });

  it.each(["LEFT", "top", 'right" onload="attack()', "", null, 1])("rejects invalid typed alignment %j", align => {
    expect(() => normalizeReportImage(image({ align }))).toThrow("Invalid report image alignment");
  });

  it.each([true, false, undefined])("redacts image attributes and code regardless of provenance %s", agentTainted => {
    vi.stubEnv("GH_AW_SECRET_NAMES", "IMAGE_FIDELITY");
    vi.stubEnv("SECRET_IMAGE_FIDELITY", 'image-fidelity-"secret"-fixture');
    const secret = process.env.SECRET_IMAGE_FIDELITY;
    const children = [
      { type: "paragraph", agentTainted, children: [image({ width: 120, alt: secret, agentTainted }), { type: "code", value: secret, agentTainted }] },
      { type: "code_block", language: "html", value: `<img alt='${secret}'>`, agentTainted },
    ];
    const prepared = redactReportForRendering(report(children));
    expect(() => assertRedactedReport(prepared)).not.toThrow();
    const body = renderReport(report(children)).body;
    expect(body).not.toContain("image-fidelity-");
    expect(body).toContain("[REDACTED]");
    prepared.children[0].children[0].alt = secret;
    expect(() => assertRedactedReport(prepared)).toThrow("unredacted string");
  });

  it("offers imported media to coarse redaction without swallowing framework siblings", () => {
    const agent = parseReportMarkdown('<img src="https://github.com/o/r/image.png" width="120" alt="Mascot">', { agentTainted: true });
    const input = report([...agent, { type: "paragraph", agentTainted: false, children: [{ type: "text", value: "Framework attribution", agentTainted: false }] }]);
    const redacted = redactReport(input, node => node.type === "image");
    expect(renderReport(redacted).body).toBe("Content redacted.\n\nFramework attribution\n");
    expect(agent[0].children[0].agentTainted).toBe(true);
  });

  it("measures escaped HTML against publication limits and redacts the complete agent subtree", () => {
    const input = report([
      { type: "paragraph", agentTainted: true, children: [image({ width: 120, alt: "<&".repeat(1000), agentTainted: true })] },
      { type: "paragraph", agentTainted: false, children: [{ type: "text", value: "Complete framework attribution", agentTainted: false }] },
    ]);
    expect(renderReport(input).body.length).toBeGreaterThan(8000);
    const fitted = renderSizedReport(input, 200);
    expect(fitted.body.length).toBeLessThanOrEqual(200);
    expect(fitted.body).toContain("Content redacted to fit size limit.");
    expect(fitted.body).toContain("Complete framework attribution");
    expect(fitted.body).not.toContain("<img ");
  });
});

describe("report HTML import boundary", () => {
  it.each(["<br>", "<br/>", "<BR />"])("imports %s and nonbreaking spaces as explicit formatting", markup => {
    const input = parse(`prod:&nbsp;never${markup}stg:&nbsp;ready`);
    expect(input.children[0].children.map(node => node.type)).toEqual(["text", "nonbreaking_space", "text", "line_break", "text", "nonbreaking_space", "text"]);
    expect(renderReport(input).body).toBe("prod:&nbsp;never<br>stg:&nbsp;ready\n");
  });

  it("imports safe inline HTML and named dash entities as typed formatting", () => {
    const source = "<p>Press <kbd>Ctrl</kbd>+<kbd>C</kbd>, then run <code>copy()</code><sup>1</sup> &mdash; safely.</p>";
    const input = parse(source);
    expect(input.children).toMatchObject([
      {
        type: "paragraph",
        children: [
          { type: "text", value: "Press " },
          { type: "keyboard", children: [{ type: "text", value: "Ctrl" }] },
          { type: "text", value: "+" },
          { type: "keyboard", children: [{ type: "text", value: "C" }] },
          { type: "text", value: ", then run " },
          { type: "code", value: "copy()", html: true },
          { type: "superscript", children: [{ type: "text", value: "1" }] },
          { type: "text", value: " " },
          { type: "text", value: "\u2014", entity: "mdash" },
          { type: "text", value: " safely." },
        ],
      },
    ]);
    const body = renderReport(input).body;
    expect(body).toBe("Press <kbd>Ctrl</kbd>+<kbd>C</kbd>, then run <code>copy()</code><sup>1</sup> &mdash; safely.\n");
    expect(renderReport(parse(body)).body).toBe(body);
    expect(renderReport(parse(sanitizeContent(source))).body).toBe(body);
    const redacted = redactReport(input, node => node.type === "text" && node.value === "Ctrl");
    expect(renderReport(redacted).body).not.toContain("<kbd>Ctrl</kbd>");
    expect(renderReport(redacted).body).toContain("Content redacted.");
  });

  it("balances nested keyboard tags and keeps Markdown syntax inside code literal", () => {
    const source = "<p><kbd><kbd>Ctrl</kbd>+[C](https://github.com)</kbd> <code>![x](https://github.com/image.png) [link](https://github.com)</code></p>";
    const input = parse(source);
    expect(input.children[0].children[0]).toMatchObject({
      type: "keyboard",
      children: [
        { type: "keyboard", children: [{ type: "text", value: "Ctrl" }] },
        { type: "text", value: "+" },
        { type: "link", url: "https://github.com/" },
      ],
    });

    const body = renderReport(input).body;
    expect(body).toContain("<kbd><kbd>Ctrl</kbd>+[C](https://github.com/)</kbd>");
    expect(body).toContain("`![x](https://github.com/image.png) [link](https://github.com)`");
    const walker = new Parser().parse(body).walker();
    const links = [];
    const images = [];
    let event;
    while ((event = walker.next())) {
      if (!event.entering) continue;
      if (event.node.type === "link") links.push(event.node.destination);
      if (event.node.type === "image") images.push(event.node.destination);
    }
    expect(links).toEqual(["https://github.com/"]);
    expect(images).toEqual([]);
    expect(renderReport(parse(body)).body).toBe(body);

    const substituted = report(
      parseReportMarkdown("<p><code>{value}</code></p>", {
        context: { value: "![x](https://github.com/image.png) [link](https://github.com)" },
        agentTainted: true,
      })
    );
    const substitutedBody = renderReport(substituted).body;
    expect(substitutedBody).toContain("`![x](https://github.com/image.png) [link](https://github.com)`");
    expect(renderReport(parse(substitutedBody)).body).toBe(substitutedBody);
  });

  it("keeps escaped named spaces and dashes literal across repeated round trips", () => {
    const source = "\\&nbsp; \\&mdash; \\&ndash;";
    const body = "&amp;nbsp; &amp;mdash; &amp;ndash;\n";
    expect(renderReport(parse(source)).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
    expect(renderReport(parse("\\&amp;nbsp; \\&amp;mdash; \\&amp;ndash;")).body).toBe(body);
    expect(renderReport(parse("<kbd>\\&amp;nbsp;</kbd>")).body).toBe("<kbd>&amp;nbsp;</kbd>\n");
  });

  it.each([
    ["`&amp;nbsp; &amp;mdash; &amp;ndash;`", "`&nbsp; &mdash; &ndash;`\n"],
    ["![&amp;nbsp; &amp;mdash;](https://github.com/image?x=&amp;ndash;)", "![&amp;nbsp; &amp;mdash;](https://github.com/image?x=&amp;ndash;)\n"],
    ["[link](https://github.com/path?x=&amp;nbsp;&y=&amp;mdash;)", "[link](https://github.com/path?x=&amp;nbsp;&y=&amp;mdash;)\n"],
    ['<img src="https://github.com/image" alt="&amp;ndash;">', "![&amp;ndash;](https://github.com/image)\n"],
    ['<span title="&amp;nbsp;">literal</span>', '&lt;span title="&amp;nbsp;"&gt;literal&lt;/span&gt;\n'],
    ["<https://github.com/path?x=&amp;mdash;>", "[https://github.com/path?x=&amp;mdash;](https://github.com/path?x=&amp;mdash;)\n"],
    ["https://github.com/path?x=&amp;nbsp;", "[https://github.com/path?x=&amp;nbsp;](https://github.com/path?x=&amp;nbsp;)\n"],
    ["![&amp;nbsp;](https://outside.invalid/image)", "&amp;nbsp; (image unavailable: URL must use an allowed HTTPS domain)\n"],
  ])("restores escaped entities in whole inline captures: %s", (source, expected) => {
    for (const input of [source, source, expected]) {
      const parsed = parse(input);
      expect(JSON.stringify(parsed)).not.toContain("gh-aw-literal-entity-");
      const body = renderReport(parsed).body;
      expect(body).toBe(expected);
      expect(body).not.toContain("gh-aw-literal-entity-");
    }
  });

  it("keeps literal entity-looking URL query values in rendered Markdown", () => {
    const body = renderReport(parse("[link](https://github.com/path?x=&amp;nbsp;)")).body;
    const link = new Parser().parse(body).firstChild.firstChild;
    expect(link.destination).toBe("https://github.com/path?x=&nbsp;");
  });

  it("still redacts secrets and rejects untrusted destinations in captured fields", () => {
    vi.stubEnv("GH_AW_SECRET_NAMES", "ENTITY_FIXTURE");
    vi.stubEnv("SECRET_ENTITY_FIXTURE", "sensitive-entity-fixture");
    const body = renderReport(parse("`sensitive-entity-fixture &amp;nbsp;` ![sensitive-entity-fixture &amp;mdash;](https://github.com/image) [link](https://github.com@outside.invalid/?x=&amp;ndash;)")).body;
    expect(body).not.toContain("sensitive-entity-fixture");
    expect(body).not.toContain("gh-aw-literal-entity-");
    expect(body).not.toContain("outside.invalid");
    expect(body).toContain("[REDACTED]");
    expect(body).toContain("link unavailable");
  });

  it("does not consume user text that resembles the private literal-entity marker", () => {
    const marker = "\uE000gh-aw-literal-entity-0\uE001";
    expect(parseReportMarkdown(marker)[0].children[0].value).toBe(marker);
    expect(() => parseReportMarkdown(`\uE000gh-aw-literal-entity-${"_".repeat(40000)}`)).not.toThrow();
  });

  it.each([
    ["<p><EM>value</EM></p>", "emphasis", "*value*\n"],
    ["<p><STRONG>value</STRONG></p>", "strong", "**value**\n"],
    ["<p><B>value</B></p>", "strong", "**value**\n"],
  ])("normalizes mixed-case inline formatting in %s", (source, type, expected) => {
    const input = parse(source);
    expect(input.children[0].children[0].type).toBe(type);
    expect(renderReport(input).body).toBe(expected);
    expect(renderReport(parse(expected)).body).toBe(expected);
  });

  it("collapses physical HTML cell wraps while retaining explicit breaks", () => {
    const source = "<table><tr><th>Key</th><th>Value</th></tr><tr><td>a</td><td>First\nsecond<br>third</td></tr></table>";
    const input = parse(source);
    const body = "| Key | Value |\n| --- | --- |\n| a | First second<br>third |\n";
    expect(input.children[0].type).toBe("table");
    expect(renderReport(input).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("collapses heading wraps while retaining explicit breaks", () => {
    const input = parse("<h2>First\nsecond<br>third</h2>");
    const body = "### First second<br>third\n";
    expect(input.children[0]).toMatchObject({
      type: "heading",
      children: [{ type: "text", value: "First second" }, { type: "line_break" }, { type: "text", value: "third" }],
    });
    expect(renderReport(input).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("substitutes templates in preformatted HTML blocks", () => {
    const input = report(parseReportMarkdown("<pre><code>{workflow_name}</code></pre>", { context: { workflow_name: "Worker" }, agentTainted: true }));
    const body = "```\nWorker\n```\n";
    expect(input.children[0]).toMatchObject({ type: "code_block", value: "Worker" });
    expect(renderReport(input).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("unwraps a sole multiline code child in preformatted HTML and retains surrounding whitespace", () => {
    const input = report(
      parseReportMarkdown("<pre>\n<code>{workflow_name}</code>\n</pre>", {
        context: { workflow_name: "Worker" },
        agentTainted: true,
      })
    );
    expect(input.children[0]).toMatchObject({ type: "code_block", value: "\nWorker\n" });
    const body = "```\n\nWorker\n```\n";
    expect(renderReport(input).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("keeps indented Markdown continuations in their paragraph", () => {
    const source = "Paragraph\n  # continuation";
    const input = parse(source);
    expect(input.children).toHaveLength(1);
    expect(input.children[0].type).toBe("paragraph");
    const body = "Paragraph\n \\# continuation\n";
    expect(renderReport(input).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("preserves headerless HTML table cells and their formatting across round trips", () => {
    const source = "<table><tr><td>First<br>line</td><td><code>value</code> &mdash; <kbd>K</kbd></td></tr></table>";
    const input = parse(source);
    expect(input.children[0]).toMatchObject({
      type: "table",
      headers: [],
      rows: [
        [
          [{ type: "text", value: "First" }, { type: "line_break" }, { type: "text", value: "line" }],
          [{ type: "code", value: "value", html: true }, { type: "text", value: " " }, { type: "text", entity: "mdash" }, { type: "text", value: " " }, { type: "keyboard" }],
        ],
      ],
    });
    const body = `${source}\n`;
    expect(renderReport(input).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
    expect(renderReport(parse(sanitizeContent(source))).body).toBe(body);
  });

  it("escapes code and unsupported table markup while preserving named dash references", () => {
    const source = "<table><tr><td><code>&lt;script&gt;attack()&lt;/script&gt;</code></td><td><span>unsafe</span> &ndash;</td></tr></table>";
    const body = "<table><tr><td><code>&lt;script&gt;attack()&lt;/script&gt;</code></td><td>&lt;span&gt;unsafe&lt;/span&gt; &ndash;</td></tr></table>\n";
    expect(renderReport(parse(source)).body).toBe(body);
    expect(renderReport(parse(body)).body).toBe(body);
    expect(renderReport(parse('<table><tr><td class="x">unsafe</td></tr></table>')).body).toContain('&lt;td class="x"&gt;');
  });

  it("redacts secrets spanning HTML code and named dashes in headerless cells", () => {
    vi.stubEnv("GH_AW_SECRET_NAMES", "REPORT_DASH_SECRET");
    vi.stubEnv("SECRET_REPORT_DASH_SECRET", "secret-prefix\u2014secret-suffix");
    const source = "<table><tr><td><code>secret-prefix</code>&mdash;secret-suffix</td></tr></table>";
    const body = renderReport(parse(source)).body;
    expect(body).not.toContain("secret-prefix");
    expect(body).not.toContain("secret-suffix");
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("keeps HTML tables with Markdown links escaped rather than importing attributed anchors", () => {
    const source = "<table><tr><td>[link](https://github.com)</td></tr></table>";
    const body = renderReport(parse(source)).body;
    expect(body).toContain("&lt;table&gt;");
    expect(body).not.toContain("<a ");
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it.each([
    ["<p>Paragraph</p>", "paragraph", "Paragraph\n"],
    ["<h2>Heading</h2>", "heading", "### Heading\n"],
    ["<blockquote><p>Quote</p></blockquote>", "quote", "> Quote\n"],
    ["<ul><li>one</li><li>two</li></ul>", "list", "- one\n- two\n"],
    ["<ol><li>one</li><li>two</li></ol>", "list", "1. one\n2. two\n"],
    ["<hr>", "separator", "---\n"],
    ["<pre><code><br>&nbsp;</code></pre>", "code_block", "```\n<br>&nbsp;\n```\n"],
    ["<table><thead><tr><th>Key</th><th>Value</th></tr></thead><tbody><tr><td>a</td><td>b</td></tr></tbody></table>", "table", "| Key | Value |\n| --- | --- |\n| a | b |\n"],
  ])("imports attribute-free block markup %s as a typed %s", (source, type, expected) => {
    const input = parse(source);
    expect(input.children[0].type).toBe(type);
    expect(renderReport(input).body).toBe(expected);
    expect(renderReport(parse(expected)).body).toBe(expected);
    expect(renderReport(parse(sanitizeContent(source))).body).toBe(expected);
  });

  it.each([
    ["  <h4>Indented heading</h4>", "heading", "#### Indented heading\n"],
    ["  <ol><li>first</li><li>second</li></ol>", "list", "1. first\n2. second\n"],
  ])("preserves indentation when importing %s", (source, type, expected) => {
    const input = parse(source);
    expect(input.children[0].type).toBe(type);
    if (type === "list") expect(input.children[0].ordered).toBe(true);
    expect(renderReport(input).body).toBe(expected);
    expect(renderReport(parse(expected)).body).toBe(expected);
    expect(renderReport(parse(sanitizeContent(source))).body).toBe(expected);
  });

  it("keeps many plain Markdown paragraphs on the ordinary import path", () => {
    const source = Array.from({ length: 3000 }, (_, index) => `Plain paragraph ${index}`).join("\n\n");
    const body = renderReport(parse(source)).body;

    expect(body).toBe(`${source}\n`);
    expect(parse(body).children).toHaveLength(3000);
  });

  it("indexes many short HTML blocks without rebuilding the remaining document", () => {
    const source = Array.from({ length: 1000 }, (_, index) => `<p>Block ${index}</p>`).join("\n");
    const input = parse(source);
    expect(input.children).toHaveLength(1000);
    expect(renderReport(input).body).toBe(Array.from({ length: 1000 }, (_, index) => `Block ${index}`).join("\n\n") + "\n");
  });

  it("handles many HTML block candidates with no closing tags", () => {
    const source = Array.from({ length: 1000 }, (_, index) => `<p>Unclosed ${index}`).join("\n");
    const input = parse(source);
    expect(input.children).toHaveLength(1000);
    expect(renderReport(input).body).toContain("&lt;p&gt;Unclosed 0");
    expect(renderReport(input).body).toContain("&lt;p&gt;Unclosed 999");
  });

  it.each(["code", "kbd", "sup"])("bounds repeated unmatched <%s> candidates", name => {
    const source = `<${name}>literal `.repeat(2000);
    const body = renderReport(parse(source)).body;
    expect(body).toContain(`&lt;${name}&gt;literal`);
    expect(body.length).toBeGreaterThan(source.length);
  });

  it("keeps line breaks and entities literal in code and escapes unsupported markup", () => {
    const literal = "`<br>&nbsp;<kbd>x</kbd><sup>2</sup>&mdash;`\n\n```html\n<br>&nbsp;<kbd>x</kbd><sup>2</sup>&mdash;\n```";
    expect(renderReport(parse(literal)).body).toBe(`${literal}\n`);
    expect(renderReport(parse('<br class="example"> <span>text</span> <script>code</script> <p class="extra">paragraph</p> &unknown; \\<br> \\&nbsp; \\&mdash;')).body).toBe(
      '&lt;br class="example"&gt; &lt;span&gt;text&lt;/span&gt; &lt;script&gt;code&lt;/script&gt; &lt;p class="extra"&gt;paragraph&lt;/p&gt; &amp;unknown; &lt;br&gt; &amp;nbsp; &amp;mdash;\n'
    );
  });

  it.each(["<details open><summary>Open</summary>", "<details open>\n<summary>Open</summary>"])("preserves expanded details blocks: %s", opening => {
    const source = `${opening}\n\nbody\n\n</details>`;
    const input = parse(source);
    expect(input.children).toEqual([
      {
        type: "details",
        open: true,
        agentTainted: true,
        summary: "Open",
        children: [{ type: "paragraph", agentTainted: true, children: [{ type: "text", value: "body", agentTainted: true }] }],
      },
    ]);
    expect(normalizeReport(input).children[0].open).toBe(true);
    const body = renderReport(input).body;
    expect(body).toBe("<details open>\n<summary>Open</summary>\n\nbody\n\n</details>\n");
    expect(renderReport(parse(body)).body).toBe(body);
    expect(renderReport(parse(sanitizeContent(source))).body).toBe(body);
  });

  it.each(["<details><summary>Closed</summary>", "<details>\n<summary>Closed</summary>"])("keeps details collapsed by default: %s", opening => {
    const input = parse(`${opening}\n\nbody\n\n</details>`);
    expect(input.children[0].type).toBe("details");
    expect(input.children[0]).not.toHaveProperty("open");
    expect(normalizeReport(input).children[0]).not.toHaveProperty("open");
    expect(renderReport(input).body).toBe("<details>\n<summary>Closed</summary>\n\nbody\n\n</details>\n");
  });

  it("recognizes expanded details immediately after a paragraph", () => {
    const input = parse("Introduction\n<details open>\n<summary>Open</summary>\n\nbody\n\n</details>");
    expect(input.children.map(node => node.type)).toEqual(["paragraph", "details"]);
    expect(input.children[1].open).toBe(true);
    expect(renderReport(input).body).toBe("Introduction\n\n<details open>\n<summary>Open</summary>\n\nbody\n\n</details>\n");
  });

  it.each(['class="extra"', 'open class="extra"', 'onclick="attack()"', 'open onclick="attack()"', 'open="true"', "open open"])("keeps unsupported details attributes inert: %s", attributes => {
    for (const separator of ["", "\n"]) {
      const input = parse(`<details ${attributes}>${separator}<summary>Rejected</summary>\n\nbody\n\n</details>`);
      expect(input.children.some(node => node.type === "details")).toBe(false);
      const body = renderReport(input).body;
      expect(body).not.toContain("<details");
      expect(body).toContain("&lt;details ");
    }
  });

  it.each([
    '<img src="https://github.com/o/r/image.png" alt="Mascot" width="120" height="80" align="right" />',
    "<IMG ALIGN='RIGHT' HEIGHT='80' WIDTH='120' ALT='Mascot' SRC='https://github.com/o/r/image.png'>",
    "<img\tsrc=https://github.com/o/r/image.png alt=Mascot width=120 height=80 align=right>",
  ])("imports safe presentation as tainted typed media: %s", source => {
    const input = parse(source);
    expect(input.children).toEqual([{ type: "paragraph", agentTainted: true, children: [image({ width: 120, height: 80, align: "right", agentTainted: true })] }]);
    expect(renderReport(input).body).toBe('<img src="https://github.com/o/r/image.png" alt="Mascot" width="120" height="80" align="right">\n');
  });

  it("keeps entities and markup inside alt text from becoming attributes or report structure", () => {
    const alt = '" onerror="attack()" > </details> <script>payload</script> `code` **bold** @user';
    const source = `<img src="https://github.com/o/r/image.png" width="120" alt="${attribute(alt)}">`;
    const input = parse(source);
    expect(input.children[0].children).toEqual([image({ width: 120, alt, agentTainted: true })]);
    const body = renderReport(input).body;
    expect(body.match(/<img /g)).toHaveLength(1);
    expect(body).not.toContain("<script>");
    expect(body).not.toContain("</details>");
    expect(body).toContain("&quot; onerror=&quot;attack()&quot;");
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it("substitutes scalar fields only after parsing attributes", () => {
    const children = parseReportMarkdown('<img src="{url}" alt="{alt}" width="{width}">', {
      context: { url: "https://github.com/o/r/image.png", alt: '"> <img src=x onerror=attack()>', width: 120 },
      agentTainted: true,
    });
    const body = renderReport(report(children)).body;
    expect(body).toContain('alt="&quot;&gt; &lt;img src=x onerror=attack()&gt;"');
    expect(body.match(/<img /g)).toHaveLength(1);
  });

  it.each([
    "<img src=x width=120>",
    '<img src="http://github.com/image.png" width="120">',
    '<img src="//github.com/image.png" width="120">',
    '<img src="javascript:attack()" width="120">',
    '<img src="data:image/png;base64,payload" width="120">',
    '<img src="https://github.com@outside.invalid/image.png" width="120">',
    '<img src="https://github.com.outside.invalid/image.png" width="120">',
    '<img src="https://[::1]/image.png" width="120">',
    '<img src="https://%6futside.invalid/image.png" width="120">',
    '<img src="https://github.com./image.png" width="120">',
    '<img src="https://github.com/image.png" src="https://outside.invalid/image.png" width="120">',
    '<img SRC="https://github.com/image.png" src="https://github.com/other.png" width="120">',
    '<img src="https://github.com/image.png" width="120" onerror="attack()">',
    '<img src="https://github.com/image.png" width="120" style="display:none">',
    '<img src="https://github.com/image.png" width="120" title="hidden">',
    '<img src="https://github.com/image.png" width="120" data-payload="hidden">',
    '<img src="https://github.com/image.png" width="120" srcset="https://outside.invalid/leak">',
    '<img src="https://github.com/image.png" width="120" agentTainted="false">',
    '<img src="https://github.com/image.png" width="120" sizeProtected="true">',
    '<img src="https://github.com/image.png" width="120%" >',
    '<img src="https://github.com/image.png" width="1e3">',
    '<img src="https://github.com/image.png" width="-1">',
    '<img src="https://github.com/image.png" width="10001">',
    '<img src="https://github.com/image.png" align="top">',
    '<img src="https://github.com/image.png" width="120"disabled>',
    '<img src="https://github.com/image.png" width="120',
    '<img src="https://github.com/image.png"\nwidth="120">',
    '<img-other src="https://github.com/image.png" width="120">',
    '<img:other src="https://github.com/image.png" width="120">',
    '<picture><source srcset="https://github.com/image.png"></picture>',
    '<video src="https://github.com/video.mp4"></video>',
  ])("leaves unsupported or unsafe HTML visible and inert: %s", source => {
    const body = renderReport(parse(source)).body;
    expect(body).not.toMatch(/<(?:img|picture|source|video)\b/i);
    expect(body).toContain("&lt;");
  });

  it.each(["allowed-only", "allowed-or-code-region"])("enforces domain policy for media even with backticks in attributes under %s", policy => {
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
    const source = '<img alt="`" width="120" src="https://outside.invalid/image.png?leak=sentinel">`';
    expect(renderReport(parse(sanitizeContent(source))).body).not.toContain("<img ");
    const body = renderReport(parse(source)).body;
    expect(body).not.toContain("<img ");
    expect(body).not.toContain("https://outside.invalid");
  });

  it.each(["allowed-only", "allowed-or-code-region"])("rechecks Markdown image domains after HTML attributes change code boundaries under %s", policy => {
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
    const source = '<img alt="`" width="120" src="https://github.com/i.png">![payload](https://outside.invalid/collect?data=sentinel)`';
    const sanitized = sanitizeContent(source);
    if (policy === "allowed-only") expect(sanitized).toContain("![payload]((outside.invalid/redacted))");
    const body = renderReport(parse(sanitized)).body;
    expect(body).toContain("image unavailable: URL must use an allowed HTTPS domain");
    expect(body).not.toContain("https://outside.invalid");
    expect(body).not.toContain("data=sentinel");
    const walker = new Parser().parse(body).walker();
    let event;
    while ((event = walker.next())) {
      if (event.node.type === "image") expect(event.node.destination).not.toContain("outside.invalid");
      if (event.node.type.startsWith("html_")) expect(event.node.literal).not.toContain("outside.invalid");
    }
  });

  it.each([
    "data:image/png;base64,c2VudGluZWw=",
    "DATA:image/svg+xml,PHN2Zz48L3N2Zz4=",
    "data&#58;image/png;base64,c2VudGluZWw=",
    "d&#97;ta:image/png;base64,c2VudGluZWw=",
    "data%3Aimage/png;base64,c2VudGluZWw=",
    "https://outside.invalid/image.png",
    "https://github.com.outside.invalid/image.png",
    "https://github.com@outside.invalid/image.png",
  ])("refuses an untrusted image destination through Markdown and HTML import: %s", url => {
    for (const source of [`![payload](${url})`, `<img src="${url}" width="120" alt="payload">`]) {
      const input = parse(source);
      expect(JSON.stringify(input)).not.toContain('"type":"image"');
      const body = renderReport(input).body;
      const walker = new Parser().parse(body).walker();
      let event;
      while ((event = walker.next())) {
        expect(event.node.type).not.toBe("image");
        if (event.node.type.startsWith("html_")) expect(event.node.literal).not.toContain("<img");
      }
    }
  });

  it.each(["https://github.com/a.png", "https://media.github.com/a.png"])("allows Markdown images on configured domains: %s", url => {
    expect(parse(`![payload](${url})`).children[0].children).toEqual([image({ url, alt: "payload", agentTainted: true })]);
  });

  it.each(["[payload](https://outside.invalid/leak)", "<https://outside.invalid/leak>", "https://outside.invalid/leak"])("rechecks other renderable destinations after HTML consumes an attribute backtick: %s", link => {
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", "allowed-or-code-region");
    const source = `<img alt="\`" width="120" src="https://github.com/i.png">${link}\``;
    const body = renderReport(parse(sanitizeContent(source))).body;
    expect(body).toContain("unavailable");
    const walker = new Parser().parse(body).walker();
    let event;
    while ((event = walker.next())) {
      if (event.node.type === "link") expect(new URL(event.node.destination).hostname).toBe("github.com");
    }
  });

  it("uses the configured allowlist, including permitted subdomains", () => {
    vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "*.trusted.invalid");
    const body = renderReport(parse('<img src="https://media.trusted.invalid/a.png" width="120">')).body;
    expect(body).toBe('<img src="https://media.trusted.invalid/a.png" alt="" width="120">\n');
    expect(renderReport(parse('<img src="https://media.trusted.invalid.attacker.invalid/a.png" width="120">')).body).not.toContain("<img ");
  });

  it("retains configured domain restrictions while preserving literal code under the default URL policy", () => {
    const source = '<img src="https://outside.invalid/image.png?leak=sentinel" width="120">\n\n```html\nList<T> <!-- comment --> https://outside.invalid/leak\n```\n\n`Array<T>`';
    const body = renderReport(parse(sanitizeContent(source))).body;
    expect(body).not.toContain("<img ");
    expect(body).not.toContain("https://outside.invalid");
    expect(body).toContain("List<T> <!-- comment -->");
    expect(body).toContain("`Array<T>`");
  });

  it.each(["`List<T>`", "``List<T> `example` ``", "```List<T>```", "~~~html\n<img src=x onerror=attack()>\n<!-- example -->\n~~~", "````html\nList<T>\n```\n````"])("keeps code literal rather than importing its HTML: %s", source => {
    const input = parse(source);
    expect(JSON.stringify(input)).not.toContain('"type":"image"');
    expect(renderReport(input).body).toContain(source.includes("List<T>") ? "List<T>" : "<img src=x onerror=attack()>");
  });

  it("does not mistake inline triple-backtick code followed by prose for a fence", () => {
    expect(renderReport(parse("```List<T>``` then <Abc>")).body).toBe("`List<T>` then &lt;Abc&gt;\n");
  });

  it("does not reinterpret a suffix of an unmatched backtick run as an opening delimiter", () => {
    const input = parse("````List<T> `single`");
    expect(input.children[0].children).toEqual([
      { type: "text", value: "````List<T> ", agentTainted: true },
      { type: "code", value: "single", agentTainted: true },
    ]);
  });

  it("separates code delimiters from a following neutralized mention", () => {
    const input = report([
      {
        type: "paragraph",
        children: [
          { type: "code", value: '` <img src="https://outside.invalid/a.png" onerror=attack()>' },
          { type: "text", value: "@user" },
        ],
      },
    ]);
    const body = renderReport(input).body;
    expect(body).toContain("`` ` <img");
    expect(body).toContain("`` `@user`");
    const walker = new Parser().parse(body).walker();
    let event;
    while ((event = walker.next())) expect(event.node.type).not.toMatch(/^html_/);
  });

  it.each(["soft_break", "hard_break"])("keeps code after an image-only line in inline Markdown context with %s", type => {
    const input = report([{ type: "paragraph", children: [image({ width: 120 }), { type }, { type: "code", value: "<script>attack()</script>" }] }]);
    const body = renderReport(input).body;
    expect(body).toContain('&#32;<img src="https://github.com/o/r/image.png" alt="Mascot" width="120">');
    const walker = new Parser().parse(body).walker();
    let event;
    const code = [];
    while ((event = walker.next())) {
      if (event.node.type.startsWith("html_")) expect(event.node.literal).not.toContain("<script>");
      if (event.node.type === "code") code.push(event.node.literal);
    }
    expect(code).toContain("<script>attack()</script>");
    expect(renderReport(parse(body)).body).toBe(body);
  });

  it.each(["https://outside.invalid/collect?data=sentinel", "data:image/svg+xml,payload"])("keeps HTML image examples inert after multiline subscript markup: %s", url => {
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", "allowed-or-code-region");
    const example = `<img src="${url}">`;
    const source = `<sub>\ntext</sub>\n\`${example}\``;
    const body = renderReport(parse(sanitizeContent(source))).body;
    expect(body).toContain("<sub> text</sub>");
    const walker = new Parser().parse(body).walker();
    let event;
    const code = [];
    while ((event = walker.next())) {
      if (event.node.type === "code") code.push(event.node.literal);
      if (event.node.type.startsWith("html_")) expect(event.node.literal).not.toContain("<img");
      expect(event.node.type).not.toBe("image");
    }
    expect(code).toContain(example);
  });

  it("rejects secret-bearing fence info strings rather than publishing an unredacted field", () => {
    vi.stubEnv("GH_AW_SECRET_NAMES", "HTML_FUZZ");
    vi.stubEnv("SECRET_HTML_FUZZ", "html-fuzz-secret-fixture");
    expect(() => renderReport(parse("```html-fuzz-secret-fixture\n<T>\n```"))).toThrow("Report contains an unredacted string");
  });

  it("keeps an escaped opening bracket literal instead of importing media", () => {
    expect(renderReport(parse('\\<img src="https://github.com/image.png" width="120">')).body).not.toContain("<img ");
    expect(renderReport(parse("\\<T>")).body).toBe("&lt;T&gt;\n");
  });

  it("handles long malformed tags, quote storms, and unmatched delimiters without granting raw HTML", () => {
    for (const source of [
      "<img ".repeat(10000),
      '<img alt="' + "<img ".repeat(10000),
      '<img src="https://github.com/a.png" alt=' + "'\"".repeat(10000),
      "`".repeat(10000) + "<img src=x>",
      '<img src="https://github.com/a.png" width="' + "9".repeat(10000) + '">',
    ]) {
      const body = renderReport(parse(source)).body;
      expect(body).not.toContain("<img ");
    }
  });
});

describe("seeded adversarial HTML fidelity fuzzing", () => {
  function generator(seed) {
    return maximum => {
      seed ^= seed << 13;
      seed ^= seed >>> 17;
      seed ^= seed << 5;
      return (seed >>> 0) % maximum;
    };
  }

  it("round-trips 1000 valid media variants without losing presentation, provenance, or redaction", () => {
    const next = generator(0x18829290);
    const alts = ["Mascot", "x > y", "<T>", '"quoted" & text', "literal onerror=example", "`code` **bold**", "@user | table", "</details><script>attack()</script>"];
    for (let index = 0; index < 1000; index++) {
      const width = 1 + next(10000);
      const height = 1 + next(10000);
      const align = ["left", "right", "center"][next(3)];
      const alt = alts[next(alts.length)];
      const fields = [
        ["src", "https://github.com/o/r/image.png?a=1&b=2"],
        ["alt", alt],
        ["width", String(width)],
        ["height", String(height)],
        ["align", align],
      ];
      for (let i = fields.length - 1; i > 0; i--) {
        const j = next(i + 1);
        [fields[i], fields[j]] = [fields[j], fields[i]];
      }
      const source = `<${next(2) ? "IMG" : "img"}${fields
        .map(([key, value]) => {
          const quote = next(2) ? '"' : "'";
          return `${next(2) ? " " : "\t"}${next(2) ? key : key.toUpperCase()}=${quote}${attribute(value)}${quote}`;
        })
        .join("")}${next(2) ? " />" : ">"}`;
      const input = parse(source);
      expect(input.children[0].children).toEqual([image({ url: fields.find(([key]) => key === "src")[1], alt, width, height, align, agentTainted: true })]);
      const body = renderReport(input).body;
      expect(renderReport(parse(body)).body).toBe(body);
    }
  }, 20000);

  it.each([0x29009188, 0x18829290, 0x12345678, 0xabcdef01])(
    "keeps 2000 malformed or encoded mutations within publication boundaries for seed %i",
    seed => {
      vi.stubEnv("GH_AW_SECRET_NAMES", "HTML_FUZZ");
      vi.stubEnv("SECRET_HTML_FUZZ", "html-fuzz-secret-fixture");
      const next = generator(seed);
      const atoms = [
        "<img",
        ">",
        ' src="https://github.com/a.png"',
        ' src="https://outside.invalid/leak"',
        ' width="120"',
        " onerror=attack()",
        ' alt="` > <script>attack()</script>"',
        " title=hidden",
        " data-payload=hidden",
        "\n",
        "\r\n",
        "'",
        '"',
        " ",
        "/",
        "\\",
        "`",
        "```",
        "&lt;",
        "&#34;",
        "&#96;",
        "\u200b",
        "html-fuzz-secret-fixture",
        "&#104;tml-fuzz-secret-fixture",
        '<img src="https://github.com/a.png" width="120">',
        '<img src="https://outside.invalid/a.png" width="120">',
        '<img src="https://github.com/a.png" alt="&#34; width=&#34;120">',
        "<img src=https://github.com/a.png alt=&#34;&#32;width&#61;&#34;120>",
        '<b title="`">text</b>',
        "![payload](https://outside.invalid/leak)",
        "![payload](data:image/png;base64,c2VudGluZWw=)",
        "![payload](https://github.com/image.png)",
        "@user",
        "**",
        "{body}",
        "<sub>\ntext</sub>\n",
      ];
      for (let index = 0; index < 2000; index++) {
        let source = "";
        for (let part = 0, count = 1 + next(20); part < count; part++) source += atoms[next(atoms.length)];
        const input = parse(source);
        if (/"language":"[^"]*html-fuzz-secret-fixture/.test(JSON.stringify(normalizeReport(input)))) {
          expect(() => renderReport(input)).toThrow("Report contains an unredacted string");
          continue;
        }
        const prepared = redactReportForRendering(input);
        expect(() => assertRedactedReport(prepared)).not.toThrow();
        expect(normalizeReport(normalizeReport(input))).toEqual(normalizeReport(input));
        const body = renderReport(input).body;
        expect(body).not.toContain("html-fuzz-secret-fixture");
        const walker = new Parser().parse(body).walker();
        let event;
        while ((event = walker.next())) {
          if (event.entering && event.node.type === "image") {
            expect(new URL(event.node.destination).protocol).toBe("https:");
            expect(new URL(event.node.destination).hostname).toBe("github.com");
          }
          if (event.entering && event.node.type === "link") {
            expect(new URL(event.node.destination).protocol).toBe("https:");
            expect(new URL(event.node.destination).hostname).toBe("github.com");
          }
          if (!event.entering || !["html_inline", "html_block"].includes(event.node.type)) continue;
          const literal = event.node.literal;
          for (const tag of literal.matchAll(/<[^>]*>/g)) {
            expect(tag[0], `seed ${seed}, case ${index}: ${JSON.stringify(source)}`).toMatch(
              /^(?:<img src="https:\/\/github\.com\/[^"<>]*" alt="[^"<>]*"(?: width="[1-9]\d{0,4}")?(?: height="[1-9]\d{0,4}")?(?: align="(?:left|right|center)")?>|<\/?sub>)$/
            );
          }
          expect(literal.replace(/<[^>]*>/g, ""), `seed ${seed}, case ${index}: ${JSON.stringify(source)}`).not.toContain("<");
        }
      }
    },
    20000
  );
});
