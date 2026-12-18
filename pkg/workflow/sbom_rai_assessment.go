package workflow

import "github.com/github/gh-aw/pkg/bom"

func buildSBOMRAIAssessment(data *WorkflowData) *bom.RAIAssessment {
	impactEvidence := []string{"Compilation cannot identify affected stakeholders or assess impact."}
	if data.Intent != "" {
		impactEvidence = append(impactEvidence, "A workflow intent is declared.")
	}

	oversightEvidence := []string{"Compilation cannot inspect repository environment protection or other external review rules."}
	oversightStatus := "needs_review"
	if data.Triggers.RunGating.HasManualApproval() {
		oversightStatus = "present"
		oversightEvidence = append(oversightEvidence, "The workflow configures an on.manual-approval environment gate.")
	} else {
		oversightEvidence = append(oversightEvidence, "No on.manual-approval gate is configured.")
	}

	disclosureEvidence := []string{"Compilation cannot establish that people see and understand AI disclosure on every publishing path."}
	if data.SafeOutputs != nil {
		disclosureEvidence = append(disclosureEvidence, "Safe outputs are configured; visible attribution may be overridden by output settings.")
	} else {
		disclosureEvidence = append(disclosureEvidence, "No built-in safe-output publishing path is configured.")
	}

	privacyEvidence := []string{}
	if data.Network.ExplicitlyDefined {
		privacyEvidence = append(privacyEvidence, "A network policy is declared.")
	} else {
		privacyEvidence = append(privacyEvidence, "No explicit network policy is declared in the resolved workflow.")
	}
	if data.Sandbox.Agent != nil || data.Sandbox.MCP != nil || data.Sandbox.Type != "" || data.Sandbox.Config != nil {
		privacyEvidence = append(privacyEvidence, "A sandbox configuration is declared.")
	} else {
		privacyEvidence = append(privacyEvidence, "No explicit sandbox configuration is declared in the resolved workflow.")
	}

	reliabilityEvidence := []string{"Compilation validates configuration and generated workflow structure; it does not execute or measure the AI system."}
	if data.SafeOutputs != nil {
		reliabilityEvidence = append(reliabilityEvidence, "Built-in safe-output policy is configured.")
	}

	return &bom.RAIAssessment{
		Standard:    "Microsoft Responsible AI Standard v2",
		StandardURL: "https://go.microsoft.com/fwlink/?linkid=2311742",
		Scope:       "resolved workflow configuration only",
		Disclaimer:  "This advisory report is not a Microsoft Standard assessment, legal opinion, or certification. A present finding confirms only the named configuration signal.",
		Findings: []bom.RAIAssessmentFinding{
			{
				ID:          "accountability-impact-assessment",
				Principle:   "accountability",
				Goal:        "A1",
				Status:      "needs_review",
				Evidence:    impactEvidence,
				Limitations: "Compiler configuration does not establish intended-use risk, affected people, ownership, or an impact-assessment process.",
				NextStep:    "Document intended uses, affected stakeholders, harms, owners, and review triggers.",
			},
			{
				ID:          "accountability-human-oversight",
				Principle:   "accountability",
				Goal:        "A5",
				Status:      oversightStatus,
				Evidence:    oversightEvidence,
				Limitations: "The configured environment name does not prove that reviewers, wait timers, or effective oversight are configured.",
				NextStep:    "Verify environment protection and test that review can be performed before consequential actions.",
			},
			{
				ID:          "fit-for-purpose",
				Principle:   "accountability",
				Goal:        "A3",
				Status:      "needs_review",
				Evidence:    []string{"Compilation cannot measure task validity, acceptable error rates, or suitability for intended users."},
				Limitations: "A declared workflow intent is not evidence that the system achieves it.",
				NextStep:    "Evaluate the workflow on representative inputs against documented acceptance criteria.",
			},
			{
				ID:          "stakeholder-communication",
				Principle:   "transparency",
				Goal:        "T2",
				Status:      "needs_review",
				Evidence:    []string{"Compilation cannot determine whether affected stakeholders receive understandable capability and limitation information."},
				Limitations: "Descriptions and workflow documentation are not tested for stakeholder comprehension.",
				NextStep:    "Review deployment-facing documentation with the people who use or are affected by the workflow.",
			},
			{
				ID:          "ai-interaction-disclosure",
				Principle:   "transparency",
				Goal:        "T3",
				Status:      "needs_review",
				Evidence:    disclosureEvidence,
				Limitations: "Custom jobs, external tools, and per-output attribution overrides are not verified as user-visible disclosures.",
				NextStep:    "Inspect each publication path and confirm recipients can identify AI-generated content.",
			},
			{
				ID:          "quality-of-service",
				Principle:   "fairness",
				Goal:        "F1",
				Status:      "needs_review",
				Evidence:    []string{"Compilation has no outcome or population evidence for disaggregated quality-of-service evaluation."},
				Limitations: "Configuration checks and a small set of fixtures cannot establish population fairness.",
				NextStep:    "Where relevant, compare quality and error patterns across justified user groups and contexts.",
			},
			{
				ID:          "accessibility",
				Principle:   "inclusiveness",
				Goal:        "I1",
				Status:      "needs_review",
				Evidence:    []string{"Compilation does not evaluate accessibility or user experience."},
				Limitations: "No accessibility conformance or assistive-technology testing is performed.",
				NextStep:    "Evaluate the deployed experience with relevant users and assistive technologies.",
			},
			{
				ID:          "reliability-and-safety",
				Principle:   "reliability and safety",
				Goal:        "RS1",
				Status:      "needs_review",
				Evidence:    reliabilityEvidence,
				Limitations: "No runtime accuracy, failure-rate, misuse, fallback, or monitoring evidence is collected.",
				NextStep:    "Test representative and adversarial cases, failure handling, and monitoring before deployment.",
			},
			{
				ID:          "privacy-protection",
				Principle:   "privacy and security",
				Goal:        "PS1",
				Status:      "needs_review",
				Evidence:    privacyEvidence,
				Limitations: "Compilation cannot verify provider data handling, retention, external credentials, or all custom execution paths.",
				NextStep:    "Trace sensitive data and credentials through the selected engine, tools, logs, artifacts, and outputs.",
			},
		},
	}
}
