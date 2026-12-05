package parser

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var inlineSkillLog = logger.New("parser:inline_skill_extractor")

var validInlineSkillFrontmatterFields = map[string]bool{
	"description": true,
}

func ValidateInlineSkillsFrontmatter(markdown string) []string {
	var body string
	if parsed, err := ExtractFrontmatterFromContent(markdown); err == nil {
		body = parsed.Markdown
	} else {
		body = markdown
	}
	return ValidateInlineSkillsInBody(body)
}

func ValidateInlineSkillsInBody(body string) []string {
	_, skills, err := ExtractInlineSkills(body)
	if err != nil {
		return []string{fmt.Sprintf("could not extract inline skills: %v", err)}
	}
	if len(skills) == 0 {
		return nil
	}

	var warnings []string
	for _, skill := range skills {
		warnings = append(warnings, validateInlineSkillFrontmatterFields(skill)...)
	}
	return warnings
}

func validateInlineSkillFrontmatterFields(skill InlineSkill) []string {
	parsed, err := ExtractFrontmatterFromContent(skill.Content)
	if err != nil {
		return []string{fmt.Sprintf("skill %q: could not parse frontmatter: %v", skill.Name, err)}
	}
	if len(parsed.Frontmatter) == 0 {
		return nil
	}

	var unknown []string
	for key := range parsed.Frontmatter {
		if !validInlineSkillFrontmatterFields[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return nil
	}

	slices.Sort(unknown)
	return []string{fmt.Sprintf(
		"skill %q: unknown frontmatter field(s): %s (valid fields: description)",
		skill.Name, strings.Join(unknown, ", "),
	)}
}

type InlineSkill struct {
	Name    string
	Content string
}

var inlineSkillSeparatorRegex = regexp.MustCompile("(?m)^##[ \t]+skill:[ \t]+`([a-z][a-z0-9_-]*)`[ \t]*$")

// inlineSkillBoundaryRegex is applied to a substring that starts at an implicit
// H2 boundary. Keep it start-anchored without multiline mode or capture groups
// so it only recognizes a skill marker exactly at that boundary.
var inlineSkillBoundaryRegex = regexp.MustCompile("^##[ \t]+skill:[ \t]+`[a-z][a-z0-9_-]*`[ \t]*(?:\n|$)")

// inlineSkillEndRegex matches the optional explicit end marker for an inline
// skill block: "## end skill: `name`". It mirrors the start marker's name
// rules. When present, it closes the skill block exactly at that heading
// instead of at the next H2 heading or EOF.
var inlineSkillEndRegex = regexp.MustCompile("(?m)^##[ \t]+end[ \t]+skill:[ \t]+`([a-z][a-z0-9_-]*)`[ \t]*$")

func ExtractInlineSkills(markdown string) (mainMarkdown string, skills []InlineSkill, err error) {
	inlineSkillLog.Printf("Extracting inline skills from markdown (length: %d)", len(markdown))
	allStarts := inlineSkillSeparatorRegex.FindAllStringSubmatchIndex(markdown, -1)
	if len(allStarts) == 0 {
		if err := validateNoInlineSectionEndMarkers(markdown, inlineSkillEndRegex); err != nil {
			return "", nil, fmt.Errorf("inline skill end marker should reference a valid skill name: %w", err)
		}
		inlineSkillLog.Print("No inline skill markers found")
		return markdown, nil, nil
	}

	inlineSkillLog.Printf("Found %d inline skill marker(s)", len(allStarts))
	if err := validateUniqueInlineSkillNames(markdown, allStarts); err != nil {
		return "", nil, err
	}

	mainMarkdown, skills, err = extractInlineSections(markdown, allStarts, inlineSkillEndRegex, subAgentBoundaryRegex, func(name, content string) InlineSkill {
		inlineSkillLog.Printf("Extracted inline skill %q (content length: %d)", name, len(content))
		return InlineSkill{Name: name, Content: content}
	})
	if err != nil {
		return "", nil, fmt.Errorf("inline skill end marker should reference a valid skill name: %w", err)
	}
	inlineSkillLog.Printf("Extraction complete: %d skill(s), main markdown length: %d", len(skills), len(mainMarkdown))
	return mainMarkdown, skills, nil
}

func validateUniqueInlineSkillNames(markdown string, allStarts [][]int) error {
	return validateUniqueInlineSectionNames(markdown, allStarts, func(name string) error {
		inlineSkillLog.Printf("Duplicate inline skill name: %q", name)
		return NewValidationError(
			"skills",
			name,
			"duplicate name already defined",
			fmt.Sprintf("Rename one of the duplicate skills or remove the extra `%s` definition.", name),
		)
	})
}
