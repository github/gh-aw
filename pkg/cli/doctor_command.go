package cli

import (
	"errors"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/spf13/cobra"
)

var doctorCommandLog = logger.New("cli:doctor_command")

var runDoctorSetupAuth = RunSetupAuth
var runDoctorSetupRepositoryCheck = RunSetupRepositoryCheck

const doctorCommandDescription = `Run diagnostics to verify CLI authentication and repository setup.

Checks GitHub CLI authentication. When --repo is provided, also verifies the
repository exists, resolves the owner type, and inspects checkout state.

Queries the latest stable gh-aw release and compares it with the running CLI.
In a local checkout, checks compiled workflow metadata for older compiler
versions, missing lock files, and stale source/import hashes. Full stale-check
also verifies prompt body hashes. Unknown versions and lookup failures are
reported explicitly. Doctor never upgrades or recompiles automatically.

Discovers custom token secret references through AW/Actions expression ASTs,
including imported configuration, and adds them to the token validation list.
Checks secret metadata and bounded existing-run evidence, not secret values.
Custom token diagnostics reuse health's failure-first inventory and inspect
one representative per workflow, or its latest completed run when no failure
is listed. Available custom credentials take precedence within the budget.
Replace implicated tokens securely.
Never use the gh auth login OAuth token as a workflow credential, run
gh auth token, or copy CLI credentials into Actions secrets.

In a local checkout, also checks workflows using safe-outputs.assign-to-agent
for an available PAT secret. Reports PAT creation and repository secret setup
links when configuration is missing. GitHub App installation tokens cannot
assign Copilot. Stored secret values, expiry, and permissions cannot be verified.

Also samples up to five completed runs per assignment workflow from the past
seven days, inspecting assignment handler logs for confirmed assignments and
credential failures. Successful run conclusions and suppressed errors are not
proof of assignment. Unavailable logs and absent evidence are reported explicitly.

When running inside a GitHub Enterprise checkout and GH_HOST is unset, doctor
auto-detects the host from the git remote. Outside a checkout, authenticate with
gh auth login --hostname <host> and set GH_HOST=<host> so repository diagnostics
target the correct host.`

func NewDoctorCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Run diagnostics to verify CLI authentication and repository setup",
		Long:  doctorCommandDescription,
		Example: `  gh aw doctor
  gh aw doctor --json
  gh aw doctor --repo github/gh-aw
  gh aw doctor --repo github/gh-aw --json
  gh aw doctor --repo github/gh-aw --checkout-dir ./gh-aw --require-owner-type org`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, _ := cmd.Flags().GetString("repo")
			jsonOutput, _ := cmd.Flags().GetBool("json")
			dir, _ := cmd.Flags().GetString("dir")
			checkoutDir, _ := cmd.Flags().GetString("checkout-dir")
			if dir != "" && checkoutDir != "" && dir != checkoutDir {
				return errors.New("--checkout-dir and deprecated --dir cannot specify different paths")
			}
			if checkoutDir != "" {
				dir = checkoutDir
			}
			requireOwnerType, _ := cmd.Flags().GetString("require-owner-type")
			verbose, _ := cmd.Flags().GetBool("verbose")

			if repo == "" {
				if cmd.Flags().Changed("dir") || cmd.Flags().Changed("checkout-dir") || cmd.Flags().Changed("require-owner-type") {
					return errors.New("--checkout-dir (formerly --dir) and --require-owner-type require --repo")
				}

				doctorCommandLog.Print("Running authentication diagnostics (no --repo provided)")
				return runDoctorSetupAuth(SetupAuthOptions{Ctx: cmd.Context(), JSON: jsonOutput, CheckAgentAssignment: true})
			}

			doctorCommandLog.Printf("Running repository diagnostics for %q (require-owner-type=%q)", repo, requireOwnerType)
			return runDoctorSetupRepositoryCheck(SetupRepositoryCheckOptions{
				Ctx:                  cmd.Context(),
				Repo:                 repo,
				Dir:                  dir,
				RequireOwnerType:     requireOwnerType,
				Verbose:              verbose,
				JSON:                 jsonOutput,
				CheckAgentAssignment: true,
			})
		},
	}

	cmd.Flags().StringP("repo", "r", "", repoNoHostUsage)
	cmd.Flags().String("checkout-dir", "", "Checkout directory to inspect (defaults to the repo name)")
	cmd.Flags().StringP("dir", "d", "", "Deprecated alias for --checkout-dir")
	_ = cmd.Flags().MarkDeprecated("dir", "use --checkout-dir instead")
	cmd.Flags().String("require-owner-type", "any", "Require a specific owner type: any, org, or user")
	addJSONFlag(cmd)

	return cmd
}
