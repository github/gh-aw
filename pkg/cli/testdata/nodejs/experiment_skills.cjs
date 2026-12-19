const fs = require("node:fs");
const path = require("node:path");
const runtime = path.resolve(__dirname, "../../../../actions/setup/js");
const [, , root, experiments, conditions, spec, review, status] = process.argv;
const outputs = {};
global.core = {
  setOutput(key, value) {
    outputs[key] = value;
  },
  info() {},
  warning() {},
  exportVariable() {},
  summary: {
    addRaw() {
      return this;
    },
    async write() {},
  },
};
global.exec = {
  async exec(_command, args) {
    const installRoot = args[args.indexOf("--dir") + 1];
    const installDirectory = path.join(installRoot, "review");
    fs.mkdirSync(installDirectory, { recursive: true });
    fs.writeFileSync(path.join(installDirectory, "SKILL.md"), "Review the changes");
  },
};
Object.assign(process.env, {
  GH_AW_TMP_DIR: root,
  GITHUB_WORKSPACE: "",
  GH_AW_SKILL_DIR: ".github/skills",
  GH_AW_SKILL_INSTALL_INDEX: "1",
  GH_AW_FRONTMATTER_SKILLS: spec,
  GH_AW_SKILL_CONDITIONS: conditions,
  GH_AW_EXPERIMENT_SPEC: experiments,
  GH_AW_EXPERIMENT_STATE_DIR: path.join(root, "experiments"),
  GH_AW_EXPERIMENT_STATE_FILE: path.join(root, "experiments/state.jsonl"),
});

async function run() {
  // Break the picker's initial tie deterministically, leaving the compiled spec unchanged.
  const random = Math.random;
  Math.random = () => (review === "control" ? 0.1 : 0.9);
  await require(path.join(runtime, "pick_experiment.cjs")).main();
  Math.random = random;
  process.env.GH_AW_SKILL_ASSIGNMENTS = outputs.experiments;
  fs.writeFileSync(path.join(root, "aw_info.json"), JSON.stringify({ run_id: "42", engine_id: "copilot", skills: [spec] }));
  require(path.join(runtime, "resolve_skills.cjs")).main();
  if (outputs.skill_1 === "true") await require(path.join(runtime, "install_frontmatter_skills.cjs")).main();
  process.env.GH_AW_SKILL_DECISIONS = outputs.decisions;
  require(path.join(runtime, "skill_inventory.cjs")).main({
    stagedRoot: root,
    inventoryPath: path.join(root, "skill_inventory.json"),
    historyPath: path.join(root, "skill_install_history.json"),
  });
  const events = [{ type: "session.start", data: { sessionId: "review" } }];
  if (status === "loaded") events.push({ type: "skill.invoked", data: { name: "review" } });
  if (status !== "unknown") events.push({ type: "session.shutdown", data: {} });
  fs.writeFileSync(path.join(root, "agent-session.jsonl"), events.map(event => JSON.stringify(event)).join("\n"));
  require(path.join(runtime, "unified_session.cjs")).writeUnifiedSession({ rootDir: root });
}
run();
