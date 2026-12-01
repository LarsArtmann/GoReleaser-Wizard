package main

const exitCodeWarnings = 2

// ValidationResults holds all validation results.
type ValidationResults struct {
	ConfigExists    bool
	ConfigValid     bool
	ActionsExists   bool
	ActionsValid    bool
	ProjectValid    bool
	GoReleaserFound bool
	Errors          []*DomainError
	Warnings        []*DomainError
	Recommendations []string
}

// AddError records a validation error.
func (vr *ValidationResults) AddError(err *DomainError) {
	vr.Errors = append(vr.Errors, err)
}

// FailProject records a project-structure error and marks the project invalid.
func (vr *ValidationResults) FailProject(err *DomainError) {
	vr.AddError(err)
	vr.ProjectValid = false
}

// AddWarning records a validation warning.
func (vr *ValidationResults) AddWarning(warning *DomainError) {
	vr.Warnings = append(vr.Warnings, warning)
}

// GetExitCode returns appropriate exit code.
func (vr *ValidationResults) GetExitCode() int {
	if len(vr.Errors) > 0 {
		return 1
	}

	if len(vr.Warnings) > 0 {
		return exitCodeWarnings
	}

	return 0
}
