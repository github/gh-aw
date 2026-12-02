package workflow

import (
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/bom"
	"go.yaml.in/yaml/v3"
)

// Deliberately recognize only literal package arguments, not arbitrary shell.
var sbomPackageCommand = regexp.MustCompile(`(?m)^[ \t]*(npm (?:install|i)(?: -g| --global)?|npx(?: --yes| -y)?|uvx|(?:python[23]? -m )?pip(?:3)? install|go install)[ \t]+([@A-Za-z0-9_][@A-Za-z0-9_./+~:^=-]*)[ \t]*$`)

func collectSBOMYAML(input *bom.Input, node *yaml.Node) {
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		node = node.Content[0]
	}
	jobs := sbomYAMLField(node, "jobs")
	for i := 1; i < len(jobs.Content); i += 2 {
		job := jobs.Content[i]
		collectSBOMUses(input, sbomYAMLField(job, "uses").Value)
		collectSBOMContainerNode(input, sbomYAMLField(job, "container"))
		services := sbomYAMLField(job, "services")
		for i := 1; i < len(services.Content); i += 2 {
			collectSBOMContainerNode(input, services.Content[i])
		}
		for _, step := range sbomYAMLField(job, "steps").Content {
			uses := sbomYAMLField(step, "uses").Value
			collectSBOMUses(input, uses)
			collectSBOMPackages(input, sbomYAMLField(step, "run").Value)
			if !sbomSetupAction(uses) {
				continue
			}
			with := sbomYAMLField(step, "with")
			for i := 0; i+1 < len(with.Content); i += 2 {
				key, value := with.Content[i].Value, with.Content[i+1]
				switch key {
				case "node-version", "go-version", "python-version", "java-version", "ruby-version", "dotnet-version", "bun-version", "deno-version", "elixir-version", "otp-version", "ghc-version":
					if value.Kind == yaml.ScalarNode && value.Value != "" {
						input.Entries = append(input.Entries, bom.Entry{
							Type: "platform", Name: strings.TrimSuffix(key, "-version"), Version: value.Value,
							Kind: "runtime", State: sbomVersionState(value.Value),
						})
					}
				}
			}
		}
	}
}

func sbomYAMLField(node *yaml.Node, name string) *yaml.Node {
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == name {
				return node.Content[i+1]
			}
		}
	}
	return &yaml.Node{}
}

func collectSBOMUses(input *bom.Input, ref string) {
	if ref == "" {
		return
	}
	if strings.HasPrefix(ref, "docker://") {
		input.Entries = append(input.Entries, sbomContainer(ref))
	} else {
		input.Entries = append(input.Entries, sbomReference(ref, "action", "application"))
	}
}

func collectSBOMContainerNode(input *bom.Input, node *yaml.Node) {
	image := node.Value
	if node.Kind == yaml.MappingNode {
		image = sbomYAMLField(node, "image").Value
	}
	if image != "" {
		input.Entries = append(input.Entries, sbomContainer(image))
	}
}

func sbomSetupAction(ref string) bool {
	repo, _, _ := strings.Cut(ref, "@")
	switch repo {
	case "actions/setup-node", "actions/setup-go", "actions/setup-python", "actions/setup-java", "actions/setup-dotnet",
		"ruby/setup-ruby", "oven-sh/setup-bun", "denoland/setup-deno", "erlef/setup-beam", "haskell-actions/setup":
		return true
	}
	return false
}

func collectSBOMPackages(input *bom.Input, script string) {
	for _, match := range sbomPackageCommand.FindAllStringSubmatch(script, -1) {
		command, spec := match[1], match[2]
		if strings.Contains(spec, "://") {
			continue
		}
		ecosystem := "npm"
		if strings.Contains(command, "pip") || command == "uvx" {
			ecosystem = "pypi"
		} else if command == "go install" {
			ecosystem = "golang"
		}
		name, version := spec, ""
		if ecosystem == "npm" || ecosystem == "golang" {
			if i := strings.LastIndex(spec, "@"); i > 0 {
				name, version = spec[:i], spec[i+1:]
			}
		} else {
			if before, after, ok := strings.Cut(spec, "=="); ok {
				name, version = before, after
			} else if command == "uvx" {
				if i := strings.LastIndex(spec, "@"); i > 0 {
					name, version = spec[:i], spec[i+1:]
				}
			}
		}
		input.Entries = append(input.Entries, bom.Entry{
			Type: "library", Name: name, Version: version, Kind: "package", State: sbomVersionState(version),
			Properties: map[string]string{"gh-aw:ecosystem": ecosystem},
		})
	}
}
