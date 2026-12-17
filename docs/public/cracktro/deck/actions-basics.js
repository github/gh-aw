window.CracktroDeck.slide({
  id: "actions-basics",
  scope: true,
  build: ({ h, letters, resetIndex, sfx }) => {
    // GitHub Actions basics: an illustrative ci.yml beside the run it produces; → steps through trigger, workflow, jobs, steps and result
    resetIndex();
    // [indent, key, value, stages lit by this line, margin label]; stage 5 lights the names that make up the check names
    const GHA_YAML = [
      ["", "name", " CI", "2 5", "02 · workflow"],
      ["", "on", "", "1", "01 · trigger"],
      ["  ", "pull_request", "", "1"],
      ["", "jobs", "", "3"],
      ["  ", "lint", "", "3 5", "03 · jobs"],
      ["    ", "runs-on", " ubuntu-latest", "3"],
      ["    ", "steps", "", "4", "04 · steps"],
      ["      - ", "uses", " actions/checkout@v4", "4"],
      ["      - ", "run", " npm ci", "4"],
      ["      - ", "run", " npm run lint", "4"],
      ["  ", "test", "", "3 5"],
      ["    ", "runs-on", " ubuntu-latest", "3"],
      ["    ", "steps", "", "4"],
      ["      - ", "uses", " actions/checkout@v4", "4"],
      ["      - ", "run", " npm ci", "4"],
      ["      - ", "run", " npm test", "4"],
    ];
    const ghaCode = h(
      "div",
      { class: "gha-code", role: "img", "aria-label": "Illustrative .github/workflows/ci.yml: on pull_request, jobs lint and test run on ubuntu-latest; each checks out the code, runs npm ci, then npm run lint or npm test" },
      h("div", { class: "gha-tab" }, h("b", {}, ".github/workflows/ci.yml"), "· YAML"),
      h(
        "div",
        { class: "gha-lines", "aria-hidden": "true" },
        GHA_YAML.map(([ind, k, v, s, tag], i) =>
          h("div", { class: "gha-ln", "data-s": s }, h("i", {}, String(i + 1)), h("span", { class: "p" }, ind), h("span", { class: "k" }, k), h("span", { class: "p" }, ":"), v, tag ? h("em", {}, tag) : null)
        )
      )
    );
    const ghaJob = (name, last) =>
      h(
        "div",
        { class: "gha-box gha-job", "data-s": "3" },
        h("div", { class: "gha-jh" }, h("span", { class: "gha-n" }, "03 · job"), h("h3", {}, name), h("div", { class: "gha-runner" }, "runner: ubuntu-latest")),
        h(
          "ol",
          { class: "gha-steps", "data-s": "4", "aria-label": `${name} steps, in order` },
          ["checkout", "npm ci", last].map((s, i) => h("li", {}, h("span", { "aria-hidden": "true" }, String(i + 1)), s))
        )
      );
    const ghaDia = h(
      "div",
      { class: "gha-dia", role: "group", "aria-label": "The run this workflow produces" },
      h("div", { class: "gha-box gha-trig", "data-s": "1" }, h("span", { class: "gha-n" }, "01 · trigger"), h("b", {}, "⚡ pull_request"), h("span", {}, "opened or updated")),
      h("div", { class: "gha-arrow", "aria-hidden": "true" }, "↓"),
      h(
        "div",
        { class: "gha-box gha-run", "data-s": "2" },
        h("span", { class: "gha-n" }, "02 · workflow run · ", h("b", {}, "CI")),
        h("div", { class: "gha-jobs" }, ghaJob("lint", "npm run lint"), ghaJob("test", "npm test")),
        h("div", { class: "gha-par" }, "jobs run in parallel · steps run in order")
      ),
      h("div", { class: "gha-arrow", "aria-hidden": "true" }, "↓"),
      h(
        "div",
        { class: "gha-box gha-res", "data-s": "5" },
        h("span", { class: "gha-n" }, "05 · result"),
        h("span", { class: "gha-chk" }, "✓ CI / lint"),
        h("span", { class: "gha-chk" }, "✓ CI / test"),
        h("span", {}, "checks + logs on the PR")
      )
    );
    const ghaEl = h(
      "section",
      { class: "slide gha" },
      h("div", { class: "gha-head" }, h("div", { class: "kicker" }, "GITHUB ACTIONS · THE BASICS"), h("h2", {}, letters("GitHub Actions, in five steps"))),
      h("p", { class: "gha-sub" }, "A workflow is a YAML file: when it runs, which jobs, and their steps."),
      h("div", { class: "gha-example" }, "ILLUSTRATIVE · PULL REQUEST"),
      ghaCode,
      ghaDia,
      h("div", { class: "gha-foot" }, h("b", {}, "Where gh-aw fits"), h("span", {}, "gh-aw compiles a Markdown workflow, ", h("code", {}, "triage.md"), ", into Actions YAML like this: ", h("code", {}, "triage.lock.yml"), "."))
    );
    const ghaParts = [...ghaEl.querySelectorAll("[data-s]")];
    let ghaStage = 0;
    const ghaShow = s => {
      ghaStage = s;
      ghaEl.classList.toggle("focus", s > 0);
      for (const el of ghaParts) el.classList.toggle("hl", el.dataset.s.split(" ").includes(String(s)));
    };
    return {
      group: "platform",
      evidence: {
        kind: "yaml",
        title: "A real plain Actions workflow",
        file: ".github/workflows/agent-local-settings-security.yml",
        first: 6,
        lines: ["  pull_request:", "    types: [opened, synchronize, reopened, ready_for_review]", "  workflow_dispatch:", "", "permissions:", "  contents: read", "", "jobs:", "  check-agent-local-settings:", "    runs-on: ubuntu-latest"],
        mark: [6, 13, 15],
        note: "A plain GitHub Actions workflow in this repository: it triggers on pull requests, and its one job runs on an ubuntu-latest runner.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/.github/workflows/agent-local-settings-security.yml?plain=1#L6-L15",
      },
      id: "actions-basics",
      notes:
        "What: An illustrative ci.yml beside the run it produces; the repository and jobs are synthetic. Press → to walk the five parts: the pull_request trigger, the workflow, two jobs each on its own runner, their ordered steps, and the checks named workflow / job.\nWhy: A workflow is a YAML file in .github/workflows that names triggers and jobs. When an event matches, GitHub starts a run; jobs run in parallel by default, each on a fresh runner, and its steps run top to bottom. The pull request shows one check per job, with step logs one click away.\nWhen: Use this model when you open a failed check or need to find where automation is defined. gh-aw compiles its Markdown workflows into Actions workflow YAML, so its agent jobs run in this same system.",
      enter(dir) {
        ghaShow(dir < 0 ? 5 : 0);
      },
      steps: () => [ghaStage, 5],
      onNext() {
        if (ghaStage >= 5) return false;
        ghaShow(ghaStage + 1);
        sfx.pop(ghaStage * 2);
        return true;
      },
      onPrev() {
        if (ghaStage <= 0) return false;
        ghaShow(ghaStage - 1);
        return true;
      },
      el: ghaEl,
    };
  },
});
