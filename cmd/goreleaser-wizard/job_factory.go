package main

import (
	"charm.land/log/v2"
)

type JobFactory struct {
	logger *log.Logger
}

// NewJobFactory creates a new job factory.
func NewJobFactory(logger *log.Logger) *JobFactory {
	return &JobFactory{
		logger: logger,
	}
}

// CreateFullWizardJobs creates all jobs for a complete wizard operation.
func (jf *JobFactory) CreateFullWizardJobs(config *ProjectConfig, force bool) []Job {
	var jobs []Job

	// Add project validation job
	jobs = append(jobs, NewProjectValidationJob(".", jf.logger))

	// Fail before writing anything if a target artifact already exists
	jobs = append(jobs,
		NewGenerationPreflightJob(force, generationTargets(config, true), jf.logger))

	// Add dependency check job
	dependencies := []string{"go"}
	if config.GetDockerEnabled() && !config.ContainerMode.IsNix() {
		dependencies = append(dependencies, "docker")
	}

	if config.SigningLevel.RequiresCosign() {
		dependencies = append(dependencies, "cosign")
	}

	jobs = append(jobs, NewDependencyCheckJob(dependencies, jf.logger))

	// Add config generation job
	jobs = append(jobs, NewConfigGenerationJob(config, force, jf.logger))

	// Add GitHub Actions generation job (skipped for forgejo/none providers)
	if config.GetGenerateActions() && config.CIProvider.GeneratesGitHubWorkflows() {
		jobs = append(jobs, NewGitHubActionsGenerationJob(config, jf.logger))
	}

	// Add Forgejo Actions generation job
	if config.ShouldGenerateForgejoWorkflows() {
		jobs = append(jobs, NewForgejoWorkflowsGenerationJob(config, jf.logger))
	}

	// Add Dockerfile generation job when Docker support is enabled
	jobs = append(jobs, jf.dockerfileJobs(config, force)...)

	return jobs
}

// dockerfileJobs returns the Dockerfile generation job when Docker support is enabled,
// so the config-only path generates a Dockerfile its config can actually release.
func (jf *JobFactory) dockerfileJobs(config *ProjectConfig, force bool) []Job {
	if !config.DockerSupport.IsEnabled() {
		return nil
	}

	return []Job{NewDockerfileGenerationJob(config, force, jf.logger)}
}

// CreateConfigOnlyJobs creates jobs for config generation only.
func (jf *JobFactory) CreateConfigOnlyJobs(config *ProjectConfig, force bool) []Job {
	jobs := make([]Job, 0, 4)
	jobs = append(jobs,
		NewProjectValidationJob(".", jf.logger),
		NewGenerationPreflightJob(force, generationTargets(config, false), jf.logger),
		NewConfigGenerationJob(config, force, jf.logger),
	)
	jobs = append(jobs, jf.dockerfileJobs(config, force)...)

	return jobs
}

// CreateValidationOnlyJob creates a validation-only job.
func (jf *JobFactory) CreateValidationOnlyJob(projectDir string) *ProjectValidationJob {
	return NewProjectValidationJob(projectDir, jf.logger)
}
