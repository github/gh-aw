// @ts-check

/**
 * Shared Schema Validation Helpers
 *
 * Shared argument and schema validation for MCP servers, safe outputs, ledgers,
 * and JSON-schema consumers.
 */

const { buildAddLabelsObjectShape } = require("./add_labels_schema.cjs");

/**
 * Maximum allowed byte length for any single string-typed input parameter (SM-IS-01).
 * 10 KB = 10 * 1024 bytes.
 */
const MAX_STRING_INPUT_BYTES = 10 * 1024;

/**
 * Validate required fields in tool arguments
 * @param {Object} args - The arguments object to validate
 * @param {Object} inputSchema - The input schema containing required fields
 * @returns {string[]} Array of missing field names (empty if all required fields are present)
 */
function validateRequiredFields(args, inputSchema) {
  const requiredFields = inputSchema && Array.isArray(inputSchema.required) ? inputSchema.required : [];

  if (!requiredFields.length) {
    return [];
  }

  const missing = requiredFields.filter(f => {
    const value = args[f];
    return value === undefined || value === null || (typeof value === "string" && value.trim() === "");
  });

  return missing;
}

/**
 * Validate that no string-typed input parameter exceeds the maximum allowed byte length (SM-IS-01).
 * Implementations MUST enforce a maximum input string length of at least 10KB for each
 * string-typed input parameter. Inputs exceeding the configured maximum MUST be rejected with a
 * validation error before the tool script is invoked. Implementations MUST NOT silently truncate
 * oversized inputs.
 * When a field declares an explicit schema maxLength, that explicit character limit is enforced here;
 * otherwise the default SM-IS-01 10KB byte limit applies.
 *
 * Explicit maxLength constraints also apply to nested objects, array items, and schema
 * alternatives. The default byte limit applies only to top-level string parameters.
 *
 * @param {Object} args - The arguments object to validate
 * @param {Object} inputSchema - The input schema describing property types
 * @param {number} [maxBytes] - Maximum allowed bytes per string (defaults to MAX_STRING_INPUT_BYTES)
 * @returns {{ field: string, actualLength: number, limit: number, unit: "bytes" | "characters" }[]} Array of violations (empty if all within limit)
 */
function validateStringInputLengths(args, inputSchema, maxBytes) {
  const limit = typeof maxBytes === "number" ? maxBytes : MAX_STRING_INPUT_BYTES;
  const properties = inputSchema && inputSchema.properties ? inputSchema.properties : {};
  const violations = [];

  function visit(value, schema, field, applyDefaultLimit = false) {
    const nodeViolations = [];
    if (!schema || typeof schema !== "object") return nodeViolations;
    if (schema.type === "string") {
      if (typeof value === "string") {
        if (typeof schema.maxLength === "number") {
          const characterLength = Array.from(value).length;
          if (characterLength > schema.maxLength) {
            nodeViolations.push({ field, actualLength: characterLength, limit: schema.maxLength, unit: "characters" });
          }
        } else if (applyDefaultLimit) {
          const byteLength = Buffer.byteLength(value, "utf8");
          if (byteLength > limit) {
            nodeViolations.push({ field, actualLength: byteLength, limit, unit: "bytes" });
          }
        }
      }
    }
    if (isPlainObject(value) && isPlainObject(schema.properties)) {
      for (const [key, propertySchema] of Object.entries(schema.properties)) {
        if (Object.hasOwn(value, key)) nodeViolations.push(...visit(value[key], propertySchema, formatPath(field, key)));
      }
    }
    if (Array.isArray(value) && schema.items) {
      value.forEach((item, index) => nodeViolations.push(...visit(item, schema.items, formatPath(field, index))));
    }
    for (const alternatives of [schema.oneOf, schema.anyOf]) {
      if (!Array.isArray(alternatives)) continue;
      const applicable = alternatives.filter(alternative => !validateSchemaNode(value, alternative, field));
      const alternativeViolations = applicable.map(alternative => visit(value, alternative, field));
      // Shape and oneOf cardinality errors are handled by the schema validator.
      // A length failure matters only when every applicable alternative fails.
      if (alternativeViolations.length > 0 && alternativeViolations.every(errors => errors.length > 0)) {
        nodeViolations.push(...alternativeViolations.flat());
      }
    }
    return nodeViolations;
  }

  for (const [field, schema] of Object.entries(properties)) {
    violations.push(...visit(args[field], schema, field, true));
  }

  return violations;
}

/**
 * Build actionable E006 validation message for string length violations.
 *
 * @param {string} toolName - Tool name being validated
 * @param {{ field: string, actualLength: number, limit: number, unit: "bytes" | "characters" }[]} violations - Violations returned by validateStringInputLengths
 * @returns {string} E006 message
 */
function buildStringLengthValidationError(toolName, violations) {
  const details = violations.map(v => `'${v.field}' exceeds maximum length of ${v.limit} ${v.unit} (got ${v.actualLength} ${v.unit})`).join(", ");
  return `E006: Input string parameter(s) exceed maximum length for tool '${toolName}': ${details}`;
}

/**
 * Validate that string-typed arguments meet the schema's minLength constraints.
 * Trims values before comparing (matching downstream validator behavior).
 * Only checks top-level properties with `type === "string"` and an explicit `minLength`.
 * Absent or non-string values are skipped.
 *
 * @param {Object} args - The arguments object to validate
 * @param {Object} inputSchema - The input schema describing property types and constraints
 * @returns {{ field: string, minLength: number, actualLength: number }[]} Array of violations (empty if all OK)
 */
function validateStringMinLengths(args, inputSchema) {
  const properties = inputSchema && inputSchema.properties ? inputSchema.properties : {};
  const violations = [];

  for (const [field, schema] of Object.entries(properties)) {
    const allowsString = schema && (schema.type === "string" || (Array.isArray(schema.type) && schema.type.includes("string")));
    if (allowsString && typeof schema.minLength === "number") {
      const value = args[field];
      if (typeof value === "string") {
        const trimmedLength = value.trim().length;
        if (trimmedLength < schema.minLength) {
          violations.push({ field, minLength: schema.minLength, actualLength: trimmedLength });
        }
      }
    }
  }

  return violations;
}

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function schemaTypeMatches(value, expectedType) {
  switch (expectedType) {
    case "object":
      return isPlainObject(value);
    case "array":
      return Array.isArray(value);
    case "string":
      return typeof value === "string";
    case "number":
      return typeof value === "number" && Number.isFinite(value);
    case "integer":
      return typeof value === "number" && Number.isInteger(value);
    case "boolean":
      return typeof value === "boolean";
    case "null":
      return value === null;
    default:
      return true;
  }
}

function formatPath(basePath, key) {
  if (!basePath) {
    return key;
  }
  if (typeof key === "number") {
    return `${basePath}[${key}]`;
  }
  return `${basePath}.${key}`;
}

function validateSchemaNode(value, schema, path, options = {}) {
  if (!schema || typeof schema !== "object") {
    return null;
  }

  if (options.checkStringLengths && schema.type === "string" && typeof value === "string" && typeof schema.maxLength === "number" && Array.from(value).length > schema.maxLength) {
    return { path, message: `must not exceed ${schema.maxLength} characters` };
  }

  if (Array.isArray(schema.oneOf) && schema.oneOf.length > 0) {
    let successCount = 0;
    let lengthFailureCount = 0;
    /** @type {Array<{path: string, message: string, expected?: string, received?: string}>} */
    const errors = [];
    for (const subSchema of schema.oneOf) {
      const error = validateSchemaNode(value, subSchema, path, { ...options, skipRequiredAtRoot: false });
      if (!error) {
        if (!options.checkStringLengths && validateSchemaNode(value, subSchema, path, { ...options, skipRequiredAtRoot: false, checkStringLengths: true })) {
          lengthFailureCount += 1;
          continue;
        }
        successCount += 1;
        continue;
      }
      errors.push(error);
    }
    // Let the dedicated length validator retain E006 and precise field paths when
    // otherwise-applicable alternatives all fail their explicit length limits.
    if (successCount === 0 && lengthFailureCount > 0) {
      return null;
    }
    if (successCount !== 1) {
      if (errors.length > 0) {
        errors.sort((a, b) => (b.path || "").length - (a.path || "").length);
        return errors[0];
      }
      return { path, message: "must match exactly one schema option" };
    }
    return null;
  }

  if (Array.isArray(schema.anyOf) && schema.anyOf.length > 0) {
    /** @type {Array<{path: string, message: string, expected?: string, received?: string}>} */
    const errors = [];
    let matched = false;
    for (const subSchema of schema.anyOf) {
      const error = validateSchemaNode(value, subSchema, path, { ...options, skipRequiredAtRoot: false });
      if (!error) {
        matched = true;
        break;
      }
      errors.push(error);
    }
    if (!matched) {
      errors.sort((a, b) => (b.path || "").length - (a.path || "").length);
      return errors[0] || { path, message: "must match at least one schema option" };
    }
  }

  if (schema.type) {
    const allowedTypes = Array.isArray(schema.type) ? schema.type : [schema.type];
    const typeMatched = allowedTypes.some(type => schemaTypeMatches(value, type));
    if (!typeMatched) {
      return {
        path,
        message: `must be ${allowedTypes.length === 1 ? `a ${allowedTypes[0]}` : `one of: ${allowedTypes.join(", ")}`}`,
        expected: allowedTypes.join(" | "),
        received: options.includeReceived === false ? undefined : JSON.stringify(value),
      };
    }
  }

  if (Array.isArray(schema.enum) && schema.enum.length > 0) {
    const enumMatched = schema.enum.some(candidate => Object.is(candidate, value));
    if (!enumMatched) {
      return {
        path,
        message: `must be one of: ${schema.enum.join(", ")}`,
        expected: JSON.stringify(schema.enum),
        received: options.includeReceived === false ? undefined : JSON.stringify(value),
      };
    }
  }

  if (isPlainObject(value)) {
    if (!options.skipRequiredAtRoot || path !== "") {
      const required = Array.isArray(schema.required) ? schema.required : [];
      for (const field of required) {
        if (!Object.prototype.hasOwnProperty.call(value, field)) {
          return {
            path: formatPath(path, field),
            message: "is required",
          };
        }
      }
    }

    const properties = Object.create(null);
    if (isPlainObject(schema.properties)) {
      Object.assign(properties, schema.properties);
    }
    if (schema.additionalProperties === false) {
      for (const key of Object.keys(value)) {
        if (!Object.prototype.hasOwnProperty.call(properties, key)) {
          return {
            path: formatPath(path, key),
            message: "is not allowed by the schema",
          };
        }
      }
    }

    for (const [key, propertySchema] of Object.entries(properties)) {
      if (!Object.prototype.hasOwnProperty.call(value, key)) {
        continue;
      }
      const nestedError = validateSchemaNode(value[key], propertySchema, formatPath(path, key), options);
      if (nestedError) {
        return nestedError;
      }
    }
  }

  if (Array.isArray(value) && schema.items) {
    for (let i = 0; i < value.length; i++) {
      const nestedError = validateSchemaNode(value[i], schema.items, formatPath(path, i), options);
      if (nestedError) {
        return nestedError;
      }
    }
  }

  return null;
}

function validateArgumentsAgainstSchema(args, inputSchema) {
  return validateSchemaNode(args, inputSchema, "", { skipRequiredAtRoot: true });
}

function validateValueAgainstSchema(value, schema, options = {}) {
  return validateSchemaNode(value, schema, "", { ...options, skipRequiredAtRoot: false });
}

/**
 * Derive the add_labels object-shape guidance (required fields + example) from the tool's
 * actual configured labels item schema, falling back to the historical default
 * (name, rationale, confidence) only when the schema isn't available.
 * This keeps the error message in sync with workflows that configure a custom item-schema.
 * @param {unknown} inputSchema
 */
function describeAddLabelsObjectShape(inputSchema) {
  const DEFAULT_REQUIRED = ["name", "rationale", "confidence"];
  const DEFAULT_EXAMPLE = '{"name":"bug","rationale":"Why this label applies","confidence":"HIGH"}';
  /** @type {any} */
  const schema = inputSchema;
  const itemSchema = schema?.properties?.labels?.items;
  const shape = buildAddLabelsObjectShape(itemSchema);
  if (!shape) {
    return { required: DEFAULT_REQUIRED, fields: [], example: DEFAULT_EXAMPLE, configured: false };
  }
  return { ...shape, configured: true };
}

function formatSchemaValidationError(toolName, args, error, inputSchema) {
  if (toolName === "add_labels" && typeof error?.path === "string" && /^labels\[\d+\]$/.test(error.path) && Array.isArray(args?.labels)) {
    const index = Number(error.path.match(/^labels\[(\d+)\]$/)?.[1] || -1);
    const receivedLabel = index >= 0 ? args.labels[index] : undefined;
    if (typeof receivedLabel === "string") {
      const shape = describeAddLabelsObjectShape(inputSchema);
      const details = ["Invalid arguments for add_labels:", `  ${error.path} must be an object (string shorthand is not supported).`];
      if (shape.example) details.push(`  Expected: ${shape.example}`);
      if (shape.required.length > 0) {
        details.push(`  Required fields: ${shape.required.join(", ")}`);
      } else if (shape.configured) {
        details.push("  No required fields are declared by the configured item schema.");
        if (shape.fields.length > 0) details.push(`  Available fields: ${shape.fields.join(", ")}`);
      } else {
        details.push(`  Required fields: ${shape.required.join(", ")}`);
      }
      details.push(`  Received: ${JSON.stringify(receivedLabel)}`);
      return details.join("\n");
    }
  }

  const path = error?.path || "(root)";
  const details = [`Invalid arguments for ${toolName}:`, `  ${path} ${error?.message || "is invalid"}.`];
  if (error?.expected) {
    details.push(`  Expected: ${error.expected}`);
  }
  if (error?.received) {
    details.push(`  Received: ${error.received}`);
  }
  return details.join("\n");
}

module.exports = {
  validateRequiredFields,
  validateStringInputLengths,
  buildStringLengthValidationError,
  validateStringMinLengths,
  validateArgumentsAgainstSchema,
  validateValueAgainstSchema,
  formatSchemaValidationError,
  MAX_STRING_INPUT_BYTES,
};
