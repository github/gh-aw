package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
	"github.com/spf13/cobra"
)

const defaultAuditDTWProfile = "full"

func addAuditDTWFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("dtw", true, "Compare ordered unified session evidence in multi-run diffs (use --dtw=false to skip)")
	cmd.Flags().String("dtw-profile", defaultAuditDTWProfile, "Select a DTW profile: "+strings.Join(uasdtw.Profiles(), ", "))
	cmd.Flags().Bool("dtw-path", false, "Include aligned UAS event indices in multi-run diffs")
}

func auditDTWFlags(cmd *cobra.Command) (disabled bool, profile string, path bool) {
	enabled, _ := cmd.Flags().GetBool("dtw")
	path, _ = cmd.Flags().GetBool("dtw-path")
	if cmd.Flags().Changed("dtw-profile") {
		profile, _ = cmd.Flags().GetString("dtw-profile")
	}
	return !enabled, profile, path
}

func resolveAuditDTWProfile(opts AuditOptions) (string, error) {
	if opts.NoDTW {
		if opts.DTWProfile != "" || opts.DTWPath {
			return "", errors.New("--dtw=false cannot be combined with --dtw-profile or --dtw-path")
		}
		return "", nil
	}
	if opts.DTWProfile == "" {
		return defaultAuditDTWProfile, nil
	}
	if !slices.Contains(uasdtw.Profiles(), opts.DTWProfile) {
		return "", fmt.Errorf("invalid --dtw-profile %q: choose %s", opts.DTWProfile, strings.Join(uasdtw.Profiles(), ", "))
	}
	return opts.DTWProfile, nil
}

type auditTrace struct {
	events     []uas.Event
	inventory  string
	components map[string]string
}

func loadAuditTrace(ctx context.Context, runID int64, output string) (auditTrace, error) {
	var trace auditTrace
	dir := resolveAuditOutputDir(output, runID)
	path, err := findUnifiedSessionPath(dir)
	if err != nil || path == "" {
		return trace, err
	}
	content, err := readATIFSessionFile(path)
	if err != nil {
		return trace, err
	}
	if err := validateSessionJSONL(content); err != nil {
		return trace, err
	}
	content, err = normalizeATIFSession(ctx, content, path, dir)
	if err != nil {
		return trace, err
	}
	var bound, missingIdentity bool
	for line := range bytes.Lines(content) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return trace, err
		}
		if len(trace.events) >= uasdtw.MaxEvents {
			return trace, fmt.Errorf("UAS DTW input exceeds %d events", uasdtw.MaxEvents)
		}
		var e uas.Event
		if json.Unmarshal(line, &e) != nil {
			return trace, fmt.Errorf("invalid UAS record %d", len(trace.events)+1)
		}
		if e.Type == "workflow.info" && e.Provenance["component"] == "workflow" {
			var identified bool
			for _, key := range []string{"runId", "run_id"} {
				if id, ok := e.Data[key]; ok {
					if !auditBOMRunIDMatches(id, runID) {
						return trace, fmt.Errorf("session run identity mismatch at record %d", len(trace.events)+1)
					}
					identified = true
				}
			}
			bound = bound || identified
			missingIdentity = missingIdentity || !identified
		}
		trace.events = append(trace.events, e)
	}
	// Run identity is optional for UAS but required for inventory attribution.
	// Check every record for conflicts before skipping an unbound inventory.
	if !bound || missingIdentity {
		return trace, nil
	}
	// Use the same versioned declared/available inventory as single-run audit,
	// not the run-specific document hash or the observed tool trajectory.
	info, entries, _, err := parseAuditBOMEvidence(content, runID)
	if err != nil {
		return trace, err
	}
	if len(entries) == 0 {
		return trace, nil
	}
	inventory, err := projectAuditInventory(auditAgBOMEvidence{info: info, entries: entries})
	if err != nil {
		return trace, err
	}
	trace.inventory = inventory.hash
	trace.components = make(map[string]string)
	for _, component := range slices.Concat(inventory.declared, inventory.declaredPartial) {
		digest, err := bom.AgBOMDigest(component)
		if err != nil {
			return trace, err
		}
		trace.components[auditBOMString(component, "id")] = digest
	}
	return trace, nil
}

func compareAuditTraces(ctx context.Context, a, b auditTrace, base, other *RunSummary, opts AuditOptions) (*uasdtw.Result, error) {
	r, err := uasdtw.Compare(ctx, a.events, b.events, opts.DTWProfile, uasdtw.Options{IncludePath: opts.DTWPath})
	if err != nil {
		return nil, err
	}
	if a.inventory != "" && b.inventory != "" && a.inventory != b.inventory {
		r.Configuration["agbom.inventory"] = "changed"
	}
	if a.components != nil && b.components != nil && !maps.Equal(a.components, b.components) {
		r.Configuration["agbom.components"] = "changed"
	}
	if base.BehaviorFingerprint != nil && other.BehaviorFingerprint != nil && *base.BehaviorFingerprint != *other.BehaviorFingerprint {
		r.Configuration["behaviorFingerprint"] = "changed"
	}
	if l, right := base.PolicyAnalysis, other.PolicyAnalysis; l != nil && right != nil {
		// RuleHits includes zero-hit rules when an audit log is available.
		// Manifest-only summaries have no rules; never compare traffic counts.
		if l.PolicySummary != right.PolicySummary || len(l.RuleHits) > 0 && len(right.RuleHits) > 0 && !slices.EqualFunc(l.RuleHits, right.RuleHits, sameAuditDTWRule) {
			r.Configuration["networkPolicy"] = "changed"
		}
	}
	return &r, nil
}

func sameAuditDTWRule(a, b RuleHitStats) bool {
	l, r := a.Rule, b.Rule
	return l.Order == r.Order && l.Action == r.Action && l.Protocol == r.Protocol && l.ACLName == r.ACLName && slices.Equal(l.Domains, r.Domains)
}

func renderAuditDTW(w io.Writer, r *uasdtw.Result) {
	fmt.Fprintf(w, "#### UAS DTW (%s v%d)\n\n", r.Profile, r.ProfileVersion)
	fmt.Fprintln(w, "| Channel | Evidence (left / right) | Lengths | Distance |")
	fmt.Fprintln(w, "| --- | --- | --- | --- |")
	for _, name := range slices.Sorted(maps.Keys(r.Channels)) {
		c := r.Channels[name]
		value := string(c.Status)
		if c.Distance != nil {
			value = fmt.Sprintf("%.5g", *c.Distance)
		}
		fmt.Fprintf(w, "| %s | %s / %s | %d / %d | %s |\n", name, c.LeftStatus, c.RightStatus, c.LeftLength, c.RightLength, value)
	}
	denials := func(t uasdtw.Trace) string {
		if t.Denials == nil {
			return "unknown (" + string(t.NetworkStatus) + ")"
		}
		return fmt.Sprintf("%d (%s)", *t.Denials, t.NetworkStatus)
	}
	if r.Left.Retries != nil && r.Right.Retries != nil {
		fmt.Fprintf(w, "\nObserved retries: %d → %d (%+d). ", *r.Left.Retries, *r.Right.Retries, *r.Right.Retries-*r.Left.Retries)
	} else {
		fmt.Fprint(w, "\nObserved retries: insufficient evidence. ")
	}
	fmt.Fprintf(w, "Network denials: %s → %s.\n", denials(r.Left), denials(r.Right))
	if r.AdditionalDenials != nil {
		fmt.Fprintf(w, "Additional observed denials: %d.\n", *r.AdditionalDenials)
	}
	for _, k := range slices.Sorted(maps.Keys(r.Left.Totals)) {
		if n, ok := r.Right.Totals[k]; ok && n != r.Left.Totals[k] {
			fmt.Fprintf(w, "\n- %s: %g → %g (%+g)", k, r.Left.Totals[k], n, n-r.Left.Totals[k])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.Channels)) {
		c := r.Channels[name]
		if len(c.Regions) > 0 {
			first := c.Regions[0]
			fmt.Fprintf(w, "\n- %s: %d divergent regions; first %s [%d] → %s [%d], ends [%d,%d].", name, len(c.Regions), first.Left, first.Start.Left, first.Right, first.Start.Right, first.End.Left, first.End.Right)
		}
		if c.LeftRepeats+c.RightRepeats > 0 {
			fmt.Fprintf(w, "\n- %s consecutive repeats: %d → %d.", name, c.LeftRepeats, c.RightRepeats)
		}
		if c.LeftTransitions+c.RightTransitions > 0 {
			fmt.Fprintf(w, "\n- Model transitions: %d → %d.", c.LeftTransitions, c.RightTransitions)
		}
		if len(c.Path) > 0 {
			fmt.Fprintf(w, "\n- %s alignment: %v", name, c.Path)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(r.Configuration)) {
		fmt.Fprintf(w, "\n- %s: %s", k, r.Configuration[k])
	}
	for _, change := range r.Changes {
		fmt.Fprintf(w, "\n- Security: %s (%s event %d)", change.Kind, change.Side, change.Event)
	}
	for _, branch := range r.Branches {
		switch {
		case branch.LeftEvent == nil:
			fmt.Fprintf(w, "\n- Unmatched right branch at event %d", *branch.RightEvent)
		case branch.RightEvent == nil:
			fmt.Fprintf(w, "\n- Unmatched left branch at event %d", *branch.LeftEvent)
		default:
			fmt.Fprintf(w, "\n- Matched branch at events %d / %d", *branch.LeftEvent, *branch.RightEvent)
		}
	}
	fmt.Fprint(w, "\n\n")
}
