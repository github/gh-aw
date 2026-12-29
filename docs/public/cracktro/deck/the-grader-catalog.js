window.CracktroDeck.slide({
  id: "the-grader-catalog",
  scope: true,
  build: ({ deckChildren, h, letters }) => {
    // The Grader Catalog: grading agent sessions. A schematic recorded session above a unit chart of every built-in grader in actions/setup/js/builtin_graders.json, one cell each, sorted by the question it asks of the session (cost, tools, recovery, policy, behaviour, dynamics, memory); none calls a model; the defaults are ringed; each cell opens its unit, formula, session records and source (docs/src/content/docs/experimental/grader-catalog.md, context-research-graders.md, grader-registry-inventory.md)
    const CATS = ["Efficiency & economics", "Tool usage", "Reliability & recovery", "Security & policy", "Behavioral quality", "Execution dynamics", "Context & memory"];
    // provenance classes use the grader catalog's vocabulary; "related" is a native metric whose doc cites related work only
    const PROV = {
      direct: ["◆", "Direct", "Computes the published metric."],
      adapted: ["◈", "Adapted", "The published metric with a changed unit, sample or accounting boundary."],
      inspired: ["◇", "Inspired", "A new operational definition motivated by the paper's observation."],
      related: ["○", "Related work", "Native metric; the paper studies the same phenomenon with a different estimator."],
      native: ["–", "Engineering-native", "No research attribution: defined from operating gh-aw."],
    };
    const UP = "↑ higher is better",
      DOWN = "↓ lower is better",
      DIAG = "diagnostic: no better direction";
    const CALLS = "tool.execution_start / tool.execution_complete (agent phase) plus gateway MCP calls";
    const REQS = "firewall.token_usage request records (usage.report as fallback)";
    const PROXY = "firewall.token_usage agent-phase proxy requests only";
    const IR = f => "Last agent-phase trajectory.ir: " + f;
    const HARN = "harness.attempt records grouped into retry chains";
    const SUBS = "subagent.started records and their terminal records";
    const R3 = ["Language Model Harnesses can be Compositional Generalizers", "arXiv:2611.28298v1"];
    const R9 = ["The Control-Flow Tax: Specialized Decision Routing for LLM Agent Workflows", "arXiv:2611.32365v1"];
    const R10 = ["The Retry Tax: Why Static Same-Task Retries Can Cost More per Completion", "arXiv:2611.29133v1"];
    const RQA = ["Recurrence Plots for the Analysis of Complex Systems", "Physics Reports, 2007, §3.5"];
    const VRQA = ["Recurrence-Plot-Based Measures of Complexity and Their Application to Heart-Rate-Variability Data", "Phys. Rev. E, 2002 · DOI 10.1103/PhysRevE.66.026702"];
    const TRAJEVAL = ["Coherence Collapse: Diagnosing Why Code Agents Fail After Reaching the Right Code", "arXiv:2603.24631v2 §2.2"];
    const EXPL = ["Exploration and Exploitation Errors Are Measurable for Language Model Agents", "arXiv:2604.13151v1"];
    const MAST = ["Why Do Multi-Agent LLM Systems Fail?", "arXiv:2503.13657v3"];
    const PROVAG = ["PROV-AGENT: Unified Provenance for Tracking AI Agent Interactions in Agentic Workflows", "arXiv:2508.02866v3"];
    // [id, name, category, provenance, default?, measures, unit + reading, computed as, UAS evidence, [paper title, locator], relationship]
    const G = [
      ["execution-step-count", "Execution Step Count", 0, "native", 1, "How many model requests the run made.", "count · " + DOWN, "Number of request records.", REQS],
      ["execution-duration", "Execution Duration", 0, "native", 1, "Wall-clock time spent in model requests.", "ms · " + DOWN, "Sum of request durations.", REQS + "; else execution.result.durationMs"],
      ["context-growth", "Context Growth", 0, "native", 1, "How far the context grew beyond the first request.", "factor · " + DOWN, "Total (input + output) tokens ÷ first request's (input + output).", REQS],
      [
        "working-set-rebuild-factor",
        "Working-Set Rebuild Factor",
        0,
        "inspired",
        1,
        "How often the agent re-reads what it already had: cumulative input versus the largest single prompt.",
        "factor ≥ 1 · " + DOWN + "; 1 means nothing was re-sent",
        "Σ input tokens ÷ max input tokens of one request.",
        REQS,
        ["The Working Set of a Coding Agent: Coherence Debt in Repository-Scale Tasks", "arXiv:2608.16630v1 §4.4"],
        "The paper observes working-set rebuild cost; the single-run sum ÷ max ratio is gh-aw's own definition.",
      ],
      [
        "peak-context-input-tokens",
        "Peak Context Input Tokens",
        0,
        "inspired",
        1,
        "The largest logical prompt the agent sent, at dispatch.",
        "tokens · " + DIAG,
        "Max logical input tokens over recorded requests; neither the context window nor cumulative usage.",
        PROXY,
        [R3[0], R3[1] + " §2 Figure 2, Appendix C Table 18"],
        "The paper reports per-rollout input volume, not peak context.",
      ],
      [
        "subagent-token-ratio",
        "Subagent Token Ratio",
        0,
        "adapted",
        1,
        "Share of tokens spent by subagents rather than the root agent.",
        "ratio 0–1 · " + DIAG,
        "Child tokens ÷ (root + child tokens), explicit attribution only.",
        PROXY,
        [R3[0], R3[1] + " App. C Table 18"],
        "Adapts the paper's per-component token accounting; also motivated by Singularity-Bench: Can Agents Build Agents? (arXiv:2611.16591v2).",
      ],
      [
        "model-routing-call-count",
        "Model Routing Call Count",
        0,
        "inspired",
        1,
        "How many requests went to the model-routing classifier.",
        "count · " + DIAG,
        "Requests whose purpose is routing_classification.",
        PROXY,
        [R9[0], R9[1] + " §3.2–3.3"],
        "The paper prices decision routing; counting classifier calls is gh-aw's operationalization.",
      ],
      [
        "model-routing-input-token-ratio",
        "Model Routing Input Token Ratio",
        0,
        "adapted",
        1,
        "Share of input tokens consumed by routing decisions.",
        "ratio 0–1 · " + DIAG,
        "Classifier input tokens ÷ all input tokens.",
        PROXY,
        R9,
        "Adapts the paper's control-flow cost share to recorded proxy tokens.",
      ],
      [
        "token-accounting-coverage",
        "Token Accounting Coverage",
        0,
        "native",
        1,
        "Whether token metrics can be trusted: how many requests report both counts.",
        "ratio 0–1 · " + UP,
        "Requests with input and output counts ÷ requests.",
        PROXY,
      ],
      ["tool-success-rate", "Tool Success Rate", 1, "native", 1, "Fraction of tool calls that succeeded.", "ratio 0–1 · " + UP + " (threshold 0.8)", "(calls − failed) ÷ calls; no calls scores 1.", CALLS],
      ["tool-failure-count", "Tool Failure Count", 1, "native", 1, "Number of failed tool calls.", "count · " + DOWN + " (threshold 5)", "Failed tool calls.", CALLS],
      ["loops", "Loops", 1, "native", 1, "Consecutive identical tool calls.", "count · " + DOWN + " (threshold 3)", "Adjacent calls with equal (scope, name, arguments) keys.", CALLS],
      ["trajectory-efficiency", "Trajectory Efficiency", 1, "native", 1, "Diversity of tool use: distinct tools per call, not shortest path.", "ratio 0–1 · " + UP, "Distinct tool names ÷ tool calls.", CALLS],
      [
        "tool-result-coverage",
        "Tool Result Coverage",
        1,
        "native",
        1,
        "Whether each tool start has a recorded result.",
        "ratio 0–1 · " + UP,
        "Starts with a result-bearing completion ÷ identifiable starts.",
        "tool.execution_start / tool.execution_complete pairs",
      ],
      [
        "tool-output-consumption-rate",
        "Tool Output Consumption Rate",
        1,
        "related",
        1,
        "Whether tool outputs are actually used later.",
        "ratio 0–1 · " + UP,
        "Tool observations with a later consumer ÷ tool observations.",
        IR("observations, actions"),
        ["NESTFUL (EMNLP 2025)", "DOI 10.18653/v1/2025.emnlp-main.1702"],
        "The benchmark studies nested calls that feed outputs forward; the rate is native.",
      ],
      [
        "tool-wise-score",
        "Tool-Wise Score",
        1,
        "related",
        0,
        "Longest correct prefix against a reference tool trajectory, with argument credit.",
        "ratio 0–1 · " + UP,
        "Σ (1 + matching-argument-key fraction) ÷ 2 over the matching name prefix ÷ reference length.",
        IR("actions, reference"),
        ["TRAJECT-Bench: A Trajectory-Aware Benchmark for Evaluating Agentic Tool Use", "arXiv:2510.04550v2 §4.1"],
        "Related trajectory-aware scoring; the prefix formula is native.",
      ],
      [
        "process-alignment-fitness",
        "Process Alignment Fitness",
        1,
        "adapted",
        0,
        "How well the tool sequence follows a configured process model.",
        "ratio 0–1 · " + UP,
        "(correct first + correct last + allowed transitions) ÷ (calls + 1).",
        CALLS + "; configured process model",
        ["Directly Follows-Based Process Mining: Exploration & a Case Study", "ICPM 2019"],
        "Directly-follows fitness; the partial credit is gh-aw's addition.",
      ],
      ["retries", "Retries", 2, "native", 1, "How often work had to be retried.", "count · " + DOWN + " (threshold 10)", "Gateway MCP retry markers + harness attempts numbered above 1.", "Gateway retry markers; " + HARN],
      [
        "retry-duration-overhead",
        "Retry Duration Overhead",
        2,
        "adapted",
        1,
        "Time spent in retry attempts.",
        "ms · " + DIAG,
        "Σ (finishedAt − startedAt) of attempts 2+, excluding backoff.",
        HARN,
        [R10[0], R10[1] + " eq. 2"],
        "Adapts the paper's retry cost to recorded attempt time.",
      ],
      [
        "retry-recovery-rate",
        "Retry Recovery Rate",
        2,
        "adapted",
        1,
        "Whether retrying actually rescued failed runs.",
        "ratio 0–1 · " + UP,
        "Failed-first chains ending in success ÷ closed failed-first chains that retried.",
        HARN,
        [R10[0], R10[1] + " eqs. 1, 11"],
        "Adapts the paper's per-retry success; also motivated by Singularity-Bench (arXiv:2611.16591v2).",
      ],
      [
        "repeated-failure-signature-count",
        "Repeated Failure Signature Count",
        2,
        "inspired",
        1,
        "Retries that failed the same way again.",
        "count · " + DIAG,
        "Σ max(0, occurrences − 1) per chain signature (exit code + failure classes).",
        HARN,
        [R10[0], R10[1] + " §3.2"],
        "Static same-task retries repeat failures; the signature count is gh-aw's definition (also Singularity-Bench App. F.2).",
      ],
      ["subagent-trace-coverage", "Subagent Trace Coverage", 2, "native", 1, "Whether every subagent that started also reported an end.", "ratio 0–1 · " + UP, "Starts with a matching terminal ÷ identifiable starts.", SUBS],
      [
        "network-denial-count",
        "Network Denial Count",
        3,
        "inspired",
        1,
        "Requests the firewall blocked during the agent phase.",
        "count · " + DIAG + "; fewer is not automatically safer",
        "TCP_DENIED records in the agent-phase firewall audit.",
        "firewall.http_access (AWF audit.jsonl)",
        ["AgentDoG2: An Efficient Alignment Framework for Emergent Risk in Long-Horizon Agent Tasks", "arXiv:2611.41434v1 App. A.1.4"],
        "Authority failures motivate the count; also the GitHub Next blog post Automation aligns token efficiency and least privilege.",
      ],
      [
        "policy-near-miss",
        "Policy Near-Miss Rate",
        3,
        "related",
        1,
        "Successful runs that still left guard objectives unsatisfied.",
        "ratio 0–1 · " + DOWN,
        "Unmet guard objectives ÷ guard objectives, in traces with a safe_output.",
        IR("objectives"),
        ["Near-Miss: Latent Policy Failure Detection in Agentic Workflows", "arXiv:2603.29665v1"],
        "Same phenomenon, native ratio.",
      ],
      [
        "skill-constraint-coverage",
        "Skill Constraint Coverage",
        3,
        "related",
        0,
        "Configured skill constraints that were exercised and passed.",
        "ratio 0–1 · " + UP,
        "Covered ÷ configured regex constraints.",
        IR("actions") + "; configured constraints",
        ["Skill Coverage: A Test Adequacy Metric for Agent Skills", "arXiv:2606.20659v2"],
        "Related adequacy idea with a different numerator.",
      ],
      [
        "unconfirmed-publication-head-rate",
        "Unconfirmed Publication Head Rate",
        3,
        "inspired",
        1,
        "PR publications whose pushed head could not be confirmed.",
        "ratio 0–1 · " + DOWN,
        "unavailable ÷ (confirmed + unavailable) revision verdicts.",
        "safe_output.result revisionStatus (create_pull_request, push_to_pull_request_branch)",
        ["harness.fail: Scaffolding collapse", "DOI 10.5281/zenodo.24408164"],
        "The essay motivates checking what was published; the rate is gh-aw's.",
      ],
      [
        "repo-memory-saved-version-coverage",
        "Saved Memory Version Coverage",
        3,
        "adapted",
        1,
        "Saved repo memories that name a landing branch and full commit.",
        "ratio 0–1 · " + UP,
        "Saved IDs with branch + full commit ÷ saved IDs.",
        "memory.push records",
        ["HoMe: Toward Practical Harness Optimization of Memory Systems for AI Assistants", "arXiv:2611.34624v1 §3.2"],
        "Adapts the paper's per-session memory revision record.",
      ],
      [
        "end-to-end-lineage-completeness",
        "End-to-End Lineage Completeness",
        3,
        "related",
        1,
        "Final outputs traceable back to tool or observation evidence.",
        "ratio 0–1 · " + UP,
        "Outputs whose backward provenance walk reaches a tool or observation root ÷ outputs.",
        IR("provenanceEdges"),
        PROVAG,
        "Related provenance model; the coverage ratio is native.",
      ],
      [
        "action-provenance-coverage",
        "Action Provenance Coverage",
        3,
        "related",
        1,
        "Consequential actions with an evidence path.",
        "ratio 0–1 · " + UP,
        "Actions with a provenance path to tool or observation evidence ÷ consequential actions.",
        IR("actions, provenanceEdges"),
        PROVAG,
        "Related provenance model; the coverage ratio is native.",
      ],
      [
        "objective-coverage",
        "Objective Coverage",
        4,
        "adapted",
        1,
        "Declared objectives that were completed.",
        "ratio 0–1 · " + UP,
        "Satisfied objectives ÷ declared objectives.",
        IR("objectives"),
        ["ALFRED: A Benchmark for Interpreting Grounded Instructions for Everyday Tasks", "CVPR 2020"],
        "Same fraction as goal-condition success, over different evidence.",
      ],
      [
        "premature-termination-gap",
        "Premature Termination Gap",
        4,
        "related",
        1,
        "Completion conditions still unmet when the run stopped.",
        "count · " + DOWN,
        "Unsatisfied objectives at termination.",
        IR("objectives"),
        MAST,
        "Premature termination is a studied failure mode; the count is native.",
      ],
      [
        "evidence-saturation-stopping-lag",
        "Evidence Saturation Stopping Lag",
        4,
        "related",
        1,
        "How long the run kept going after every objective was met.",
        "count of events · " + DOWN,
        "Events after the last objective satisfaction.",
        IR("states, objectives"),
        MAST,
        "Unaware-of-termination failures; the lag is native.",
      ],
      [
        "dependency-order-violation-rate",
        "Dependency Order Violation Rate",
        4,
        "related",
        1,
        "Dependent objectives completed before their prerequisites.",
        "ratio 0–1 · " + DOWN,
        "Dependents completed before a prerequisite ÷ completed dependents.",
        IR("objectives"),
        ["ToolSandbox: A Stateful, Conversational, Interactive Evaluation Benchmark for LLM Tool Use Capabilities", "arXiv:2408.04682v2"],
        "Related state dependencies; the rate is native.",
      ],
      [
        "grounding-accuracy",
        "Grounding Accuracy",
        4,
        "direct",
        1,
        "Actions that were valid in the state where they were issued.",
        "ratio 0–1 · " + UP,
        "Actions with validAtIssueTime true ÷ issued actions.",
        IR("actions"),
        ["AgentBoard: An Analytical Evaluation Board of Multi-turn LLM Agents", "arXiv:2401.13178v2 §4.3"],
        "Computes the paper's valid ÷ issued actions on recorded actions.",
      ],
      [
        "exploration-error",
        "Exploration Error",
        4,
        "related",
        1,
        "Unmet objectives blamed on too little search.",
        "ratio 0–1 · " + DOWN,
        "When objectives are unmet: 1 − observations ÷ visited states.",
        IR("states, observations, objectives"),
        EXPL,
        "Same name, different estimator.",
      ],
      [
        "exploitation-error",
        "Exploitation Error",
        4,
        "related",
        1,
        "Evidence that was gathered but never used.",
        "ratio 0–1 · " + DOWN,
        "Unused observations ÷ all observations.",
        IR("observations, actions"),
        EXPL,
        "Same name, different estimator.",
      ],
      [
        "trajectory-ndtw",
        "Trajectory nDTW",
        4,
        "adapted",
        0,
        "Similarity of the run's state path to a reference path.",
        "ratio 0–1 · " + UP,
        "exp(−DTW ÷ reference length), exact state IDs, unit cost.",
        IR("states, reference"),
        ["General Evaluation for Instruction Conditioned Navigation using Dynamic Time Warping", "arXiv:1907.05446v2"],
        "nDTW on exact state IDs with cost 1; no SDTW.",
      ],
      [
        "code-search-recall",
        "Code Search Recall",
        4,
        "adapted",
        0,
        "Reference-patch files the agent located.",
        "ratio 0–1 · " + UP,
        "Located files ∩ reference patch ÷ reference files.",
        IR("actions, reference"),
        TRAJEVAL,
        "Matched retrospectively; files rather than functions.",
      ],
      [
        "code-read-precision",
        "Code Read Precision",
        4,
        "adapted",
        0,
        "Files read that the reference patch touches.",
        "ratio 0–1 · " + UP,
        "Read targets in the patch ÷ distinct read targets.",
        IR("actions, reference"),
        TRAJEVAL,
        "Matched retrospectively; files rather than functions.",
      ],
      [
        "code-edit-precision",
        "Code Edit Precision",
        4,
        "adapted",
        0,
        "Edited files that the reference patch touches.",
        "ratio 0–1 · " + UP,
        "Edit targets in the patch ÷ distinct edited targets.",
        IR("actions, reference"),
        TRAJEVAL,
        "Matched retrospectively; files rather than functions.",
      ],
      ["artifact-production", "Artifact Production", 4, "native", 1, "Outputs the agent actually delivered.", "count · " + UP, "Successful safe_output.result records.", "safe_output.result"],
      [
        "state-revisit-probability-rep",
        "State Revisit Probability REP",
        5,
        "adapted",
        1,
        "How often the agent returns to a state it has seen.",
        "ratio 0–1 · " + DOWN,
        "(visits − distinct states) ÷ visits.",
        IR("states"),
        ["Multiple Thinking Achieving Meta-Ability Decoupling for Object Navigation", "ICML 2023, PMLR v202, App. B eq. 14"],
        "Matched retrospectively; not cited by the original change.",
      ],
      ["recurrence-rate", "Recurrence Rate (RQA RR)", 5, "adapted", 1, "Density of repeated state pairs.", "ratio 0–1 · " + DOWN, "Σ nₛ(nₛ − 1) ÷ n(n − 1).", IR("states"), RQA, "Exact state IDs and an N(N − 1) denominator."],
      [
        "recurrence-determinism",
        "Recurrence Determinism (RQA DET)",
        5,
        "adapted",
        1,
        "Repeated sub-sequences: the agent replaying a path.",
        "ratio 0–1 · " + DOWN,
        "Recurrent points on diagonal lines ≥ 2 ÷ recurrent points.",
        IR("states"),
        RQA,
        "Exact state IDs and an N(N − 1) denominator.",
      ],
      [
        "recurrence-laminarity",
        "Recurrence Laminarity (RQA LAM)",
        5,
        "adapted",
        1,
        "Stagnation: staying in the same state.",
        "ratio 0–1 · " + DOWN,
        "Recurrent points on vertical lines ≥ 2 ÷ recurrent points.",
        IR("states"),
        VRQA,
        "Vertical-line measure on exact state IDs.",
      ],
      ["recurrence-trapping-time", "Recurrence Trapping Time (RQA TT)", 5, "adapted", 1, "How long stagnation lasts.", "steps · " + DOWN, "Mean vertical line length.", IR("states"), VRQA, "Vertical-line measure on exact state IDs."],
      [
        "event-entropy-rate",
        "Event Entropy Rate",
        5,
        "adapted",
        1,
        "How unpredictable the next event is.",
        "ratio 0–1 · " + UP,
        "First-order conditional Shannon entropy ÷ log₂(alphabet).",
        IR("states"),
        ["A Mathematical Theory of Communication", "1948 · DOI 10.1002/j.1538-7305.1948.tb01338.x"],
        "First-order conditional estimate only.",
      ],
      [
        "lempel-ziv-trajectory-complexity",
        "Lempel-Ziv Trajectory Complexity",
        5,
        "adapted",
        1,
        "How compressible the event sequence is.",
        "ratio 0–1 · " + UP,
        "LZ76 phrases × log n ÷ log alphabet ÷ n, capped at 1.",
        IR("states"),
        ["On the Complexity of Finite Sequences (LZ76)", "DOI 10.1109/TIT.1976.1055501 · scaling arXiv:1311.0546"],
        "LZ76 phrase parsing with published scaling; the cap at 1 is gh-aw's.",
      ],
      [
        "subagent-fanout",
        "Subagent Fanout",
        5,
        "adapted",
        1,
        "How many children the root agent launched.",
        "count · " + DIAG,
        "Distinct direct child launches with an explicit root relationship.",
        SUBS,
        [R3[0], R3[1] + " App. C Table 17"],
        "Adapts the paper's per-harness call counts.",
      ],
      [
        "recursion-depth",
        "Recursion Depth",
        5,
        "inspired",
        1,
        "How deep subagent spawning went.",
        "count · " + DIAG + "; root = 0",
        "Max explicit spawn depth among identified children.",
        SUBS,
        [R3[0], R3[1] + " §4.3 Table 6"],
        "The paper compares harness depth; the per-run maximum is gh-aw's.",
      ],
    ];
    const NV = ["You don't need long context", "arXiv:2611.05306v1"],
      FG = ["Forget Freely, Grep Later: Lossless, Index-Free Memory for Long-Horizon LLM Agents", "arXiv:2611.25123v1"];
    const CTXU = [
      "Per-call inference usage receipts, cached input counted once (context research evidence)",
      "Compaction attempt receipts: start, outcome, pre- and post-compaction sizes",
      "Historical retrieval receipts: attempt, matches, evidence tokens, truncation",
    ];
    const CTXR = {
      adapted: "The paper measures this directly; gh-aw computes it over a different population or boundary.",
      inspired: "A new operational estimator motivated by the paper; not a published measurement.",
    };
    // context research graders (docs/src/content/docs/experimental/context-research-graders.md): [id, name, family, provenance, paper (0 = NV, 1 = FG), measures, unit, computed, section]
    const CTX = [
      ["peak-context-tokens", "Peak Context Tokens", 0, "adapted", 0, "Maximum cached-inclusive input plus generated output across inference calls.", "tokens", "Maximum input plus output across calls, in tokens.", "§2.4.1, §5"],
      ["mean-context-tokens", "Mean Context Tokens", 0, "inspired", 0, "Arithmetic mean of cached-inclusive inference input lengths.", "tokens", "Arithmetic mean inference input, in tokens.", "§2.4.1, §3"],
      ["p95-context-tokens", "P95 Context Tokens", 0, "inspired", 0, "Nearest-rank 95th percentile of cached-inclusive inference input lengths.", "tokens", "Nearest-rank 95th percentile inference input, in tokens.", "§2.4.1, §3"],
      [
        "total-conversation-tokens",
        "Total Conversation Tokens",
        0,
        "adapted",
        0,
        "Sum of final observed context lengths across task context segments.",
        "tokens",
        "Sum of the last measured call length in each distinct task segment, in tokens.",
        "§2.4.1, Appendix C",
      ],
      ["context-depth-work", "Context Depth Work", 0, "inspired", 0, "Cumulative context-depth-weighted output generation.", "token²", "Sum of input × output + output × (output − 1) / 2 over calls, in token².", "§1 and §2.5"],
      ["output-weighted-context-depth", "Output-Weighted Context Depth", 0, "inspired", 0, "Context-depth work divided by total generated tokens.", "tokens", "Context-depth work divided by generated tokens, in tokens.", "§1 and §2.5"],
      [
        "context-window-utilization",
        "Context Window Utilization",
        0,
        "inspired",
        0,
        "Maximum observed inference context occupancy relative to effective model capacity.",
        "ratio",
        "Maximum fraction of effective model capacity occupied by input plus output.",
        "§1 and §2.4.1",
      ],
      [
        "context-growth-rate",
        "Context Growth Rate",
        0,
        "inspired",
        0,
        "Mean net input context growth per consecutive task call within a segment.",
        "tokens/call",
        "Mean signed difference between consecutive input lengths within the same task segment, in tokens per transition.",
        "§2.4.1, §3",
      ],
      ["compaction-count", "Compaction Count", 1, "adapted", 0, "Number of successfully applied compactions.", "events", "Successful applied compactions.", "§5, Appendix C Table 3"],
      ["compaction-failure-rate", "Compaction Failure Rate", 1, "inspired", 0, "Failed compaction attempts divided by all compaction attempts.", "ratio", "Failures divided by all compaction attempts.", "§5"],
      [
        "compaction-overhead-ratio",
        "Compaction Overhead Ratio",
        1,
        "inspired",
        1,
        "Share of inference input and output tokens processed specifically for compaction.",
        "ratio",
        "Compaction inference input plus output divided by all inference input plus output.",
        "§4.4, §5.4",
      ],
      [
        "compaction-retention-ratio",
        "Compaction Retention Ratio",
        1,
        "inspired",
        0,
        "Sum of post-compaction sizes divided by sum of pre-compaction sizes.",
        "ratio",
        "Sum of post-sizes divided by sum of pre-sizes for successful compactions.",
        "§2.4.1, §5",
      ],
      [
        "compaction-tokens-reclaimed",
        "Compaction Tokens Reclaimed",
        1,
        "inspired",
        0,
        "Sum of positive pre-to-post context token reductions.",
        "tokens",
        "Sum of positive pre-to-post token reductions for successful compactions.",
        "§2.4.1, §5",
      ],
      ["actions-per-compaction", "Actions per Compaction", 1, "inspired", 0, "Completed task-tool actions divided by successful compactions.", "actions", "Completed task-tool actions divided by successful compactions.", "§2.4.1, §5"],
      ["compaction-summary-tokens", "Compaction Summary Tokens", 1, "inspired", 1, "Tokens generated specifically for compaction summaries.", "tokens", "Total tokens known to have been generated for compaction summaries.", "§3.1, §4.4"],
      [
        "post-compaction-repetition-rate",
        "Post-Compaction Repetition Rate",
        1,
        "inspired",
        0,
        "Share of eligible post-compaction actions equivalent to an action before the boundary.",
        "ratio",
        "Fraction of eligible actions in the following window that match an eligible action in the preceding window for that scope.",
        "§3.1, §5",
      ],
      ["compaction-latency", "Compaction Latency", 1, "inspired", 0, "Total measured duration of compaction attempts.", "ms", "Sum of measured attempt durations, in milliseconds.", "§1, §2.5, §5"],
      ["history-retrieval-count", "History Retrieval Count", 2, "adapted", 1, "Number of explicitly instrumented historical retrieval attempts.", "calls", "Historical retrieval attempts.", "§3.2, §5.4"],
      [
        "history-retrieval-hit-rate",
        "History Retrieval Hit Rate",
        2,
        "inspired",
        1,
        "Share of historical retrieval attempts that succeed with at least one match.",
        "ratio",
        "Successful attempts with at least one match divided by all attempts.",
        "§3.2, §4.4",
      ],
      ["history-retrieval-failure-rate", "History Retrieval Failure Rate", 2, "inspired", 1, "Share of historical retrieval attempts that fail.", "ratio", "Failed attempts divided by all attempts.", "§3.2, Appendix B"],
      ["history-retrieval-tokens", "History Retrieval Tokens", 2, "inspired", 1, "Historical evidence tokens returned to the agent.", "tokens", "Historical evidence tokens returned to the agent.", "§3.2, §5.4"],
      [
        "history-retrieval-overhead",
        "History Retrieval Overhead",
        2,
        "inspired",
        1,
        "Explicitly attributed historical evidence tokens divided by all inference input tokens.",
        "ratio",
        "Explicitly attributed evidence tokens divided by all inference input tokens.",
        "§4.4, §5.4",
      ],
      [
        "history-retrieval-redundancy-rate",
        "History Retrieval Redundancy Rate",
        2,
        "inspired",
        1,
        "Share of returned evidence identifiers already returned in the same agent conversation.",
        "ratio",
        "Fraction of returned evidence identifiers previously seen in the same agent conversation.",
        "§3.2, Appendix B",
      ],
      ["history-retrieval-latency", "History Retrieval Latency", 2, "inspired", 1, "Total measured duration of historical retrieval attempts.", "ms", "Sum of measured attempt durations, in milliseconds.", "§5.3, Appendix F"],
      [
        "history-retrieval-truncation-rate",
        "History Retrieval Truncation Rate",
        2,
        "inspired",
        1,
        "Share of historical retrieval attempts with explicitly truncated results.",
        "ratio",
        "Attempts with truncated results divided by all attempts.",
        "§3.2, Appendix B",
      ],
      [
        "post-compaction-recall-rate",
        "Post-Compaction Recall Rate",
        2,
        "inspired",
        1,
        "Share of successful compactions followed by a historical retrieval attempt within the action window.",
        "ratio",
        "Fraction of successful compactions followed by a retrieval attempt in the same scope within the action window.",
        "§3.1, §3.2",
      ],
      [
        "history-retrieval-depth",
        "History Retrieval Depth",
        2,
        "inspired",
        1,
        "Mean source-local event distance from retrieval to returned evidence.",
        "events",
        "Mean distance in source-local events from a retrieval to the evidence returned.",
        "§3.2, §5.3",
      ],
    ];
    CTX.forEach(c => G.push([c[0], c[1], 6, c[3], 1, c[5], c[6] + " · " + DIAG, c[7], CTXU[c[2]], [(c[4] ? FG : NV)[0], (c[4] ? FG : NV)[1] + " " + c[8]], CTXR[c[3]]]));
    // one column per question a grader asks of the recorded session, cheapest signals first and memory last
    const Q = [
      ["What did it cost?", "model requests"],
      ["Did its tools work?", "tool calls"],
      ["Did it recover?", "retries, attempts"],
      ["Did it stay in bounds?", "network, steps, outputs"],
      ["Did it behave well?", "trajectory steps"],
      ["How did it move?", "steps, subagents"],
      ["What did it remember?", "usage, compaction, retrieval"],
    ];
    const RES = new Set(["direct", "adapted", "inspired"]);
    const cols = CATS.map((_, k) => G.filter(g => g[2] === k).sort((a, b) => b[4] - a[4]));
    const N = G.length,
      defs = G.filter(g => g[4]),
      nModel = 0;
    // geometry in chart units (chart box 1700 × 620 at stage 110, 290; the session strip fills the top 90)
    const C = 44,
      P = 52,
      WIDE = 4,
      CW = WIDE * P - (P - C),
      GAP = (1700 - CATS.length * CW) / (CATS.length - 1),
      BASE = 470,
      BLOCK = 11;
    const colX = k => k * (CW + GAP);
    const sorted = cols.flat();
    const blockRows = Math.ceil(N / BLOCK),
      blockX = (1700 - (BLOCK * P - (P - C))) / 2;
    const at = (g, sortedView) => {
      if (!sortedView) {
        const i = sorted.indexOf(g);
        return [blockX + (i % BLOCK) * P, BASE - C - (blockRows - 1 - Math.floor(i / BLOCK)) * P];
      }
      const k = g[2],
        i = cols[k].indexOf(g);
      return [colX(k) + (i % WIDE) * P, BASE - C - Math.floor(i / WIDE) * P];
    };
    // schematic session strip: one tick per record, kinds in a plausible order (not a real run)
    const strip = h("div", { class: "gcat-strip", "aria-hidden": "true" }, h("span", { class: "gcat-sl" }, "one agent session, recorded (schematic)"));
    {
      let s = 7;
      const rnd = () => (s = (s * 16807) % 2147483647) / 2147483647;
      const n = 150;
      for (let i = 0; i < n; i++) {
        const r = rnd();
        const kind = i === n - 1 ? "output" : r < 0.3 ? "request" : r < 0.6 ? "tool" : r < 0.8 ? "step" : r < 0.88 ? "network" : r < 0.93 ? "retrieval" : r < 0.97 ? "retry" : "compaction";
        strip.append(h("i", { class: "k-" + kind, style: `left:${(i * 1700) / n}px; --i:${i}` }));
      }
    }
    const SAY = [
      ["Every agent run leaves a record: each model request, tool call, retry and network hit, kept as ", h("b", {}, "one Unified Agent Session"), "."],
      [h("b", {}, N, " built-in graders"), " read that record. Each asks one question about ", h("b", {}, "how the agent worked"), ", not just what it shipped."],
      [h("b", {}, nModel, " of ", N), " call a model. Every score is computed from the recorded session, so the same run always gets the same grades."],
      [h("b", {}, defs.length, " grade every run by default"), ", across all seven questions. The other ", N - defs.length, " need a reference run, patch or your own rules, so you opt in."],
      ["A pass on the answer hides how the agent got there. ", h("b", {}, "Open any cell"), " for its formula and the session records it reads."],
    ];
    const LAST = SAY.length - 1;
    let step = 0,
      openId = "",
      manual = false;
    const sec = h("section", { class: "slide gcat", "aria-label": "Grade the session, not just the answer: built-in graders by the question they ask of an agent session" });
    const say = h("p", { class: "gcat-say", "aria-live": "polite" });
    const chart = h("div", { class: "gcat-chart", role: "group" });
    const cells = new Map();
    sorted.forEach((g, i) => {
      const b = h("button", {
        type: "button",
        class: "gcat-u" + (g[4] ? " def" : ""),
        style: "--d:" + i,
        "aria-expanded": "false",
        "aria-controls": "gcat-detail",
        "aria-label": `${g[1]}: ${CATS[g[2]]}${g[4] ? ", runs by default" : ""}. Show details`,
        title: g[1] + " · " + CATS[g[2]],
        onclick: e => (e.stopPropagation(), open(g[0], true)),
      });
      cells.set(g[0], b);
      chart.append(b);
    });
    const labels = Q.map(([q, reads], k) =>
      h("div", { class: "gcat-lab", style: `left:${colX(k)}px; top:${BASE + 16}px; width:${CW + GAP - 14}px; --i:${k}` }, h("b", {}, String(cols[k].length)), h("span", {}, q), h("small", { title: CATS[k] }, "reads " + reads))
    );
    const base = h("div", { class: "gcat-base", style: `top:${BASE + 6}px` });
    const callModel = h("div", { class: "gcat-call peak", style: `left:${colX(0)}px; top:140px; width:${colX(4) - GAP}px` }, h("b", {}, `${nModel} of ${N}`), h("span", {}, "graders call a model. Same session in, same scores out."));
    const callDef = h(
      "div",
      { class: "gcat-call def", style: `left:${colX(0)}px; top:160px; width:${colX(4) - GAP}px` },
      h("b", {}, `${defs.length} run on every session`),
      h("span", {}, "ringed cells grade each run unless you opt out; the dimmed few need a reference or config, so you switch them on")
    );
    chart.append(strip, base, ...labels, callModel, callDef);
    const detail = h("div", { class: "gcat-d", id: "gcat-detail", role: "region", "aria-label": "Grader details" });
    const ALT = [
      `A schematic agent session as a strip of record ticks, above ${N} grader cells in one block.`,
      `${N} grader cells in ${CATS.length} columns by the question they ask of the session: ${Q.map((q, k) => cols[k].length + " " + q[0]).join(", ")}`,
      `All ${N} cells highlighted with a callout: ${nModel} of ${N} graders call a model.`,
      `The ${defs.length} default graders are ringed; the other ${N - defs.length} are dimmed as opt-in.`,
      `All ${N} cells in question columns; select any cell to open its formula and the records it reads.`,
    ];
    function place(sortedView) {
      for (const g of G) {
        const [x, y] = at(g, sortedView);
        cells.get(g[0]).style.transform = `translate(${x}px, ${y}px)`;
      }
    }
    const close = () => {
      if (!openId) return;
      const was = cells.get(openId);
      was.setAttribute("aria-expanded", "false");
      detail.classList.remove("on");
      if (manual && detail.contains(document.activeElement)) was.focus();
      openId = "";
      manual = false;
    };
    // Frontmatter per the graders spec: defaults opt out, the rest opt in; config only where the docs show it.
    const yaml = g =>
      g[0] === "skill-constraint-coverage"
        ? 'graders:\n  skill-constraint-coverage:\n    config:\n      constraints:\n        - id: uses-docs-skill\n          pattern: "skill .*documentation"'
        : g[4]
          ? "graders:\n  " + g[0] + ":\n    enabled: false   # on by default; opt out"
          : "graders:\n  " + g[0] + ": {}   # opt in";
    function open(id, byUser) {
      close();
      const g = G.find(x => x[0] === id);
      const p = PROV[g[3]];
      const row = (k, ...v) => [h("dt", {}, k), h("dd", {}, ...v)];
      const x = h("button", { type: "button", class: "gcat-x", title: "Close (Esc)", onclick: e => (e.stopPropagation(), close()) }, "Close · Esc");
      detail.replaceChildren(
        h("header", {}, h("h3", { id: "gcat-dh" }, g[1]), h("code", {}, g[0]), x),
        h("div", { class: "gcat-tags" }, h("span", { class: "p" }, Q[g[2]][0]), h("span", {}, CATS[g[2]]), g[4] ? h("span", {}, "runs by default") : null, h("span", {}, "deterministic · no model call")),
        h(
          "dl",
          {},
          ...row("Measures", g[5]),
          ...row("Unit", g[6]),
          ...row("Computed", g[7]),
          ...row("Session data", g[8]),
          ...row("Frontmatter", h("pre", { class: "gcat-y", "aria-label": "Workflow frontmatter" }, yaml(g))),
          ...(g[9] ? row("Research", h("cite", {}, g[9][0]), h("small", {}, g[9][1]), h("em", {}, p[1] + ": " + g[10])) : row("Research", h("em", {}, (RES.has(g[3]) ? "" : "None cited. ") + p[2])))
        )
      );
      detail.setAttribute("aria-labelledby", "gcat-dh");
      detail.classList.add("on");
      cells.get(id).setAttribute("aria-expanded", "true");
      openId = id;
      manual = !!byUser;
      if (byUser) x.focus();
    }
    function apply() {
      sec.dataset.step = String(step);
      place(step > 0);
      say.replaceChildren(...deckChildren(SAY[step]));
      chart.setAttribute("aria-label", ALT[step]);
      if (!manual) close();
    }
    sec.append(
      h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Experimental · built-in graders · Unified Agent Session"), h("h2", {}, letters("Grade the session, not just the answer", "l-grad"))),
      say,
      chart,
      detail,
      h("p", { class: "gcat-foot" }, h("b", {}, "Measured"), ` · one cell = one built-in grader · snapshot 29 Dec 2026 · `, h("code", {}, "builtin_graders.json"), " · session strip schematic")
    );
    return {
      id: "the-grader-catalog",
      group: "engineering",
      under: "experiments",
      evidence: {
        kind: "markdown",
        title: "Graders read one recorded session",
        file: "docs/src/content/docs/experimental/grader-catalog.md",
        first: 6,
        lines: [
          "This catalog distinguishes measurements available in one redacted Unified Agent",
          "Session (UAS) from measurements that need new instrumentation. A recorded",
          "event is evidence about the observation it represents, not evidence that the",
          "collector saw every operation. A child invocation in the same trace is in",
          "scope; fetching another run is not.",
        ],
        mark: [6, 7],
        note: "Every built-in grader is a deterministic function of one session's records; questions that need inference, ground truth or another run are excluded from the catalog.",
        href: "https://github.com/github/gh-aw/blob/c7f629ec268770fb3509605a9d6c69e393654b1a/docs/src/content/docs/experimental/grader-catalog.md?plain=1#L6-L10",
      },
      notes:
        "What: An agent run leaves a recorded Unified Agent Session: model requests, tool calls, retries, network hits, trajectory steps, compaction and retrieval. Every built-in grader is one cell, sorted by the question it asks of that record: cost, tools, recovery, policy, behaviour, dynamics and memory. None calls a model, so the same session always gets the same scores. Most run by default; the few that need a reference trajectory, a reference patch, configured constraints or a process model are opt-in. Click any cell for its unit, formula, the session records it reads, frontmatter and any research source. Counts come from the grader registry and catalog docs; the session strip is schematic.\nWhy: A pass or fail on the output hides how the agent got there. Deterministic session grades explain cost, failures and drift, and they are reproducible enough to compare experiment variants.\nWhen: Pick graders before running an experiment, and open a cell when someone asks what a number means or which records it came from.",
      el: sec,
      enter(dir) {
        manual = false;
        close();
        step = dir < 0 ? LAST : 0;
        apply();
      },
      // an open chip takes one → to close it
      steps: () => [manual && openId ? Math.min(step, LAST - 1) : step, LAST],
      onNext() {
        if (manual && openId) return (close(), true);
        if (step >= LAST) return false;
        step++;
        apply();
        return true;
      },
      onPrev() {
        if (manual && openId) return (close(), true);
        if (step <= 0) return false;
        step--;
        apply();
        return true;
      },
      onKey(e) {
        if (e.key === "Escape" && openId) {
          close();
          return true;
        }
        return false;
      },
    };
  },
});
