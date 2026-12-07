#!/usr/bin/env node

/**
 * Test for Schema Documentation Generator
 *
 * Validates that $ref resolution works correctly and that the generated
 * documentation includes properly resolved schema definitions.
 */

import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

// Paths
const SCHEMA_PATH = path.join(__dirname, "../pkg/parser/schemas/main_workflow_schema.json");
const OUTPUT_PATH = path.join(__dirname, "../docs/src/content/docs/reference/frontmatter-full.md");

// Read the schema
const schema = JSON.parse(fs.readFileSync(SCHEMA_PATH, "utf-8"));

/**
 * Test helper to check if output contains expected content
 */
function assertContains(content, expected, testName) {
  if (!content.includes(expected)) {
    console.error(`❌ FAIL: ${testName}`);
    console.error(`   Expected to find: "${expected}"`);
    return false;
  }
  console.log(`✓ PASS: ${testName}`);
  return true;
}

/**
 * Test helper to check if output does NOT contain unexpected content
 */
function assertNotContains(content, unexpected, testName) {
  if (content.includes(unexpected)) {
    console.error(`❌ FAIL: ${testName}`);
    console.error(`   Expected NOT to find: "${unexpected}"`);
    return false;
  }
  console.log(`✓ PASS: ${testName}`);
  return true;
}

// Run the schema doc generator
console.log("Running schema documentation generator...");
import("./generate-schema-docs.js");

// Wait a bit for the file to be written
await new Promise(resolve => setTimeout(resolve, 500));

// Read the generated output
const output = fs.readFileSync(OUTPUT_PATH, "utf-8");

// Test suite
let allPassed = true;

console.log("\nRunning tests...\n");

const lspOptions = output.match(/^  lsp:\n[\s\S]*?(?=^  # Playwright)/m)?.[0] ?? "";
allPassed &= assertContains(lspOptions, "    agent: false\n", "LSP shows the explicit native opt-out");
allPassed &= assertContains(lspOptions, "    pins:\n", "LSP includes trusted asset overrides");
allPassed &= assertContains(lspOptions, "    servers:\n      {}", "LSP server overrides are a mapping");
allPassed &= assertNotContains(output, "\nlsp:", "The authoring example omits legacy top-level LSP");
allPassed &= assertContains(output, "Run `gh aw fix` to migrate the legacy top-level `lsp` map", "LSP migration remains documented");

const runnerDescription = output.slice(output.indexOf("# Runner for supported framework jobs"), output.indexOf('runs-on-slim: "example-value"')).replace(/\n# ?/g, " ");
for (const exception of ["safe-outputs.threat-detection.runs-on", "evals.runs-on", "Custom graders", "drive-memory update jobs"]) {
  allPassed &= assertContains(runnerDescription, exception, `runs-on-slim documents ${exception}`);
}

// Test 1: Engine $ref resolution
allPassed &= assertContains(output, 'engine: "example-value"', "Engine $ref resolved - should show string option");

allPassed &= assertContains(output, 'id: "example-value"', "Engine $ref resolved - should show object variant with id field");

allPassed &= assertContains(output, "max-turns:", "Engine $ref resolved - should show max-turns field");

allPassed &= assertNotContains(output, "engine: null", "Engine $ref resolved - should NOT show null value");

// Test 2: Permissions $ref resolution
allPassed &= assertContains(output, 'permissions: "read-all"', "Permissions $ref resolved - should show string option");

allPassed &= assertContains(output, 'actions: "read"', "Permissions $ref resolved - should show object variant with actions field");

// Test 3: Defaults $ref resolution
allPassed &= assertContains(output, "defaults:", "Defaults $ref resolved - should be present in output");

// Test 4: Concurrency $ref resolution
allPassed &= assertContains(output, "concurrency:", "Concurrency $ref resolved - should be present in output");

// Test 5: MCP tool $ref resolution
allPassed &= assertContains(output, "mcp-servers:", "MCP servers section present");

// Test 6: Verify $defs/engine_config is properly resolved
const engineDefHasOneOf = schema.$defs.engine_config.oneOf !== undefined;
if (engineDefHasOneOf) {
  console.log("✓ PASS: Schema has $defs/engine_config with oneOf variants");
} else {
  console.error("❌ FAIL: Schema should have $defs/engine_config with oneOf variants");
  allPassed = false;
}

// Test 7: Verify yaml code block has wrap attribute
allPassed &= assertContains(output, "```yaml wrap", "YAML code block should have wrap attribute for line wrapping");

allPassed &= assertNotContains(output, "```yaml\n---\n# Workflow name", "YAML code block should NOT be plain ```yaml without wrap");

allPassed &= assertContains(output, "reserved operational-value", "Graders documentation should describe reserved operational-value JavaScript");

allPassed &= assertNotContains(output, "operational-value.run", "Graders documentation should not expose removed Bash syntax");

allPassed &= assertContains(output, 'cache-memory: [{"id":"default","key":"memory-default"},{"id":"session","key":"memory-session"}]', "Array variant examples should remain non-empty");
allPassed &= assertContains(output, "Array items: A GitHub MCP server toolset name", "Toolset array items should resolve their schema description");
allPassed &= assertNotContains(output, "A Linear MCP toolset name", "Removed native Linear toolsets should not be documented");

// Test 8: Verify that all $refs in schema can be resolved
// Defaults is nested within safe-output configuration, not a root schema property.
const allRefs = ["#/$defs/engine_config", "#/$defs/stdio_mcp_tool", "#/$defs/http_mcp_tool", "#/properties/permissions", "#/properties/concurrency"];

for (const ref of allRefs) {
  const path = ref.substring(2).split("/");
  let current = schema;
  let resolved = true;

  for (const segment of path) {
    if (current && typeof current === "object" && segment in current) {
      current = current[segment];
    } else {
      resolved = false;
      break;
    }
  }

  if (resolved && current) {
    console.log(`✓ PASS: Schema $ref ${ref} can be resolved`);
  } else {
    console.error(`❌ FAIL: Schema $ref ${ref} cannot be resolved`);
    allPassed = false;
  }
}

// Test 9: Verify that deprecated fields are excluded from output and schema
allPassed &= assertNotContains(output, "timeout_minutes:", "Deprecated field timeout_minutes should NOT be in output");

allPassed &= assertContains(output, "timeout-minutes:", "Non-deprecated field timeout-minutes should be in output");

// Verify the schema does NOT have the deprecated field (it was removed completely)
if (schema.properties && !schema.properties.timeout_minutes) {
  console.log("✓ PASS: Schema does not have timeout_minutes field (removed completely)");
} else {
  console.error("❌ FAIL: Schema should NOT have timeout_minutes field");
  allPassed = false;
}

// Test 10: Verify that dispatch-repository nested fields are expanded (not just '{}')
allPassed &= assertNotContains(output, "dispatch-repository:\n    {}", "dispatch-repository should NOT render as bare '{}'");

allPassed &= assertContains(output, "trigger-ci:", "dispatch-repository should show annotated example key 'trigger-ci'");

allPassed &= assertContains(output, "event_type:", "dispatch-repository example should include required 'event_type' field");

allPassed &= assertContains(output, "workflow:", "dispatch-repository example should include required 'workflow' field");

allPassed &= assertContains(output, "allowed_repositories:", "dispatch-repository example should include 'allowed_repositories' field");

// Test 11: Verify dynamic-key schema properties are expanded
allPassed &= assertContains(output, "run-install-scripts:", "Runtime example should include run-install-scripts");
allPassed &= assertContains(output, "report-failed-jobs:", "Safe outputs example should include report-failed-jobs");

// Test 12: Model routing descriptions explain values and link to the guide
allPassed &= assertContains(output, "\nmodel-routing: false\n", "The top-level model routing opt-out should use the schema's false constant");
const unwrappedOutput = output.replace(/\n\s*#\s*/g, " ");
allPassed &= assertContains(unwrappedOutput, "https://github.github.com/gh-aw/reference/model-routing/", "Model routing should link to its guide");
allPassed &= assertContains(unwrappedOutput, "cost prefers the cheapest model and effort that meet the mode's target", "Model routing goal should explain cost");
allPassed &= assertNotContains(unwrappedOutput, "cost-speed", "Model routing should not document removed cost-speed goal");
allPassed &= assertContains(unwrappedOutput, "auto lets the classifier recommend one of these profiles per task", "Model routing mode should explain auto");
allPassed &= assertContains(unwrappedOutput, "economy, balanced, and robust set increasing quality bars", "Model routing mode should explain the quality profiles");
allPassed &= assertContains(unwrappedOutput, "This is not a request policy; put patterns such as gpt-* in models.allowed or models.blocked", "Model routing shortlist should explain selection and request policy");
allPassed &= assertContains(unwrappedOutput, "GitHub Actions expressions are allowed only when neither models.allowed nor models.blocked is set", "Model routing shortlist should explain expression restrictions");

// Summary
console.log("\n" + "=".repeat(50));
if (allPassed) {
  console.log("✅ All tests passed!");
  process.exit(0);
} else {
  console.log("❌ Some tests failed!");
  process.exit(1);
}
