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
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
	"github.com/spf13/cobra"
)

const defaultAuditDTWProfile = "full"

func addAuditDTWFlags(cmd *cobra.Command) {
	cmd.Flags().String("dtw-profile", defaultAuditDTWProfile, "Select a DTW profile: "+strings.Join(uasdtw.Profiles(), ", "))
	cmd.Flags().Bool("dtw-path", false, "Include aligned UAS event indices in multi-run diffs")
}

func auditDTWFlags(cmd *cobra.Command) (profile string, path bool) {
	profile, _ = cmd.Flags().GetString("dtw-profile")
	path, _ = cmd.Flags().GetBool("dtw-path")
	return profile, path
}

func resolveAuditDTWProfile(profile string) (string, error) {
	if profile == "" {
		return defaultAuditDTWProfile, nil
	}
	if !slices.Contains(uasdtw.Profiles(), profile) {
		return "", fmt.Errorf("invalid --dtw-profile %q: choose %s", profile, strings.Join(uasdtw.Profiles(), ", "))
	}
	return profile, nil
}

type auditTrace struct {
	events      []uas.Event
	sourceCount int
	inventory   string
	components  map[string]string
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
	normalize, err := needsPiNormalization(content, dir)
	if err != nil {
		return trace, err
	}
	var indexed struct {
		Content    string `json:"content"`
		Indices    []int  `json:"indices"`
		EventCount int    `json:"eventCount"`
	}
	if normalize {
		raw, err := runSessionParser(ctx, "normalize-indexed", path, "pi")
		if err != nil {
			return trace, err
		}
		if err := json.Unmarshal(raw, &indexed); err != nil {
			return trace, fmt.Errorf("decode normalized UAS references: %w", err)
		}
		if indexed.EventCount > uasdtw.MaxEvents {
			return trace, fmt.Errorf("UAS DTW input exceeds %d events", uasdtw.MaxEvents)
		}
		trace.sourceCount = indexed.EventCount
		content = []byte(indexed.Content)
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
		if normalize {
			i := len(trace.events)
			if i >= len(indexed.Indices) || indexed.Indices[i] < 0 || indexed.Indices[i] >= trace.sourceCount {
				return trace, fmt.Errorf("invalid normalized UAS reference at record %d", i+1)
			}
			e.SourceIndex = &indexed.Indices[i]
		}
		if e.Type == "workflow.info" && uas.WorkflowInfoSource(auditBOMString(e.Provenance, "component"), auditBOMString(e.Provenance, "phase"), auditBOMString(e.Provenance, "path")) {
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
	if normalize && len(indexed.Indices) != len(trace.events) {
		return trace, errors.New("normalized UAS reference count mismatch")
	}
	// Run identity is optional for UAS but required for inventory attribution.
	// Check every record for conflicts before skipping an unbound inventory.
	if !bound || missingIdentity {
		return trace, nil
	}
	// Use the same versioned declared/available inventory as single-run audit,
	// not the run-specific document hash or the observed tool trajectory.
	info, entries, _, err := parseAuditBOMEvidenceWithSource(content, runID, uas.WorkflowInfoSource)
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
	if a.sourceCount != 0 {
		r.Left.Events = a.sourceCount
	}
	if b.sourceCount != 0 {
		r.Right.Events = b.sourceCount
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

func hasDTWChanges(r *uasdtw.Result) bool {
	if r == nil {
		return false
	}
	different := func(a, b *int) bool {
		return (a == nil) != (b == nil) || a != nil && *a != *b
	}
	if len(r.Changes) != 0 || len(r.Configuration) != 0 || !maps.Equal(r.Left.Totals, r.Right.Totals) ||
		different(r.Left.Denials, r.Right.Denials) || different(r.Left.Retries, r.Right.Retries) || different(r.Left.SecurityEvents, r.Right.SecurityEvents) {
		return true
	}
	changed := func(channels map[string]uasdtw.Channel) bool {
		for _, c := range channels {
			if c.Distance != nil && *c.Distance != 0 || c.LeftLength != c.RightLength || c.LeftStatus != c.RightStatus ||
				c.LeftRepeats != c.RightRepeats || c.LeftTransitions != c.RightTransitions || c.LeftUnknown != c.RightUnknown ||
				c.Status == uasdtw.BudgetExceeded || c.Status == uasdtw.Incompatible {
				return true
			}
		}
		return false
	}
	for _, b := range r.Branches {
		if b.LeftEvent == nil || b.RightEvent == nil || changed(b.Channels) {
			return true
		}
	}
	return changed(r.Channels)
}

func renderDTWChannels(w io.Writer, title string, channels map[string]uasdtw.Channel, markdown bool) {
	table := console.TableConfig{Headers: []string{"Channel", "Evidence (left / right)", "Lengths", "Distance"}}
	names := slices.Sorted(maps.Keys(channels))
	for _, name := range names {
		c := channels[name]
		value := string(c.Status)
		if c.Distance != nil {
			value = fmt.Sprintf("%.5g", *c.Distance)
		}
		evidence := fmt.Sprintf("%s / %s", c.LeftStatus, c.RightStatus)
		table.Rows = append(table.Rows, []string{name, evidence, fmt.Sprintf("%d / %d", c.LeftLength, c.RightLength), value})
	}
	if markdown {
		fmt.Fprintf(w, "#### %s\n\n| %s |\n| --- | --- | --- | --- |\n", title, strings.Join(table.Headers, " | "))
		for _, row := range table.Rows {
			fmt.Fprintf(w, "| %s |\n", strings.Join(row, " | "))
		}
	} else {
		fmt.Fprintln(w, console.FormatSectionHeader(title))
		fmt.Fprint(w, console.RenderTable(table))
	}
	for _, name := range names {
		c := channels[name]
		if c.LeftUnknown+c.RightUnknown > 0 {
			fmt.Fprintf(w, "\n- Unknown operations: %d of %d left, %d of %d right. A zero distance does not imply identical commands.", c.LeftUnknown, c.LeftLength, c.RightUnknown, c.RightLength)
		}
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
	fmt.Fprintln(w)
}

func renderAuditDTW(w io.Writer, r *uasdtw.Result, markdown bool) {
	renderDTWChannels(w, fmt.Sprintf("UAS DTW (%s v%d)", r.Profile, r.ProfileVersion), r.Channels, markdown)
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
			fmt.Fprint(w, "\n\n")
			renderDTWChannels(w, fmt.Sprintf("Matched branch at events %d / %d", *branch.LeftEvent, *branch.RightEvent), branch.Channels, markdown)
		}
	}
	fmt.Fprint(w, "\n\n")
}
