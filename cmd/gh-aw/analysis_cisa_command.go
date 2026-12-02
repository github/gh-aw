package main

import "github.com/github/gh-aw/pkg/cli"

func init() {
	command := cli.NewCISACommand()
	command.GroupID = "analysis"
	rootCmd.AddCommand(command)
}
