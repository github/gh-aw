//go:build !integration

package main

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestCompileSBOMFlag(t *testing.T) {
	t.Parallel()
	flag := compileCmd.Flags().Lookup("sbom")
	if flag == nil || flag.DefValue != "false" {
		t.Fatal("expected --sbom to default to false")
	}
	for _, enabled := range []bool{false, true} {
		cmd := &cobra.Command{}
		cmd.Flags().Bool("sbom", enabled, "")
		config := getCompileCmdOptions(cmd)
		if got := config.toCompileConfig(nil).SBOM; got != enabled {
			t.Fatalf("expected SBOM=%t, got %t", enabled, got)
		}
	}
}
