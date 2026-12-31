package main

import (
	"context"
	"os"
	"os/exec"
	"time"

	yaml "go.yaml.in/yaml/v3"
)

// validateWorkflowContent validates a generated workflow. It prefers
// actionlint (the fleet's authoritative workflow linter) and falls back to a
// YAML structure check when actionlint is not installed; the old substring
// check accepted any comment containing "on:".
func validateWorkflowContent(workflowPath string, results *ValidationResults) error {
	data, err := os.ReadFile(workflowPath)
	if err != nil {
		return NewSystemError(
			"FILE_READ_FAILED",
			"Failed to read workflow file",
			"Cannot read "+workflowPath,
			err,
		)
	}

	if binary, lookErr := exec.LookPath("actionlint"); lookErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if output, lintErr := exec.CommandContext(ctx, binary, workflowPath).CombinedOutput(); lintErr != nil {
			results.AddError(NewValidationError(
				"INVALID_WORKFLOW",
				"Workflow validation failed",
				string(output),
			).WithContext(workflowPath))

			return nil
		}

		return nil
	}

	var parsed map[string]any
	if unmarshalErr := yaml.Unmarshal(data, &parsed); unmarshalErr != nil {
		results.AddError(NewValidationError(
			"INVALID_WORKFLOW",
			"Workflow is not valid YAML",
			unmarshalErr.Error(),
		).WithContext(workflowPath))

		return nil
	}

	for _, element := range []string{"name", "on", "jobs"} {
		if _, ok := parsed[element]; !ok {
			results.AddWarning(NewTemplateError(
				"TEMPLATE_EXECUTION_FAILED",
				"Missing workflow element",
				"Workflow missing required top-level element: "+element,
			).WithContext(workflowPath))
		}
	}

	return nil
}
