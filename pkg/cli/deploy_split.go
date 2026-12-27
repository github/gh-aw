package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/spf13/cobra"
)

var splitDeployAPI = ghcli.RunGHContext

// Resolve the published template once so every target in a rollout gets the
// same caller even when the requested branch moves during deployment.
type splitDeployment struct {
	repo             string
	path             string
	host             string
	plan             *workflow.SplitCallerPlan
	visibility       string
	access           string
	source           string
	requestedCallers map[string][]byte
}

func (d *splitDeployment) report(target, outcome string) {
	record := map[string]string{"target": target, "caller": d.path, "callee": d.source, "outcome": outcome}
	if err := json.NewEncoder(os.Stderr).Encode(record); err != nil {
		deployOrgLog.Printf("Cannot report split deployment: %v", err)
	}
}

func warnSplitAccess(repo, check string, err error) {
	msg := "Cannot verify " + check + " in " + repo + "; check Settings → Actions → General before merging"
	if err != nil {
		msg += ": " + err.Error()
	}
	fmt.Fprintln(os.Stderr, console.FormatWarningMessage(msg))
}

func prepareSplitDeployments(cmd *cobra.Command, specs []string, target string) ([]*splitDeployment, error) {
	if err := validateStaticSplitDeployOptions(cmd, specs); err != nil {
		return nil, err
	}
	if !hasSplitDeploySource(specs) {
		return nil, nil
	}
	for _, flag := range []string{"engine", "append", "dir", "no-stop-after", "stop-after", "cool-down", "disable-security-scanner", "no-security-scanner", "no-gitattributes"} {
		if cmd.Flags().Changed(flag) {
			return nil, fmt.Errorf("--%s cannot be used with split deployment; configure the central workflow instead", flag)
		}
	}
	events, _ := cmd.Flags().GetStringSlice("split-events")
	if cmd.Flags().Changed("split-events") && len(events) == 0 {
		return nil, errors.New("--split-events requires at least one event")
	}
	for i, event := range events {
		events[i] = strings.TrimSpace(event)
		if events[i] == "" {
			return nil, errors.New("--split-events cannot contain an empty event")
		}
	}
	plans := make([]*splitDeployment, 0, len(specs))
	seen := make(map[string]struct{})
	defaultRef, _ := cmd.Flags().GetString("split-ref")
	if cmd.Flags().Changed("split-ref") && defaultRef == "" {
		return nil, errors.New("--split-ref requires a branch, tag, or SHA")
	}
	for _, spec := range specs {
		if !strings.Contains(spec, "@") {
			if defaultRef == "" {
				branch, err := getCurrentBranch()
				if err != nil {
					return nil, fmt.Errorf("cannot determine the current branch for the split workflow source; specify --split-ref or @ref: %w", err)
				}
				defaultRef = branch
			}
			spec += "@" + defaultRef
		}
		d, err := parseSplitDeployment(cmd, spec, target)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(d.path)
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("multiple split workflows target the same caller path %s", d.path)
		}
		seen[key] = struct{}{}
		plans = append(plans, d)
	}
	for _, d := range plans {
		if err := d.resolve(cmd.Context(), target, events); err != nil {
			return nil, err
		}
	}
	return plans, nil
}

func validateStaticSplitDeployOptions(cmd *cobra.Command, specs []string) error {
	if !hasSplitDeploySource(specs) {
		if cmd.Flags().Changed("split-events") {
			return errors.New("--split-events requires a split workflow source")
		}
		if cmd.Flags().Changed("split-ref") {
			return errors.New("--split-ref requires a split workflow source")
		}
		return nil
	}
	if slices.ContainsFunc(specs, func(spec string) bool {
		return !isSplitDeploySource(spec)
	}) {
		return errors.New("split workflow sources cannot be combined with other workflow sources")
	}
	for _, flag := range []string{"engine", "append", "dir", "no-stop-after", "stop-after", "cool-down", "disable-security-scanner", "no-security-scanner", "no-gitattributes"} {
		if cmd.Flags().Changed(flag) {
			return fmt.Errorf("--%s cannot be used with split deployment; configure the central workflow instead", flag)
		}
	}
	events, _ := cmd.Flags().GetStringSlice("split-events")
	if cmd.Flags().Changed("split-events") && len(events) == 0 {
		return errors.New("--split-events requires at least one event")
	}
	for _, event := range events {
		if strings.TrimSpace(event) == "" {
			return errors.New("--split-events cannot contain an empty event")
		}
	}
	defaultRef, _ := cmd.Flags().GetString("split-ref")
	if cmd.Flags().Changed("split-ref") && defaultRef == "" {
		return errors.New("--split-ref requires a branch, tag, or SHA")
	}
	seen := make(map[string]struct{})
	for _, spec := range specs {
		source, ref, hasRef := strings.Cut(spec, "@")
		repo, file, ok := strings.Cut(source, "/.github/workflows/")
		name, md := strings.CutSuffix(file, ".md")
		if hasRef && (ref == "" || gitutil.ValidateGitRef(ref) != nil || !isSafeGitRefName(ref) || strings.ContainsAny(ref, "@${}")) {
			return errors.New("split workflow source must be owner/repo/.github/workflows/name.md with an optional @branch, @tag, or @SHA")
		}
		if !ok || !md || !validSplitRepo(repo) || ValidateWorkflowName(name) != nil {
			return errors.New("split workflow source must be owner/repo/.github/workflows/name.md with an optional @branch, @tag, or @SHA")
		}
		key := strings.ToLower(repo + "/.github/workflows/" + name + ".md")
		if _, exists := seen[key]; exists {
			return fmt.Errorf("multiple split workflows target the same caller path %s", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func hasSplitDeploySource(specs []string) bool {
	return slices.ContainsFunc(specs, isSplitDeploySource)
}

func isSplitDeploySource(spec string) bool {
	return !strings.HasPrefix(spec, ".") && !strings.HasPrefix(spec, "/") && strings.Contains(spec, "/.github/workflows/")
}

func parseSplitDeployment(cmd *cobra.Command, spec, target string) (*splitDeployment, error) {
	source, ref, _ := strings.Cut(spec, "@")
	repo, file, ok := strings.Cut(source, "/.github/workflows/")
	name, md := strings.CutSuffix(file, ".md")
	if !ok || !md || !validSplitRepo(repo) || ValidateWorkflowName(name) != nil ||
		gitutil.ValidateGitRef(ref) != nil || !isSafeGitRefName(ref) || strings.ContainsAny(ref, "@${}") {
		return nil, errors.New("split workflow source must be owner/repo/.github/workflows/name.md with an optional @branch, @tag, or @SHA")
	}
	callerName, _ := cmd.Flags().GetString("name")
	if callerName == "" {
		callerName = name
	} else if err := ValidateWorkflowName(callerName); err != nil {
		return nil, fmt.Errorf("invalid --name: %w", err)
	}
	slug, host := repoutil.NormalizeRepoForAPI(target)
	if target != "" && !validSplitRepo(slug) {
		return nil, errors.New("split deployment requires a valid [host/]owner/repo target")
	}
	d := &splitDeployment{repo: repo, path: ".github/workflows/" + callerName + ".lock.yml", host: host}
	path := ".github/workflows/" + name + ".lock.yml"
	d.source = repo + "/" + path + "@" + ref
	return d, nil
}

func (d *splitDeployment) resolve(ctx context.Context, target string, events []string) error {
	source, ref, _ := strings.Cut(d.source, "@")
	path := strings.TrimPrefix(source, d.repo+"/")
	callee, err := d.api(ctx, d.repo, "/contents/"+path+"?ref="+url.QueryEscape(ref), "-H", "Accept: application/vnd.github.raw+json")
	if err != nil {
		d.report(target, "reusable_workflow_inaccessible")
		return fmt.Errorf("cannot fetch published split lock %s; compile and publish the central workflow first: %w", d.source, err)
	}
	d.plan, err = workflow.NewSplitCallerPlan(callee, d.repo, path, ref, GetVersion(), events)
	if err != nil {
		d.report(target, "compilation_failed")
		return fmt.Errorf("cannot generate split caller from %s: %w", d.source, err)
	}
	if bound := d.plan.Dependencies.GatewayWorkflowPath; bound != "" && d.path != bound {
		d.report(target, "compilation_failed")
		return fmt.Errorf("gateway-dispatch admission requires caller path %q; cannot deploy %s with a different --name", bound, d.path)
	}
	if err := d.loadSharingPolicy(ctx); err != nil {
		d.report(target, "reusable_workflow_inaccessible")
		return err
	}
	return nil
}

func validSplitRepo(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return parser.IsValidGitHubIdentifier(owner) && parser.IsValidGitHubRepositoryName(name)
}

func (d *splitDeployment) api(ctx context.Context, repo, suffix string, flags ...string) ([]byte, error) {
	args := []string{"api", "/repos/" + repo + suffix}
	if d.host != "" {
		args = append(args, "--hostname", d.host)
	}
	return splitDeployAPI(ctx, "Checking split workflow in "+repo+"...", append(args, flags...)...)
}

func (d *splitDeployment) loadSharingPolicy(ctx context.Context) error {
	visibility, err := d.api(ctx, d.repo, "", "--jq", ".visibility")
	if err != nil {
		return fmt.Errorf("cannot verify central repository visibility in %s: %w", d.repo, err)
	}
	d.visibility = strings.TrimSpace(string(visibility))
	switch d.visibility {
	case "public":
		return nil
	case "private", "internal":
	default:
		return fmt.Errorf("unknown central repository visibility in %s", d.repo)
	}
	access, err := d.api(ctx, d.repo, "/actions/permissions/access", "--jq", ".access_level")
	if err != nil {
		return fmt.Errorf("cannot verify reusable workflow sharing in %s: %w", d.repo, err)
	}
	d.access = strings.TrimSpace(string(access))
	switch d.access {
	case "none":
		return fmt.Errorf("%s does not share reusable workflows; check Settings → Actions → General → Access", d.repo)
	case "organization", "user", "enterprise":
	default:
		return fmt.Errorf("unknown reusable workflow sharing level in %s; check Settings → Actions → General → Access", d.repo)
	}
	return nil
}

func (d *splitDeployment) checkAccess(ctx context.Context, target string) error {
	target, _ = repoutil.NormalizeRepoForAPI(target)
	if !validSplitRepo(target) || strings.EqualFold(target, d.repo) {
		return fmt.Errorf("choose a valid target repository different from the central repository %s", d.repo)
	}
	if d.visibility == "private" || d.visibility == "internal" {
		if err := d.checkSharing(ctx, target); err != nil {
			return err
		}
	}
	var policy struct {
		Enabled *bool  `json:"enabled"`
		Allowed string `json:"allowed_actions"`
	}
	raw, err := d.api(ctx, target, "/actions/permissions")
	if err == nil {
		err = json.Unmarshal(raw, &policy)
	}
	if err != nil || policy.Enabled == nil {
		warnSplitAccess(target, "target Actions policy", err)
		return nil
	}
	if !*policy.Enabled {
		return fmt.Errorf("GitHub Actions is disabled in %s; check Settings → Actions → General", target)
	}
	switch policy.Allowed {
	case "all":
	case "local_only":
		if !sameSplitOwner(d.repo, target) {
			return fmt.Errorf("the local_only Actions policy in %s does not allow external reusable workflows from %s", target, d.repo)
		}
		for _, repo := range d.plan.Dependencies.ActionRepositories {
			if !sameSplitOwner(repo, target) {
				return fmt.Errorf("the local_only Actions policy in %s does not allow actions from %s used by %s", target, repo, d.repo)
			}
		}
		if d.plan.Dependencies.UnverifiedActions {
			warnSplitAccess(target, "whether local_only permits all actions used by "+d.repo, nil)
		}
	default:
		warnSplitAccess(target, "whether the Actions allowlist permits "+d.repo, nil)
	}
	return nil
}

func sameSplitOwner(repo, target string) bool {
	owner, _, _ := strings.Cut(repo, "/")
	callerOwner, _, _ := strings.Cut(target, "/")
	return strings.EqualFold(owner, callerOwner)
}

func (d *splitDeployment) checkSharing(ctx context.Context, target string) error {
	switch d.access {
	case "organization", "user":
		if !sameSplitOwner(d.repo, target) {
			return fmt.Errorf("%s does not share reusable workflows with %s; check Settings → Actions → General → Access in %s", d.repo, target, d.repo)
		}
	case "enterprise":
		if !sameSplitOwner(d.repo, target) {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Verify that "+target+" and "+d.repo+" belong to the same enterprise"))
		}
	}
	targetVisibility, err := d.api(ctx, target, "", "--jq", ".visibility")
	if err != nil {
		return fmt.Errorf("cannot verify target visibility in %s: %w", target, err)
	}
	dest := strings.TrimSpace(string(targetVisibility))
	if dest == "public" || (dest == "internal" && d.visibility == "private") {
		return fmt.Errorf("%s repository %s cannot call a %s workflow in %s", dest, target, d.visibility, d.repo)
	}
	if dest != "private" && dest != "internal" {
		return fmt.Errorf("unknown target visibility in %s", target)
	}
	return nil
}

func deploySplitCallers(ctx context.Context, target string, opts AddOptions) error {
	if err := PreflightCheckForCreatePR(opts.Verbose); err != nil {
		return err
	}
	branch := newPRBranchName("deploy-workflows")
	var bodies []string
	reasons := make([]string, len(opts.splitDeployments))
	created := false
	requestedCallers := make(map[string][]byte)
	slug, _ := repoutil.NormalizeRepoForAPI(target)
	for _, d := range opts.splitDeployments {
		caller, err := d.plan.Render(slug, strings.TrimSuffix(d.path, ".lock.yml")+".md")
		if err != nil {
			return err
		}
		requestedCallers[d.path] = caller
	}
	defer func() {
		for i, d := range opts.splitDeployments {
			reason := reasons[i]
			if !created && reason != "compatible" && reason != "compatible_open_pr" {
				reason = "deployment_failed"
			}
			d.report(target, reason)
		}
	}()
	for i, d := range opts.splitDeployments {
		d.requestedCallers = requestedCallers
		reason, err := d.install(ctx, target, opts.Force)
		if err != nil {
			return fmt.Errorf("%s: %w", d.path, err)
		}
		reasons[i] = reason
		if reason != "compatible" && reason != "compatible_open_pr" {
			bodies = append(bodies, d.prBody(target, branch, reason))
		}
	}
	if len(bodies) == 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(target+": compatible split callers; skipped pull request"))
		return nil
	}
	body := appendPRMessage(strings.Join(bodies, "\n\n"), opts.PRMessage)
	prURL, err := createPRWithBranch(ctx, branch, deployCommitMessage, deployCommitMessage, body, opts.Verbose, opts.AutoMerge)
	created = prURL != ""
	if created {
		addLabelToOrgPR(ctx, prURL, agenticWorkflowsLabel, true)
	}
	if err != nil {
		return fmt.Errorf("failed to create deploy pull request: %w", err)
	}
	return nil
}

func (d *splitDeployment) prBody(target, branch, reason string) string {
	slug, host := repoutil.NormalizeRepoForAPI(target)
	if host == "" {
		host = d.host
	}
	if host == "" {
		_, host, _ = strings.Cut(getGitHubHost(), "://")
	}
	link := func(label, path string) string {
		u := url.URL{Scheme: "https", Host: host, Path: "/" + path}
		return fmt.Sprintf("[%s](%s)", markdownText(label), u.String())
	}
	source, ref, _ := strings.Cut(d.source, "@")
	lock := strings.TrimPrefix(source, d.repo+"/")
	file := strings.TrimSuffix(lock, ".lock.yml") + ".md"
	base := d.repo + "/blob/" + ref + "/"
	revision := link(ref, d.repo+"/tree/"+ref)
	if gitutil.IsValidFullSHA(ref) {
		revision = link(fmt.Sprintf("%.12s", ref), d.repo+"/commit/"+ref)
	}
	return fmt.Sprintf("Deploy %s to %s. This caller handles triggers and calls the reusable workflow in %s.\n\n"+
		"- **Reusable workflow:** %s\n- **Markdown source:** %s\n- **Revision:** %s\n- **Reason:** %s\n\n%s",
		link(d.path, slug+"/blob/"+branch+"/"+d.path), link(slug, slug), link(d.repo, d.repo),
		link(lock, base+lock), link(file, base+file), revision,
		markdownText(strings.ReplaceAll(reason, "_", " ")), d.prMarker())
}

func (d *splitDeployment) prMarker() string {
	return buildOrgXMLMarker("<!-- gh-aw-deploy-split:", fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(d.path))))
}

// The marker identifies the caller, not the contents: a PR can change after creation.
func (d *splitDeployment) compatiblePR(ctx context.Context, slug string, caller []byte) (int, error) {
	base, err := getCurrentBranch()
	if err != nil {
		return 0, err
	}
	if base == "" {
		return 0, errors.New("cannot check split deployment pull requests from a detached checkout")
	}
	raw, err := d.api(ctx, slug, "/pulls?state=open&base="+url.QueryEscape(base)+"&per_page=100", "--paginate", "--slurp")
	if err != nil {
		return 0, fmt.Errorf("cannot check open split deployment pull requests in %s: %w", slug, err)
	}
	var pages [][]struct {
		Number int    `json:"number"`
		URL    string `json:"html_url"`
		Body   string `json:"body"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
		Head struct {
			SHA  string `json:"sha"`
			Repo struct {
				Name string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
	}
	if err := json.Unmarshal(raw, &pages); err != nil {
		return 0, fmt.Errorf("cannot read open pull requests in %s: %w", slug, err)
	}
	marker := d.prMarker()
	for _, page := range pages {
		for _, pr := range page {
			if !strings.EqualFold(pr.Head.Repo.Name, slug) || !strings.Contains(pr.Body, marker) {
				continue
			}
			if !gitutil.IsValidFullSHA(pr.Head.SHA) || pr.Number < 1 {
				return 0, fmt.Errorf("invalid split deployment pull request metadata in %s", slug)
			}
			file, err := d.api(ctx, slug, "/contents/"+d.path+"?ref="+pr.Head.SHA, "-H", "Accept: application/vnd.github.raw+json")
			if err != nil {
				return 0, fmt.Errorf("cannot verify split caller in %s#%d: %w", slug, pr.Number, err)
			}
			compatible := workflow.CompareSplitCaller(file, caller) == "compatible"
			if compatible {
				for path, requested := range d.requestedCallers {
					if !compatible {
						break
					}
					requestedFile, err := d.api(ctx, slug, "/contents/"+path+"?ref="+pr.Head.SHA, "-H", "Accept: application/vnd.github.raw+json")
					if err != nil {
						return 0, fmt.Errorf("cannot verify requested split caller %s in %s#%d: %w", path, slug, pr.Number, err)
					}
					compatible = workflow.CompareSplitCaller(requestedFile, requested) == "compatible"
				}
			}
			if compatible {
				if pr.URL != "" {
					hasLabel := false
					for _, label := range pr.Labels {
						if strings.EqualFold(label.Name, agenticWorkflowsLabel) {
							hasLabel = true
							break
						}
					}
					if !hasLabel {
						addLabelToOrgPR(ctx, pr.URL, agenticWorkflowsLabel, true)
					}
					if err := emitUpdateEvent(ctx, updateJSONLEvent{Event: "pull_request", Status: "compatible_open_pr", Path: d.path, URL: pr.URL}); err != nil {
						return 0, err
					}
				}
				return pr.Number, nil
			}
		}
	}
	return 0, nil
}

func (d *splitDeployment) install(ctx context.Context, target string, force bool) (string, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", err
	}
	defer root.Close()
	for _, path := range []string{".github", ".github/workflows", d.path} {
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("cannot deploy through a symbolic link: %s", path)
		}
	}
	markdown := strings.TrimSuffix(d.path, ".lock.yml") + ".md"
	if _, err := root.Lstat(markdown); err == nil {
		return "", fmt.Errorf("cannot install a split caller over locally managed %s; use --name to choose a different name", markdown)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	existing, err := root.ReadFile(d.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil && !force {
		// A damaged signature is repairable, but an unrelated workflow is not ours to replace.
		m, err := workflow.ReadLockMetadataHeader(bytes.NewReader(existing))
		if err != nil || m == nil || m.SplitMetadata == nil || m.CompilationMode != "split" || m.SplitRole != "caller" {
			return "", fmt.Errorf("%s already exists and is not an identifiable split caller; use --name to choose another path or --force to overwrite", d.path)
		}
	}
	slug, _ := repoutil.NormalizeRepoForAPI(target)
	caller, err := d.plan.Render(slug, strings.TrimSuffix(d.path, ".lock.yml")+".md")
	if err != nil {
		return "", err
	}
	reason := workflow.CompareSplitCaller(existing, caller)
	if reason == "compatible" {
		return reason, nil
	}
	number, err := d.compatiblePR(ctx, slug, caller)
	if err != nil {
		return "", err
	}
	if number != 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("%s#%d already proposes a compatible split caller; skipped pull request", target, number)))
		return "compatible_open_pr", nil
	}
	if err := root.MkdirAll(".github/workflows", 0o755); err != nil {
		return "", err
	}
	return reason, root.WriteFile(d.path, caller, 0o644)
}
