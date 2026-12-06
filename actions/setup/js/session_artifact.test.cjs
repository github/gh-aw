import { describe, expect, it } from "vitest";
import fs from "node:fs";
import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { gzipSync, gunzipSync } from "node:zlib";
import { serializeSessionArtifact, inspectSessionCheckpoint } from "./session_artifact.cjs";
import { createSessionValidator, validateSession } from "./scripts/validate_session.cjs";
import { createSessionLookups } from "./grader_session.cjs";
import { computeGraders } from "./trace_graders.cjs";
import { runCustomGraders } from "./custom_graders_runtime.cjs";
import { compactUnifiedSession } from "./compact_unified_session.cjs";

const vectors = JSON.parse(fs.readFileSync(new URL("../../../docs/public/schemas/session-checkpoint-vectors.json", import.meta.url), "utf8")).vectors;
const provenance = count => ({ component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: count });
const checkpoint = (digest, eventCount) => ({ type: "session.checkpoint", data: { algorithm: "sha256", digest, eventCount, version: 1 }, provenance: provenance(eventCount) });
const serialize = events => serializeSessionArtifact(events, [], { secretValues: [], checkpoint: true });
const header = JSON.parse(vectors.find(vector => vector.id === "header-only").prefix);
const events = [
  header,
  { type: "assistant.message", data: { content: "First" }, provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 } },
  { type: "assistant.message", data: { content: "雪 ☃ 😀" }, provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 1 } },
];
const split = content => content.trimEnd().split("\n");
const replaceCheckpoint = (content, update) => {
  const lines = split(content);
  const event = JSON.parse(lines.pop());
  update(event);
  return [...lines, JSON.stringify(event)].join("\n") + "\n";
};

describe("UAS artifact checkpoints", () => {
  it.each(vectors)("reproduces fixed $id bytes and digest", vector => {
    const bytes = Buffer.from(vector.prefix, "utf8");
    expect(bytes.length).toBe(vector.byteLength);
    expect(createHash("sha256").update(bytes).digest("hex")).toBe(vector.digest);
    const artifact = vector.prefix + JSON.stringify(checkpoint(vector.digest, vector.eventCount)) + "\n";
    expect(inspectSessionCheckpoint(Buffer.from(artifact))).toEqual({ status: "valid", checkpoint: checkpoint(vector.digest, vector.eventCount).data });
    if (process.platform === "linux" || process.platform === "darwin") {
      const [program, ...args] = process.platform === "darwin" ? ["shasum", "-a", "256"] : ["sha256sum"];
      const result = spawnSync(program, args, { input: bytes, encoding: "utf8" });
      expect(result.status).toBe(0);
      expect(result.stdout.split(" ")[0]).toBe(vector.digest);
      const pipeline = process.platform === "darwin" ? "sed '$d' | shasum -a 256" : "head -n -1 | sha256sum";
      const shell = spawnSync("bash", ["-o", "pipefail", "-c", pipeline], { input: artifact, encoding: "utf8" });
      expect(shell.status).toBe(0);
      expect(shell.stdout.split(" ")[0]).toBe(vector.digest);
    }
  });

  it("hashes the canonical session bytes after redaction", () => {
    const content = serialize(events);
    expect(serialize(events)).toBe(content);
    expect(validateSession(content)).toBe(4);
    expect(inspectSessionCheckpoint(content).status).toBe("valid");
    const prefix = serializeSessionArtifact(events, [], { secretValues: [] });
    expect(content.startsWith(prefix)).toBe(true);
    expect(JSON.parse(split(content).at(-1))).toEqual(checkpoint(createHash("sha256").update(prefix).digest("hex"), 3));
    const masked = serializeSessionArtifact(events, ["First"], { secretValues: [], checkpoint: true });
    expect(masked).not.toContain("First");
    expect(inspectSessionCheckpoint(masked).status).toBe("valid");
    const vector = vectors.find(item => item.id === "header-only");
    expect(serialize([header])).toBe(
      vector.prefix +
        `{"data":{"algorithm":"sha256","digest":"${vector.digest}","eventCount":1,"version":1},"provenance":{"component":"collector","index":1,"path":"usage/aw_session.jsonl","phase":"conclusion"},"type":"session.checkpoint"}\n`
    );
    expect(() => serialize([...events, checkpoint("0".repeat(64), 3)])).toThrow("Remove existing checkpoints");
  });

  it("uses RFC 8785 ordering and primitive spellings regardless of input key order", () => {
    const data = {
      "\uE000": "private-use",
      "😀": "supplementary",
      2: [3, 1, -0, 1e30, 1e-7, undefined],
      10: { z: "\n\u000F", a: "e\u0301", absent: undefined },
    };
    const event = { type: "vendor.extension", data };
    expect(serializeSessionArtifact([event], [], { secretValues: [] })).toBe('{"data":{"10":{"a":"e\u0301","z":"\\n\\u000f"},"2":[3,1,0,1e+30,1e-7,null],"😀":"supplementary","\uE000":"private-use"},"type":"vendor.extension"}\n');
    const reordered = { data: { ...data, 10: { a: data[10].a, z: data[10].z } }, type: event.type };
    expect(serialize([header, reordered])).toBe(serialize([header, event]));
  });

  it.each([
    [{ value: { nested: [Infinity] } }, "non-finite number"],
    [{ value: NaN }, "non-finite number"],
    [{ value: "\uD800" }, "unpaired Unicode surrogate"],
    [{ "\uDC00": "invalid key" }, "unpaired Unicode surrogate"],
  ])("rejects non-JCS input %# without publishing or silently substituting a value", (data, message) => {
    expect(() => serialize([header, { type: "vendor.extension", data }])).toThrow(message);
  });

  it("handles empty observations without inventing an event, while unified files still require a header", () => {
    expect(serializeSessionArtifact([], [], { secretValues: [] })).toBe("");
    expect(inspectSessionCheckpoint(serialize([]))).toEqual({ status: "valid", checkpoint: checkpoint(vectors[0].digest, 0).data });
    expect(() => validateSession(serialize([]))).toThrow();
    expect(inspectSessionCheckpoint(serialize([header])).status).toBe("valid");
  });

  it.each([
    [
      "modified",
      lines => {
        lines[1] = lines[1].replace("First", "Other");
      },
    ],
    [
      "removed",
      lines => {
        lines.splice(1, 1);
      },
    ],
    [
      "inserted",
      lines => {
        lines.splice(1, 0, lines[1]);
      },
    ],
    [
      "reordered",
      lines => {
        [lines[1], lines[2]] = [lines[2], lines[1]];
      },
    ],
    [
      "whitespace",
      lines => {
        lines[1] = " " + lines[1];
      },
    ],
    [
      "escaped unicode",
      lines => {
        lines[2] = lines[2].replace("雪", "\\u96ea");
      },
    ],
    [
      "removed delimiter",
      lines => {
        lines[1] += lines.splice(2, 1)[0];
      },
    ],
    [
      "blank delimiter",
      lines => {
        lines.splice(1, 0, "");
      },
    ],
  ])("rejects %s messages", (_name, mutate) => {
    const lines = split(serialize(events));
    mutate(lines);
    expect(inspectSessionCheckpoint(lines.join("\n") + "\n").status).toBe("invalid");
  });

  it("rejects newline conversions, truncated checkpoints, invalid UTF-8 and trailing content", () => {
    const content = serialize(events);
    for (const changed of [content.replace(/\n/g, "\r\n"), content.slice(0, -1), content.slice(0, -5), content + "\n", content + "{}\n", content + "garbage", content + split(content).at(-1) + "\n"]) {
      expect(inspectSessionCheckpoint(changed).status).toBe("invalid");
    }
    const invalidUtf8 = Buffer.from(content);
    invalidUtf8[invalidUtf8.indexOf(Buffer.from("雪"))] = 0xff;
    expect(inspectSessionCheckpoint(invalidUtf8).status).toBe("invalid");
  });

  it.each([
    event => {
      delete event.data.digest;
    },
    event => {
      event.data.digest = "A".repeat(64);
    },
    event => {
      event.data.digest = "0".repeat(63);
    },
    event => {
      event.data.digest = "0".repeat(64) + "\n";
    },
    event => {
      event.data.digest = "0".repeat(64);
    },
    event => {
      event.data.algorithm = "sha512";
    },
    event => {
      event.data.version = 2;
    },
    event => {
      event.data.eventCount = 2;
      event.provenance.index = 2;
    },
    event => {
      event.data.eventCount = -1;
    },
    event => {
      event.data.eventCount = 1.5;
    },
    event => {
      event.data.eventCount = "3";
    },
    event => {
      event.data.extra = true;
    },
    event => {
      event.timestamp = 0;
    },
    event => {
      event.provenance.component = "agent";
    },
    event => {
      event.provenance.index = 0;
    },
    event => {
      event.provenance.timestampMs = 0;
    },
    event => {
      event.data = null;
    },
  ])("rejects malformed checkpoints and incorrect counts %#", mutate => {
    const changed = replaceCheckpoint(serialize(events), mutate);
    expect(inspectSessionCheckpoint(changed).status).toBe("invalid");
    expect(() => validateSession(changed)).toThrow();
  });

  it("validates checkpoint payload schemas and final positioning without claiming JSON-array byte verification", () => {
    const validator = createSessionValidator("unified").event;
    const final = JSON.parse(split(serialize(events)).at(-1));
    expect(validator(final)).toBe(true);
    for (const invalid of [
      { ...final, timestamp: 0 },
      { ...final, data: { ...final.data, eventCount: -1 } },
      { ...final, data: { ...final.data, version: 2 } },
    ])
      expect(validator(invalid)).toBe(false);
    expect(() => validateSession(JSON.stringify([header, final, events[1]]), "unified", "json")).toThrow("Invalid final session checkpoint");
  });

  it("rejects duplicate checkpoint keys and ambiguous checkpoint types, including escaped names", () => {
    const content = serialize(events);
    const lines = split(content);
    const last = lines.at(-1);
    for (const changed of [
      last.replace('"type":"session.checkpoint"', '"type":"session.checkpoint","type":"session.checkpoint"'),
      last.replace('"version":1', '"version":1,"version":1'),
      last.replace('"version":1', '"version":1,"\\u0076ersion":1'),
      last.replace('"index":3', '"index":3,"index":3'),
    ])
      expect(inspectSessionCheckpoint([...lines.slice(0, -1), changed].join("\n") + "\n").status).toBe("invalid");
    for (const changed of [
      last.replace('"type":"session.checkpoint"', '"type":"session.checkpoint","type":"vendor.extension"'),
      last.replace('"type":"session.checkpoint"', '"type":"session.checkpoint","\\u0074ype":"vendor.extension"'),
      last.replace('"type":"session.checkpoint"', '"\\u0074ype":"vendor.extension","type":"session.checkpoint"'),
    ]) {
      const malformed = [...lines.slice(0, -1), changed].join("\n") + "\n";
      expect(inspectSessionCheckpoint(malformed).status).toBe("invalid");
      expect(() => validateSession(malformed)).toThrow();
    }
    const escaped = last.replace('"version":1', '"\\u0076ersion":1');
    expect(inspectSessionCheckpoint([...lines.slice(0, -1), escaped].join("\n") + "\n").status).toBe("valid");
  });

  it.each([
    ["eventCount", '"eventCount":1', '"eventCount":1.0000000000000001'],
    ["version", '"version":1', '"version":1.0000000000000001'],
    ["provenance.index", '"index":1', '"index":1.0000000000000001'],
  ])("rejects non-integer original numeric token for %s", (_field, original, changedToken) => {
    const oneEventArtifact = serialize([header]);
    const changed = oneEventArtifact.replace(original, changedToken);
    expect(changed).not.toBe(oneEventArtifact);
    expect(inspectSessionCheckpoint(changed).status).toBe("invalid");
    expect(() => validateSession(changed)).toThrow();
  });

  it("verifies uncompressed bytes after gzip round trips", () => {
    const bytes = Buffer.from(serialize(events));
    const restored = gunzipSync(gzipSync(bytes));
    expect(restored.equals(bytes)).toBe(true);
    expect(inspectSessionCheckpoint(restored).status).toBe("valid");
    expect(createHash("sha256").update(gzipSync(bytes)).digest("hex")).not.toBe(JSON.parse(split(bytes.toString()).at(-1)).data.digest);
  });

  it("keeps historical artifacts readable and distinguishes absent from invalid integrity", () => {
    const historical = fs.readFileSync(new URL("./fixtures/routing-analytics/run-39499464895/aw_session.jsonl", import.meta.url));
    expect(inspectSessionCheckpoint(historical)).toEqual({ status: "absent" });
    const legacyAgyCheckpoint =
      JSON.stringify({
        type: "session.checkpoint",
        data: { step_type: "checkpoint", step_index: 1 },
        provenance: { component: "agent", phase: "agent", path: "agent-stdio.log", index: 0 },
      }) + "\n";
    expect(inspectSessionCheckpoint(legacyAgyCheckpoint)).toEqual({ status: "absent" });
    const ambiguousLegacyCheckpoint = legacyAgyCheckpoint.replace('"type":"session.checkpoint"', '"type":"session.checkpoint","type":"session.checkpoint"');
    expect(inspectSessionCheckpoint(ambiguousLegacyCheckpoint).status).toBe("invalid");
    expect(validateSession(serializeSessionArtifact(events, [], { secretValues: [] }))).toBe(3);
    expect(inspectSessionCheckpoint(serialize(events)).status).toBe("valid");
    expect(
      inspectSessionCheckpoint(
        replaceCheckpoint(serialize(events), event => {
          event.data.version = 99;
        })
      ).status
    ).toBe("invalid");
  });

  it("migrates a legacy Agy checkpoint even when a valid collector footer is present", () => {
    const legacy = {
      type: "session.checkpoint",
      data: {},
      provenance: { component: "agent", phase: "agent", path: "agent-stdio.log", index: 0 },
    };
    const prefix = `${JSON.stringify(header)}\n${JSON.stringify(legacy)}\n`;
    const digest = createHash("sha256").update(prefix).digest("hex");
    const content = `${prefix}${JSON.stringify(checkpoint(digest, 2))}\n`;
    expect(inspectSessionCheckpoint(content)).toEqual({ status: "valid", checkpoint: checkpoint(digest, 2).data });
    expect(validateSession(content)).toBe(3);
    expect(serializeSessionArtifact([header, legacy], [], { secretValues: [], checkpoint: true })).toContain('"type":"agy.checkpoint"');
  });

  it("excludes checkpoints from built-in, custom and operational-value graders and compact metadata", () => {
    const published = split(serialize(events)).map(line => JSON.parse(line));
    const lookups = createSessionLookups(published);
    expect(lookups.eventsOfType("session.checkpoint")).toEqual([]);
    expect(computeGraders(published)).toEqual(computeGraders(events));
    const graders = [
      { id: "no-checkpoint", source: "inline", script: "return {value: session.filter(e => e.type === 'session.checkpoint').length};" },
      { id: "operational-value", source: "operational-value", script: "return [{id:'activity',value:session.length}];" },
    ];
    expect(runCustomGraders(published, graders).output).toEqual(runCustomGraders(events, graders).output);
    expect(compactUnifiedSession(published)).toEqual(compactUnifiedSession(events));
  });
});
