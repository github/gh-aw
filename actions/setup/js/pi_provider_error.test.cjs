import { afterEach, describe, expect, it, vi } from "vitest";

const { getProviderErrorDetails, sanitizeProviderErrorMessage } = await import("./pi_provider_error.cjs");

afterEach(() => {
  vi.unstubAllEnvs();
});

describe("Pi provider error helpers", () => {
  it("redacts configured provider secrets", () => {
    vi.stubEnv("PI_PROVIDER_TOKEN", "provider-secret-value");
    const message = sanitizeProviderErrorMessage("Authorization: provider-secret-value");
    expect(message).toContain("[REDACTED]");
    expect(message).not.toContain("provider-secret-value");
  });

  it.each(["", "prefix"])("redacts a stateless installation token after %j", prefix => {
    const token = "gh" + "s_123456_" + "aZ_-".repeat(38) + ".FOO_BAR." + "Q9_-".repeat(90);
    expect(sanitizeProviderErrorMessage(`Rejected ${prefix}${token} by server`)).toBe(`Rejected ${prefix}[REDACTED] by server`);
  });

  it("redacts the entire installation token when a configured secret overlaps a JWT segment", () => {
    const segment = "overlapping-segment";
    const token = `ghs_123456_header.${segment}.${"suffix_".repeat(50)}`;
    vi.stubEnv("PI_PROVIDER_KEY", segment);
    expect(sanitizeProviderErrorMessage(`Rejected ${token} by server`)).toBe("Rejected [REDACTED] by server");
  });

  it("redacts escaped configured secrets in structured provider errors", () => {
    const secret = 'provider"secret\\value';
    vi.stubEnv("PI_PROVIDER_KEY", secret);
    const message = sanitizeProviderErrorMessage({ detail: secret });
    expect(message).toBe('{"detail":"[REDACTED]"}');
  });

  it("preserves structured error delimiters when redacting bearer credentials", () => {
    const message = sanitizeProviderErrorMessage({ detail: "Bearer synthetic-credential" });
    expect(JSON.parse(message)).toEqual({ detail: "Bearer [REDACTED]" });
  });

  it("removes control characters and bounds long messages", () => {
    expect(sanitizeProviderErrorMessage("line one\nline two")).toBe("line one line two");
    expect(sanitizeProviderErrorMessage("x".repeat(2000))).toHaveLength(1001);
  });

  it("parses an HTTP status prefix when no response status is available", () => {
    expect(getProviderErrorDetails("429: rate limited", undefined)).toEqual({
      status: 429,
      message: "rate limited",
    });
  });
});
