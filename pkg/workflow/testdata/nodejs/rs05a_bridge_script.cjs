// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const scenario = JSON.parse(process.argv[1]);
const records = {
  info: [],
  warnings: [],
  errors: [],
  setFailed: [],
  setOutput: [],
  exportVariable: [],
  exec: [],
  permissionCalls: [],
  userCalls: [],
  pullCalls: [],
  thrown: "",
};

global.core = {
  info: message => records.info.push(String(message)),
  warning: message => records.warnings.push(String(message)),
  error: message => records.errors.push(String(message)),
  setFailed: message => records.setFailed.push(String(message)),
  setOutput: (name, value) => records.setOutput.push({ name: String(name), value: String(value) }),
  exportVariable: (name, value) => records.exportVariable.push({ name: String(name), value: String(value) }),
  startGroup: message => records.info.push(String(message)),
  endGroup: () => records.info.push("::endgroup::"),
  summary: {
    addRaw(message) {
      records.info.push(String(message));
      return this;
    },
    async write() {},
  },
};

global.exec = {
  async exec(command, args) {
    records.exec.push({
      command: String(command),
      args: Array.isArray(args) ? args.map(String) : [String(args)],
      argsIsArray: Array.isArray(args),
    });
    return 0;
  },
  async getExecOutput(command, args) {
    records.exec.push({
      command: String(command),
      args: Array.isArray(args) ? args.map(String) : [String(args)],
      argsIsArray: Array.isArray(args),
    });
    return { stdout: args.includes("HEAD^{commit}") ? "1111111111111111111111111111111111111111\n" : "true\n", stderr: "", exitCode: 0 };
  },
};

global.context = {
  eventName: "workflow_dispatch",
  actor: scenario.actor || "trusted-maintainer",
  sha: "abc123",
  repo: { owner: "test-owner", repo: "test-repo" },
  payload: {
    repository: { fork: scenario.repositoryFork },
    sender: {
      login: scenario.actor || "trusted-maintainer",
      type: scenario.senderType || "User",
    },
    inputs: {},
  },
};
if (scenario.awContextProvided) {
  global.context.payload.inputs.aw_context = scenario.awContextRaw;
}

global.github = {
  rest: {
    repos: {
      async getCollaboratorPermissionLevel(args) {
        records.permissionCalls.push({ owner: String(args.owner), repo: String(args.repo), username: String(args.username) });
        return { data: { permission: scenario.permission || "write" } };
      },
    },
    users: {
      async getByUsername(args) {
        records.userCalls.push({ username: String(args.username) });
        return { data: { login: String(args.username) } };
      },
    },
    pulls: {
      async get(args) {
        records.pullCalls.push({ owner: String(args.owner), repo: String(args.repo), pull_number: Number(args.pull_number) });
        return {
          data: {
            number: Number(args.pull_number),
            state: "open",
            commits: Number(scenario.commitCount || 1),
            head: {
              sha: "1111111111111111111111111111111111111111",
              ref: scenario.headRef || "feature-branch",
              repo: { full_name: scenario.headRepoFullName || "test-owner/test-repo", owner: { login: "test-owner" } },
            },
            base: {
              sha: "2222222222222222222222222222222222222222",
              ref: "main",
              repo: { full_name: scenario.baseRepoFullName || "test-owner/test-repo", owner: { login: "test-owner" } },
            },
          },
        };
      },
    },
  },
};

(async () => {
  try {
    await require("./checkout_pr_branch.cjs").main();
  } catch (error) {
    records.thrown = error instanceof Error ? error.message : String(error);
  } finally {
    process.stdout.write(JSON.stringify(records));
  }
})();
