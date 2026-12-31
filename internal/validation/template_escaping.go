package validation

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Precompiled regex patterns for validation.
var (
	shellMetacharPattern = regexp.MustCompile(`[;&|<>$\(\)\{\}\[\]\*?]`)
	pathTraversalPattern = regexp.MustCompile(`\.\.[/\\]`)
)

// SanitizeInput sanitizes user input by removing dangerous characters.
func SanitizeInput(input string) string {
	if input == "" {
		return ""
	}

	// Trim whitespace
	input = strings.TrimSpace(input)

	// Remove null bytes and control characters
	input = strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return -1
		}

		return r
	}, input)

	return input
}

// sanitizeOr sanitizes value, or returns emptyValue unchanged when value is empty.
func sanitizeOr(value, emptyValue string) string {
	if value == "" {
		return emptyValue
	}

	return SanitizeInput(value)
}

// TemplateEscaper provides secure escaping for different output formats.
type TemplateEscaper struct{}

// NewTemplateEscaper creates a new template escaper.
func NewTemplateEscaper() *TemplateEscaper {
	return &TemplateEscaper{}
}

// EscapeYAML escapes values for safe YAML output.
func (te *TemplateEscaper) EscapeYAML(value string) string {
	value = sanitizeOr(value, "")

	// YAML escaping rules - remove the premature escaping

	// For multi-line strings, use YAML literal block style if needed
	if strings.Contains(value, "\n") {
		// Check if it needs literal block style
		if strings.ContainsAny(value, ":{}[],&*#?|-<>'\"%@`") {
			return "|-\n" + te.indentYAMLLines(value)
		}

		return "|-\n" + te.indentYAMLLines(value)
	}

	// For single line, check if it needs quoting
	if strings.ContainsAny(value, ":{}[],&*#?|-<>'\"%@`") ||
		strings.HasPrefix(value, " ") || strings.HasSuffix(value, " ") ||
		strings.HasPrefix(value, "!") || strings.HasPrefix(value, "&") ||
		looksLikeNumber(value) {
		return fmt.Sprintf("'%s'", strings.ReplaceAll(value, "'", "''"))
	}

	return value
}

// EscapeShell escapes values for safe shell command usage.
func (te *TemplateEscaper) EscapeShell(value string) string {
	if value == "" {
		return ""
	}

	value = sanitizeOr(value, "")

	// Check for dangerous shell patterns
	if containsShellInjection(value) {
		return "" // Don't escape potentially dangerous values
	}

	// Basic shell escaping for POSIX shells
	value = strings.ReplaceAll(value, "'", "''")

	// Wrap in single quotes for maximum safety
	return fmt.Sprintf("'%s'", value)
}

// EscapeGitHubActions escapes values for GitHub Actions workflow files.
func (te *TemplateEscaper) EscapeGitHubActions(value string) string {
	value = sanitizeOr(value, "")

	// GitHub Actions YAML escaping
	value = te.EscapeYAML(value)

	// Additional GitHub Actions specific escaping
	if strings.Contains(value, "${{") {
		// Escape GitHub Actions expression syntax
		value = strings.ReplaceAll(value, "${{", "${{ '' }}${{")
	}

	return value
}

// EscapeJSON escapes values for JSON output.
func (te *TemplateEscaper) EscapeJSON(value string) string {
	if value == "" {
		return `""`
	}

	value = sanitizeOr(value, `""`)

	// JSON escaping
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	value = strings.ReplaceAll(value, "\r", `\r`)
	value = strings.ReplaceAll(value, "\t", `\t`)

	return fmt.Sprintf(`"%s"`, value)
}

// EscapeDockerLabel escapes values for Docker labels.
func (te *TemplateEscaper) EscapeDockerLabel(value string) string {
	value = sanitizeOr(value, "")

	// Docker labels have specific restrictions
	// Must match pattern: [a-zA-Z0-9._-]+
	if !isValidDockerLabel(value) {
		// Sanitize to valid characters only
		var result strings.Builder

		for _, r := range value {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
				(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				result.WriteRune(r)
			} else {
				result.WriteRune('-') // Replace invalid chars with dash
			}
		}

		value = result.String()
	}

	// Ensure it doesn't start with digit, dot, or dash
	if len(value) > 0 && (value[0] >= '0' && value[0] <= '9' ||
		value[0] == '.' || value[0] == '-') {
		value = "label-" + value
	}

	return value
}

// ValidateTemplateContent validates generated content for security.
func (te *TemplateEscaper) ValidateTemplateContent(content, templateType string) error {
	// Check for injection patterns
	dangerousPatterns := []string{
		"<script",
		"javascript:",
		"vbscript:",
		"onload=",
		"onerror=",
		"onclick=",
		"${{",
		"${SCRIPT",
		"<%",
		"<%=",
		"`", // Backticks for command substitution
		"$(",
		";rm",
		"|rm",
		"&&rm",
		"||rm",
	}

	lowerContent := strings.ToLower(content)
	for _, pattern := range dangerousPatterns {
		if strings.Contains(lowerContent, pattern) {
			return fmt.Errorf(
				"templateType=%s contains dangerous pattern %q in content len=%d: %w",
				templateType,
				pattern,
				len(content),
				errors.New("validation failed"),
			)
		}
	}

	// Type-specific validations
	switch templateType {
	case "yaml":
		if te.containsYAMLInjection(content) {
			return fmt.Errorf(
				"templateType=%s contains YAML injection in content len=%d: %w",
				templateType,
				len(content),
				errors.New("validation failed"),
			)
		}
	case "shell":
		if containsShellInjection(content) {
			return fmt.Errorf(
				"templateType=%s contains shell injection in content len=%d: %w",
				templateType,
				len(content),
				errors.New("validation failed"),
			)
		}
	case "github-actions":
		if te.containsGitHubActionsInjection(content) {
			return fmt.Errorf(
				"templateType=%s contains GitHub Actions injection in content len=%d: %w",
				templateType,
				len(content),
				errors.New("validation failed"),
			)
		}
	}

	return nil
}

// Helper functions

func (te *TemplateEscaper) indentYAMLLines(value string) string {
	lines := strings.Split(value, "\n")

	var result strings.Builder

	for i, line := range lines {
		if i > 0 {
			result.WriteString("  ") // 2 spaces for YAML continuation
		}

		result.WriteString(line)

		if i < len(lines)-1 {
			result.WriteString("\n")
		}
	}

	return result.String()
}

func looksLikeNumber(value string) bool {
	if value == "" {
		return false
	}

	// Check if it's a number (which would need quoting in YAML)
	hasDigits := false

	for _, r := range value {
		if r >= '0' && r <= '9' {
			hasDigits = true
		} else if r != '.' && r != '-' && r != '+' && r != 'e' && r != 'E' {
			return false
		}
	}

	return hasDigits
}

func containsShellInjection(value string) bool {
	return containsInjectionPattern(value, []string{
		";", "|", "&", "<", ">", "`", "$(", "${",
		"rm ", "del ", "format ", "shutdown", "reboot",
		">/dev/", "</dev/", "2>&1",
	})
}

func isValidDockerLabel(value string) bool {
	if value == "" {
		return false
	}

	// Docker label validation regex pattern
	dockerLabelPattern := regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

	return dockerLabelPattern.MatchString(value)
}

func containsInjectionPattern(content string, patterns []string) bool {
	lowerContent := strings.ToLower(content)
	for _, pattern := range patterns {
		if strings.Contains(lowerContent, pattern) {
			return true
		}
	}

	return false
}

func (te *TemplateEscaper) containsYAMLInjection(content string) bool {
	return containsInjectionPattern(content, []string{
		"!!", "!!map", "!!seq", "!!str", "!!int",
		"anchor:", "alias:", "<<:", "&", "*",
	})
}

func (te *TemplateEscaper) containsGitHubActionsInjection(content string) bool {
	return containsInjectionPattern(content, []string{
		"${{", "::set-output", "::add-path", "::error", "::warning",
		"$GITHUB_", "github.token", "secrets.",
	})
}
