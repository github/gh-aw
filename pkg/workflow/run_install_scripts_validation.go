// This file implements run-install-scripts validation for agentic workflows.
//
// # Run Scripts
//
// By default, generated Node.js runtime and engine npm installs disable scripts
// using NPM_CONFIG_IGNORE_SCRIPTS for global installs or --ignore-scripts for local
// installs to prevent pre/post install scripts from executing. This is a supply
// chain security measure: malicious packages can use install hooks to exfiltrate
// secrets or corrupt the runner environment.
//
// Users can opt in to install scripts by setting runtimes.node.run-install-scripts: true
// in their workflow frontmatter. This emits a security warning in non-strict mode and
// is rejected as an error in strict mode.
//
// # Script Suppression (by package manager)
//
//   - npm: NPM_CONFIG_IGNORE_SCRIPTS (global installs) / --ignore-scripts (local installs)
//   - yarn / pnpm: --ignore-scripts
//   - pip / uv: no pre/post install lifecycle scripts (N/A)
//   - go / gem / bundle / dotnet / elixir / haskell / java / ruby: N/A
//
// # Configuration
//
// Per-runtime (node only, since it is the only runtime that generates install commands):
//
//	runtimes:
//	  node:
//	    run-install-scripts: true

package workflow

import (
	"fmt"
	"os"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
)

var runInstallScriptsLog = logger.New("workflow:run_install_scripts_validation")

// validateRunInstallScripts emits a warning (non-strict mode) or returns an error (strict mode)
// when run-install-scripts is enabled in the workflow. This alerts users to the supply chain
// attack risk introduced by allowing npm pre/post install scripts.
func (c *Compiler) validateRunInstallScripts(workflowData *WorkflowData) error {
	if !workflowData.Slices.Runtimes.RunInstallScripts {
		runInstallScriptsLog.Print("run-install-scripts not enabled, skipping validation")
		return nil
	}

	runInstallScriptsLog.Print("run-install-scripts is enabled, emitting supply chain warning")

	warningMsg := "run-install-scripts: true is set – npm pre/post install scripts will execute during package installation. " +
		"This is a supply chain security risk: malicious or compromised packages can use install hooks to " +
		"exfiltrate secrets or tamper with the runner environment. " +
		"Remove run-install-scripts: true unless you fully trust all installed packages and their transitive dependencies."

	if c.effectiveStrictMode() {
		return fmt.Errorf("strict mode: %s", warningMsg)
	}

	fmt.Fprintln(os.Stderr, console.FormatWarningMessage(warningMsg))
	c.IncrementWarningCount()
	return nil
}
