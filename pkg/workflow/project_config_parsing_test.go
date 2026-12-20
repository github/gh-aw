//go:build !integration

package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
)

var testLog = logger.New("workflow:test")
