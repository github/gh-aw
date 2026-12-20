//go:build !integration

package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
)

// testScaffoldConfig is a minimal config type used only in scaffold helper tests.
type testScaffoldConfig struct {
	Name    string   `yaml:"name,omitempty"`
	Allowed []string `yaml:"allowed,omitempty"`
}

var testScaffoldLog = logger.New("workflow:test_scaffold")
