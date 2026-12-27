package actionpins

import (
	"fmt"
	"os"

	"github.com/github/gh-aw/pkg/console"
)

// WarnOnce reports a pin warning the first time key is seen.
func (c *PinContext) WarnOnce(key, msg string) {
	c.emitOnce(key, msg, console.FormatWarningMessage)
}

func (c *PinContext) emitOnce(key, msg string, format func(string) string) {
	if c.Warnings == nil {
		c.Warnings = make(map[string]struct{})
	}
	if _, exists := c.Warnings[key]; exists {
		actionPinsLog.Printf("Suppressing duplicate message for key=%s", key)
		return
	}
	actionPinsLog.Printf("Emitting message for key=%s", key)
	c.Warnings[key] = struct{}{}
	if c.EmitWarning != nil {
		c.EmitWarning(key, format(msg))
		return
	}
	fmt.Fprintln(os.Stderr, format(msg))
}
