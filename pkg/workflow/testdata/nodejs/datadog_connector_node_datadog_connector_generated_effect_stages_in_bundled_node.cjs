// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { readFileSync } = require("node:fs");
const { script, item, assets } = JSON.parse(readFileSync(0, "utf8"));
const realRequire = require;
const scopedRequire = name => {
  if (name === "./safe_output_helpers.cjs") return { isStagedMode: () => true };
  if (name === "./connector_effect_bindings.cjs")
    return {
      connectorEffectBindings: () => ({
        get env() {
          throw new Error("staging must not access credential bindings");
        },
        record() {
          throw new Error("staging must not record a mutation");
        },
      }),
    };
  return name.startsWith("./") ? realRequire(require("node:path").join(assets, name)) : realRequire(name);
};
const result = new Function("require", "item", "temporaryIdMap", script)(scopedRequire, item, {});
process.stdout.write(JSON.stringify(result));
