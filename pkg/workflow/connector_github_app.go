package workflow

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/model"
)

const connectorAppSecretPrefix = model.ConnectorAppSecretPrefix

var (
	connectorAppIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$|^\$\{\{\s*(?:vars|secrets)\.[A-Za-z_][A-Za-z0-9_]*\s*\}\}$`)
	connectorAppKeyPattern   = regexp.MustCompile(`^\$\{\{\s*secrets\.[A-Za-z_][A-Za-z0-9_]*\s*\}\}$`)
	connectorAppOwnerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	connectorAppRepoPattern  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

type ConnectorGitHubApp = model.ConnectorGitHubApp

func connectorAppSecret(alias, credential string) string {
	return model.ConnectorAppSecret(alias, credential)
}

func connectorAppStepID(secret string) string {
	return "connector-app-" + strings.ToLower(strings.TrimPrefix(secret, connectorAppSecretPrefix))
}

func validateConnectorGitHubApp(app *ConnectorGitHubApp, phase string) error {
	if phase != "agent" && phase != "safe-output" {
		return errors.New("connector github-app requires the agent or safe-output phase")
	}
	app.Phase = phase
	if app.AppID == "" {
		app.AppID = app.LegacyAppID
	}
	if !app.HasRequiredCredentials() || !connectorAppIDPattern.MatchString(app.AppID) || (!app.WorkloadFederation && !connectorAppKeyPattern.MatchString(app.PrivateKey)) {
		return errors.New("connector github-app requires a literal client-id or vars/secrets reference and either a private-key secrets reference or workload-federation: true")
	}
	if app.IgnoreIfMissing {
		return errors.New("connector github-app cannot ignore missing credentials")
	}
	if app.Owner != "" && !connectorAppOwnerPattern.MatchString(app.Owner) {
		return errors.New("connector github-app.owner must be a literal installation owner")
	}
	if app.Owner != "" && len(app.Repositories) == 0 {
		return errors.New("connector github-app with an explicit owner requires exact repositories")
	}
	for _, repo := range app.Repositories {
		if !connectorAppRepoPattern.MatchString(repo) || repo == "." || repo == ".." {
			return errors.New("connector github-app.repositories requires exact repository names without wildcards or expressions")
		}
	}
	if len(app.Permissions) == 0 {
		return errors.New("connector github-app.permissions must explicitly bound the installation token")
	}
	for scope, level := range app.Permissions {
		if _, ok := GitHubAppManifestPermissionKey(PermissionScope(scope)); !ok ||
			(level != "read" && level != "write" && level != "none") {
			return fmt.Errorf("connector github-app has invalid permission %q", scope)
		}
		if phase == "agent" && level == "write" {
			return errors.New("agent-phase connector github-app permissions must be read-only")
		}
	}
	return nil
}

func validateConnectorGitHubApps(alias string, registration ConnectorRegistration) error {
	for name, ref := range registration.Credentials {
		if strings.HasPrefix(ref.Secret, connectorAppSecretPrefix) &&
			(ref.Secret != connectorAppSecret(alias, name) ||
				(registration.GitHubApps[name] == nil && registration.OIDCTokens[name] == nil && registration.AzureOIDC[name] == nil)) {
			return errors.New("connector minted-token references cannot alias another credential")
		}
	}
	for name, app := range registration.GitHubApps {
		credential, declared := registration.Spec.Credentials[name]
		if app == nil || !declared || registration.Credentials[name].Secret != connectorAppSecret(alias, name) {
			return errors.New("connector github-app must reference its own declared credential")
		}
		if credential.Header != "Authorization" || (credential.Scheme != "bearer" && credential.Scheme != "token") {
			return errors.New("connector github-app credentials require Authorization with bearer or token scheme")
		}
		if err := validateConnectorGitHubApp(app, credential.Phase); err != nil {
			return err
		}
	}
	return nil
}

func connectorSecretExpression(config *WorkflowConnector, secret string) string {
	if config.AzureRoute(secret) != nil {
		return "${{ format('{0}/token.sock', " + connectorAzureDirectory(secret) + ") }}"
	}
	for name := range config.GitHubApps {
		if connectorAppSecret(config.Alias, name) == secret {
			return "${{ steps." + connectorAppStepID(secret) + ".outputs.token }}"
		}
	}
	for name := range config.OIDCTokens {
		if connectorAppSecret(config.Alias, name) == secret {
			return "${{ steps." + connectorAppStepID(secret) + ".outputs.token }}"
		}
	}
	return "${{ secrets." + secret + " }}"
}

type connectorRoute struct {
	alias, name, secret string
	staged              string
}

const connectorLiveCondition = "env.GH_AW_CONNECTOR_STAGED != 'true'"

func (route connectorRoute) applyStaging(step *actions.StepOptions) {
	if route.staged != "" {
		step.If = actions.Context(connectorLiveCondition)
		step.SetEnv("GH_AW_CONNECTOR_STAGED", actions.Literal(route.staged))
	}
}

type connectorJobRoutes struct {
	apps, oidc, brokers []connectorRoute
}

type connectorRoutes map[string]connectorJobRoutes

func (c *compilation) bindConnectorRoutes(configs map[string]*WorkflowConnector, outputs *SafeOutputsConfig) connectorRoutes {
	return connectorRoutes{
		"agent":       c.settings.selectConnectorRoutes(configs, nil, "agent"),
		"safe-output": c.settings.selectConnectorRoutes(configs, outputs, "safe-output"),
	}
}

func (c *buildSettings) selectConnectorRoutes(configs map[string]*WorkflowConnector, outputs *SafeOutputsConfig, phase string) connectorJobRoutes {
	var routes connectorJobRoutes
	for _, alias := range sliceutil.SortedKeys(configs) {
		config := configs[alias]
		plan := config.Agent
		if phase == "safe-output" {
			plan = config.SafeOutputs
		}
		if plan == nil {
			continue
		}
		secrets := plan.Secrets()
		add := func(name string, target *[]connectorRoute) {
			secret := connectorAppSecret(alias, name)
			if !slices.Contains(secrets, secret) {
				return
			}
			route := connectorRoute{alias: alias, name: name, secret: secret}
			if phase == "safe-output" {
				if outputs == nil {
					return
				}
				staged, enabled := c.connectorCredentialMintCondition(outputs.Staged, config, secret)
				if !enabled {
					return
				}
				route.staged = staged
			}
			*target = append(*target, route)
		}
		for _, name := range sliceutil.SortedKeys(config.GitHubApps) {
			if config.GitHubApps[name].Phase == phase {
				add(name, &routes.apps)
			}
		}
		for _, name := range sliceutil.SortedKeys(config.OIDCTokens) {
			if config.OIDCTokens[name].Phase == phase {
				add(name, &routes.oidc)
			}
		}
		for _, name := range sliceutil.SortedKeys(config.AzureOIDC) {
			add(name, &routes.brokers)
		}
	}
	return routes
}

func (c *compilation) connectorSteps(configs map[string]*WorkflowConnector, engine *EngineConfig, phase string, selected connectorRoutes, timeout string) []actions.Step {
	routes := selected[phase]
	var steps []actions.Step
	for _, route := range routes.apps {
		app := configs[route.alias].GitHubApps[route.name]
		opts := apptoken.Options{
			Name: fmt.Sprintf("Mint connector GitHub App token %s/%s", route.alias, route.name),
			ID:   connectorAppStepID(route.secret),
		}
		if route.staged != "" {
			opts.Conditions = []string{connectorLiveCondition}
		}
		owner, mint := apptoken.BuildMint(&app.GitHubAppConfig, &Permissions{}, opts, c.federatedAppTokenPin)
		if route.staged != "" {
			mint.SetEnv("GH_AW_CONNECTOR_STAGED", actions.Literal(route.staged))
		}
		steps = append(steps, owner...)
		steps = append(steps, mint)
	}
	if len(routes.oidc) > 0 {
		steps = append(steps, connectorOIDCSteps(configs, routes.oidc, c.getActionPin("actions/github-script"))...)
	}
	if len(routes.brokers) > 0 {
		steps = append(steps, selected.connectorAzureBrokerStartSteps(configs, engine, phase, timeout)...)
	}
	return steps
}
