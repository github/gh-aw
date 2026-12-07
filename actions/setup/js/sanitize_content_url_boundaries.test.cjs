import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { sanitizeContentCore, sanitizeUrlProtocols, sanitizeUrlDomains, clearRedactedDomains } = require("./sanitize_content_core.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");

beforeEach(() => {
  vi.stubGlobal("core", { info: vi.fn(), debug: vi.fn(), warning: vi.fn(), error: vi.fn() });
  vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com");
  vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", "allowed-only");
  vi.stubEnv("GITHUB_SERVER_URL", "");
  vi.stubEnv("GITHUB_API_URL", "");
});

afterEach(() => {
  clearRedactedDomains();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

const urls = [
  ...["data:image/png;base64,AAAA==", "javascript:alert(1)", "vbscript:msgbox(1)", "about:blank", "mailto:test@example.invalid", "tel:123456", "magnet:?xt=fixture", "DaTa%253Aimage/png;base64,AAAA==", "file:///image.png"].map(url => [
    url,
    "(redacted)",
  ]),
  ...["http://", "ftp://", "https://", "//", "\\\\", "www."].map(prefix => [`${prefix}outside.invalid/image.png`, prefix === "www." ? "(www[.]outside.invalid/redacted)" : "(outside.invalid/redacted)"]),
  ["https://[2001:db8::1]/image.png", "(2001db81/redacted)"],
  ["//[2001:db8::1]:8443/image.png?value=fixture#fragment", "(2001db81/redacted)"],
  ["https://[::ffff:192.0.2.1]:8443/image.png?value=fixture#fragment", "(ffffc000201/redacted)"],
  ["//[::ffff:192.0.2.1]?value=fixture", "(ffffc000201/redacted)"],
  ["\\\\[2001:db8::1]/image.png", "(2001db81/redacted)"],
  ["/\\[2001:db8::1]/image.png", "(2001db81/redacted)"],
];

const ipv6Hosts = [
  ["[2001:db8::1]", "(2001db81/redacted)"],
  ["[2001:0DB8:0:0:0:0:0:1]", "(2001db81/redacted)"],
  ["[::1]", "(1/redacted)"],
  ["[::ffff:192.0.2.1]", "(ffffc000201/redacted)"],
  ["[::ffff:c000:201]", "(ffffc000201/redacted)"],
  ["outside.invalid", "(outside.invalid/redacted)"],
];

const sanitizers = [
  ["core", text => sanitizeContentCore(text)],
  ["default", text => sanitizeContent(text)],
  ["selective mentions", text => sanitizeContent(text, { allowedAliases: ["synthetic"] })],
  ["deferred mentions", text => sanitizeContent(text, { deferMentions: true })],
];

it("filters many bare URLs without rescanning their prefixes", () => {
  for (const prefix of ["", "<img "]) {
    const input = prefix + "https://outside.invalid/x ".repeat(8000) + "![image](https://github.com@outside.invalid/x)";
    const expected = prefix + "(outside.invalid/redacted) ".repeat(8000) + "![image]((outside.invalid/redacted))";
    expect(sanitizeUrlDomains(input, ["github.com"])).toBe(expected);
  }
});

it("filters URLs in many unfinished Markdown destinations", () => {
  const input = "![image](https://outside.invalid/x ".repeat(8000);
  expect(sanitizeUrlDomains(input, ["github.com"])).toBe("![image]((outside.invalid/redacted) ".repeat(8000));
});

it("preserves GitHub content wildcard URLs without allowing lookalike domains", () => {
  const allowed = ["*.githubusercontent.com"];
  for (const host of ["raw.githubusercontent.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com", "media.githubusercontent.com", "other.githubusercontent.com"]) {
    const url = `https://${host}/file`;
    expect(sanitizeUrlDomains(url, allowed)).toBe(url);
  }
  expect(sanitizeUrlDomains("https://githubusercontent.com.outside.invalid/file", allowed)).toBe("(githubusercontent.com.outside.invalid/redacted)");
  expect(sanitizeUrlDomains("https://evilgithubusercontent.com/file", allowed)).toBe("(evilgithubusercontent.com/redacted)");
  expect(sanitizeUrlDomains("https://other.githubusercontent.com/file", ["raw.githubusercontent.com"])).toBe("(other.githubusercontent.com/redacted)");
});

it("allows GitHub content hosts from the GitHub.com runtime context", () => {
  vi.stubEnv("GITHUB_SERVER_URL", "https://github.com");
  expect(sanitizeContent("https://other.githubusercontent.com/file")).toBe("https://other.githubusercontent.com/file");
  expect(sanitizeContent("https://evilgithubusercontent.com/file")).toBe("(evilgithubusercontent.com/redacted)");
});

describe.each(["allowed-only", "allowed-or-code-region"])("URL tag boundaries under %s", policy => {
  describe.each(sanitizers)("%s sanitization", (_name, sanitize) => {
    it.each(urls)("keeps %s redaction inside the original image", (url, redacted) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const quote of ['"', "'", ""]) {
        for (const tail of [' text "onerror=alert(1)>', '\n\nSteps: run "and check\nonerror=alert(1)>']) {
          const tag = `<img src=${quote}${redacted}${quote}>`;
          const input = `<img src=${quote}${url}${quote} onload="alert(2)" style="display:none">`;
          const output = sanitize(input + tail);
          expect(output).toBe(tag + tail);
          expect(output.match(/<img\b[^>]*>/g)).toEqual([tag]);
          expect(sanitize(output)).toBe(output);
        }
      }
    });

    it("preserves allowed image URLs and layout attributes", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      const input = '<img src="https://github.com/image.png" width="12" height="8" alt="image">';
      expect(sanitize(input)).toBe(input);
    });

    it("retains the configured code-region URL policy", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      const input = "```text\ndata:image/png;base64,AAAA==\n```";
      expect(sanitize(input)).toBe(policy === "allowed-only" ? "```text\n(redacted)\n```" : input);
    });

    it.each(ipv6Hosts)("redacts the complete destination for %s in prose and Markdown", (host, redacted) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const suffix of ["", ":8443", "/attack?value=fixture#fragment", ":8443/attack?value=fixture#fragment", "?value=fixture", ":8443?value=fixture", ":/attack?value=fixture", "#fragment"]) {
          const url = `${prefix}${host}${suffix}`;
          expect(sanitize(`before ${url} after`)).toBe(`before ${redacted} after`);
          expect(sanitize(`[IPv6](${url}) after`)).toBe(`[IPv6](${redacted}) after`);
          expect(sanitize(`![IPv6](${url}) after`)).toBe(`![IPv6](${redacted}) after`);
        }
      }
    });

    it.each(ipv6Hosts)("applies the configured code-region policy to %s", (host, redacted) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        const url = `${prefix}${host}:8443/attack?value=fixture#fragment`;
        for (const wrap of [text => `\`${text}\``, text => `\`\`\`text\n${text}\n\`\`\``]) {
          expect(sanitize(wrap(url))).toBe(wrap(policy === "allowed-only" ? redacted : url));
        }
      }
    });

    it.each(ipv6Hosts)("filters %s in supported image attributes", (host, redacted) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const attribute of ["src", "alt"]) {
          for (const quote of ['"', "'"]) {
            const url = `${prefix}${host}:8443/image.png?value=fixture#fragment`;
            expect(sanitize(`<img ${attribute}=${quote}${url}${quote} width="12"> after`)).toBe(`<img ${attribute}=${quote}${redacted}${quote} width="12"> after`);
          }
        }
      }
    });

    it("preserves explicitly allowed IPv6 hosts and existing domain matching", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com,*.trusted.invalid,[2001:db8::1],[::ffff:192.0.2.1]");
      for (const host of ["[2001:db8::1]", "[::ffff:192.0.2.1]", "github.com", "docs.github.com", "docs.trusted.invalid"]) {
        for (const prefix of ["https://", "//"]) {
          const url = `${prefix}${host}:8443/image.png?value=fixture#fragment`;
          expect(sanitize(`before ${url} after`)).toBe(`before ${url} after`);
          expect(sanitize(`[IPv6](${url})`)).toBe(`[IPv6](${url})`);
          expect(sanitize(`<img src="${url}" alt="image">`)).toBe(`<img src="${url}" alt="image">`);
        }
      }
      expect(sanitize("https://[2001:db8::10]:8443/attack?value=fixture")).toBe("(2001db810/redacted)");
    });

    it("allows an IPv6 hostname supplied by the GitHub server URL", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GITHUB_SERVER_URL", "https://[2001:db8::1]");
      expect(sanitize("https://[2001:db8::1]:8443/repo")).toBe("https://[2001:db8::1]:8443/repo");
      expect(sanitize("https://[2001:db8::2]:8443/repo")).toBe("(2001db82/redacted)");
    });

    it.each([
      ["https://[::ffff:192.0.2.1]", "[::ffff:c000:201]"],
      ["https://[2001:0DB8:0:0:0:0:0:1]", "[2001:db8::1]"],
    ])("canonicalizes IPv6 hosts from GITHUB_SERVER_URL: %s", (serverUrl, host) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GITHUB_SERVER_URL", serverUrl);
      expect(sanitize(`${serverUrl}/repo`)).toBe(`${serverUrl}/repo`);
      for (const prefix of ["https://", "//"]) {
        const url = `${prefix}${host}/repo`;
        expect(sanitize(url)).toBe(url);
      }
    });

    it("does not consume adjacent Markdown links or text after an IPv6 destination", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "[::1]");
      expect(sanitize("[docs](https://[::1]),contact@example.invalid")).toBe("[docs](https://[::1]),contact(at)example.invalid");
      expect(sanitize("[a](//[::1]@x.invalid)[b](//github.com@outside.invalid/x)")).toBe("[a]((x.invalid/redacted))[b]((outside.invalid/redacted))");
      expect(sanitize("[a](https://[2001:db8::1]/a). [b](https://outside.invalid/x)")).toBe("[a]((2001db81/redacted)). [b]((outside.invalid/redacted))");
      expect(sanitize("[a](//[2001:db8::1]/a(b))[b](//outside.invalid/x)")).toBe("[a]((2001db81/redacted))[b]((outside.invalid/redacted))");
      expect(sanitize("https://[::1],https://github.com@outside.invalid/x")).toBe("https://[::1],(outside.invalid/redacted)");
      expect(sanitize("//[::1],//github.com@outside.invalid/x")).toBe("//[::1],(outside.invalid/redacted)");
      expect(sanitize("[docs](//[::1]),contact@example.invalid")).toBe("[docs](//[::1]),contact(at)example.invalid");
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com");
      for (const prefix of ["https://", "//"]) {
        expect(sanitize(`${prefix}github.com[label]`)).toBe(`${prefix}github.com[label]`);
        expect(sanitize(`${prefix}github.com[r]${prefix}github.com@outside.invalid/x`)).toBe(`${prefix}github.com[r](outside.invalid/redacted)`);
      }
    });

    it("filters userinfo after whitespace-separated URLs without hiding the next URL", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com,[::1]");
      for (const first of ["https://github.com", "//github.com", "https://[::1]", "//[::1]"]) {
        for (const separator of ["\n", "\t", "\r\n", "\n\t"]) {
          for (const prefix of ["https://", "//", "\\\\"]) {
            expect(sanitize(`${first}${separator}${prefix}github.com@outside.invalid/x`)).toBe(`${first}${separator.replace(/\r\n/g, "\n")}(outside.invalid/redacted)`);
          }
        }
      }
      expect(sanitize("![a][r]\n\nhttps://github.com\n\n[r]:\nhttps://github.com@outside.invalid/p.gif")).toBe("![a][r]\n\nhttps://github.com\n\n[r]:\n(outside.invalid/redacted)");
      expect(sanitize("https://github.com\n[r]:https://github.com@outside.invalid/x")).toBe("https://github.com\n[r]:(outside.invalid/redacted)");
      for (const prefix of ["https://", "//"]) {
        expect(sanitize(`${prefix}github.com!@outside.invalid/x`)).toBe("(outside.invalid/redacted)");
        expect(sanitize(`${prefix}github.com\tA@outside.invalid/x`)).toBe("(outside.invalid/redacted)");
        for (const separator of ["\t", "\r", "\n"]) {
          expect(sanitize(`${prefix}github.com[brackets]${separator}@outside.invalid/x`)).toBe("(outside.invalid/redacted)");
        }
      }
    });

    it("preserves Markdown images after a whitespace-separated authority", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const [host, filtered] of [
          ["github.com", `${prefix}github.com`],
          ["outside.invalid", "(outside.invalid/redacted)"],
          ["[2001:db8::1]", "(2001db81/redacted)"],
        ]) {
          for (const separator of ["\t", "\n", "\n\n", "\r\n\r\n"]) {
            for (const image of ["![Chart](https://github.com/chart(a).png)", "![Chart][reference]"]) {
              expect(sanitize(`${prefix}${host}${separator}${image}`)).toBe(`${filtered}${separator.replace(/\r\n/g, "\n")}${image}`);
            }
          }
        }
      }
    });

    it("does not mistake image-like userinfo for a whitespace-separated image", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const separator of ["", "\t", "\n", "\n\n"]) {
          const url = `${prefix}github.com${separator}![label]@outside.invalid/pixel?value=fixture`;
          expect(sanitize(url)).toBe("(outside.invalid/redacted)");
          expect(sanitize(`<img src="${url}">`)).toBe('<img src="(outside.invalid/redacted)">');
        }
      }
    });

    it("filters complete punctuation-containing userinfo before preserving structural boundaries", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const punctuation of [",", "(x)", "[label]", "'", '"', "`", "<", ">", "\\@", "\\)"]) {
          const url = `${prefix}github.com${punctuation}@%6futside.invalid/pixel?value=fixture`;
          const output = sanitize(`![Image](${url}) after`);
          expect(output).toBe("![Image]((outside.invalid/redacted)) after");
          expect(output).not.toContain("value=fixture");
        }
        for (const quote of ['"', "'"]) {
          expect(sanitize(`<img src=${quote}${prefix}github.com${quote}>contact@example.invalid`)).toBe(`<img src=${quote}${prefix}github.com${quote}>contact(at)example.invalid`);
        }
      }
    });

    it("does not authorize a hostname prefix before legal authority punctuation", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const host of ["github.com(foo).outside.invalid", "github.com,cdn.outside.invalid", "github.com`cdn.outside.invalid", "github.com'cdn.outside.invalid"]) {
          const url = `${prefix}${host}/pixel?value=fixture`;
          for (const wrap of [text => text, text => `<img src="${text}">`, text => `![Image](${text})`]) {
            const output = sanitize(wrap(url));
            expect(output).not.toContain(prefix);
            expect(output).not.toContain("value=fixture");
          }
        }
      }
    });

    it("filters subsequent unquoted image attributes independently", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        const input = `<img alt=${prefix}github.com/x src=${prefix}outside.invalid/pixel?value=fixture>`;
        expect(sanitize(input)).toBe(`<img alt=${prefix}github.com/x src=(outside.invalid/redacted)>`);
      }
    });

    it("strips userinfo before checking IPv6 hosts without exposing credentials", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        const url = `${prefix}github.com:fixture@[2001:db8::1]:8443/attack?value=fixture`;
        expect(sanitize(`before ${url} after`)).toBe("before (2001db81/redacted) after");
        vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "[2001:db8::1]");
        expect(sanitize(url)).toBe(`${prefix}[2001:db8::1]:8443/attack?value=fixture`);
        vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com");
      }
    });

    it("does not authorize an allowed IPv6 address used as userinfo", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "[2001:db8::1]");
      for (const prefix of ["https://", "//", "\\\\", "/\\"]) {
        for (const userinfo of ["[2001:db8::1]", "[2001:DB8::1]:443", "fixture@[2001:db8::1]", "[2001:db8::1]\tfixture", "[2001:db8::1]fixture[brackets]", "[2001:db8::1][a[b]]def", "[2001:db8::1]abc[def"]) {
          for (const suffix of ["", ":8443", "/attack?value=fixture", ":8443/attack?value=fixture"]) {
            const url = `${prefix}${userinfo}@outside.invalid${suffix}`;
            expect(sanitize(`before ${url} after`)).toBe("before (outside.invalid/redacted) after");
            expect(sanitize(`![IPv6](${url})`)).toBe("![IPv6]((outside.invalid/redacted))");
            expect(sanitize(`<img src="${url}">`)).toBe('<img src="(outside.invalid/redacted)">');
            expect(sanitize(`<img src=${url}>`)).toBe("<img src=(outside.invalid/redacted)>");
          }
        }
      }
    });

    it("checks IPv6 destinations after userinfo in pathless Markdown URLs", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "[2001:db8::1]");
      for (const prefix of ["https://", "//"]) {
        for (const [host, redacted] of [
          ["[2001:db8::2]", "(2001db82/redacted)"],
          ["%6futside.invalid", "(outside.invalid/redacted)"],
        ]) {
          for (const port of ["", ":8443"]) {
            expect(sanitize(`![IPv6](${prefix}[2001:db8::1]fixture@${host}${port})`)).toBe(`![IPv6](${redacted})`);
          }
        }
      }
      for (const prefix of ["https://", "//"]) {
        const redacted = prefix === "https://" ? "(redacted)" : "[redacted-url]";
        for (const port of ["", ":8443"]) {
          expect(sanitize(`![IPv6](${prefix}[2001:db8::1]fixture@[abcd]${port})`)).toBe(`![IPv6](${redacted})`);
        }
      }
    });

    it("normalizes parser-ignored whitespace inside IPv6 authorities", () => {
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_URLS", policy);
      for (const prefix of ["https://", "//"]) {
        for (const [host, normalizedHost] of [
          ["[2001:db8::\t1]", "[2001:db8::1]"],
          ["[2001:db8::&#9;1]", "[2001:db8::1]"],
          ["[2001:db8::\r\n1]", "[2001:db8::1]"],
          ["[2001:db8::1]:8\t443", "[2001:db8::1]:8443"],
        ]) {
          const input = `<img src="${prefix}${host}/pixel?value=fixture"> after`;
          expect(sanitize(input)).toBe('<img src="(2001db81/redacted)"> after');
          vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "[2001:db8::1]");
          expect(sanitize(input)).toBe(`<img src="${prefix}${normalizedHost}/pixel?value=fixture"> after`);
          vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com");
        }
      }
    });
  });
});

describe("URL matcher structural delimiters", () => {
  it("preserves the tag boundary in the reported minimal reproduction", () => {
    expect(sanitizeContentCore('<img src="data:image/png;base64,AAAA=="> text "onerror=alert(1)>')).toBe('<img src="(redacted)"> text "onerror=alert(1)>');
  });

  it.each(["javascript", "vbscript", "about"])("redacts %s when a quote or angle bracket immediately follows the scheme", scheme => {
    for (const delimiter of ['"', "'", "<", ">"]) {
      expect(sanitizeUrlProtocols(`${scheme}:${delimiter}payload${delimiter}`)).toBe(`(redacted)${delimiter}payload${delimiter}`);
    }
  });

  it("does not redact blocked-scheme prose when a space follows the colon", () => {
    expect(sanitizeUrlProtocols("about: blank")).toBe("about: blank");
  });

  it.each(urls)("does not consume delimiters after %s", (url, redacted) => {
    const filter = /^(?:https:|[/\\]|www\.)/.test(url) ? text => sanitizeUrlDomains(text, ["github.com"]) : sanitizeUrlProtocols;
    for (const delimiter of ['"', "'", ">", "<"]) {
      expect(filter(`${url}${delimiter}tail`)).toBe(`${redacted}${delimiter}tail`);
    }
  });

  it.each(urls)("does not consume an adjacent tag after %s", (url, redacted) => {
    expect(sanitizeContent(`<img src=${url}><b>next</b>`)).toBe(`<img src=${redacted}><b>next</b>`);
  });

  it("does not treat a backslash as escaping an HTML attribute quote", () => {
    expect(sanitizeUrlDomains('www.outside.invalid/path\\"tail', [])).toBe('(www[.]outside.invalid/redacted)"tail');
  });

  it("keeps a bare www attribute candidate inside its HTML tag", () => {
    const input = '<img src="safe" width=10 www.outside.invalid>text@outside.invalid/path';
    const expected = '<img src="safe" width=10 (www[.]outside.invalid/redacted)>text(at)outside.invalid/path';
    expect(sanitizeUrlDomains(input, ["github.com"])).toBe(expected);
    expect(sanitizeContent(input)).toBe(expected);
  });

  it.each([
    ['"www.github.com"@outside.invalid/path', '"(outside.invalid/redacted)'],
    ['command=www.github.com"@outside.invalid/path', "command=(outside.invalid/redacted)"],
  ])("validates the full www authority in prose: %s", (input, expected) => {
    expect(sanitizeUrlDomains(input, ["github.com"])).toBe(expected);
  });

  it.each([
    ['<img alt="www.github.com"@evil.example/x">', '<img alt="(evil.example/redacted)">'],
    ['<b www.github.com"@evil.invalid/x', "<b (evil.invalid/redacted)"],
    ['<b www.github.com"@-evil.invalid/x', "<b (evil.invalid/redacted)"],
    ["a <b www.github.com'@_evil.invalid/x", "a <b (evil.invalid/redacted)"],
  ])("validates the full www authority inside tag-like input: %s", (input, expected) => {
    expect(sanitizeUrlDomains(input, ["github.com"])).toBe(expected);
  });

  it("recovers from an unterminated HTML quote before filtering later prose", () => {
    const input = "<b don't\n www.outside.invalid/path>tail";
    expect(sanitizeUrlDomains(input, ["github.com"])).toBe("<b don't\n (www[.]outside.invalid/redacted)>tail");
  });

  it("bounds scanner state for an excessively long unterminated tag", () => {
    const prefix = `<b "${"x".repeat(4092)}`;
    expect(sanitizeUrlDomains(`${prefix} www.outside.invalid/path>tail`, ["github.com"])).toBe(`${prefix} (www[.]outside.invalid/redacted)>tail`);
  });

  it.each(["", " ", "\n"])("does not consume an image boundary when userinfo-like prose follows an attribute with %j spacing", spacing => {
    for (const [url, expected] of [
      ["www.github.com", "www.github.com"],
      ["www.outside.invalid", "(www[.]outside.invalid/redacted)"],
    ]) {
      const tail = '>text@outside.invalid/path "onerror=alert(1)>';
      expect(sanitizeContent(`<img src =${spacing}${url}${tail}`)).toBe(`<img src =${spacing}${expected}${tail.replace("@", "(at)")}`);
    }
  });
});
