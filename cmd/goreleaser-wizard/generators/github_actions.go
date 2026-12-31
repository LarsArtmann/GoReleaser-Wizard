package generators

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"text/template"

	"github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard/templates"
	"github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard/types"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
)

// GitHubActionsGenerator handles GitHub Actions workflow generation.
type GitHubActionsGenerator struct {
	templateData *types.GitHubActionsTemplateData
	logger       Logger
}

// NewGitHubActionsGenerator creates a new GitHub Actions generator.
func NewGitHubActionsGenerator(
	config *domain.SafeProjectConfig,
	logger Logger,
) *GitHubActionsGenerator {
	return &GitHubActionsGenerator{
		templateData: types.NewGitHubActionsTemplateData(config),
		logger:       logger,
	}
}

// Generate generates GitHub Actions workflow.
func (g *GitHubActionsGenerator) Generate(ctx context.Context) error {
	g.logger.Info("Generating GitHub Actions workflow")

	// Check if GitHub Actions generation is enabled
	if !g.shouldGenerate() {
		g.logger.Info("GitHub Actions generation is disabled, skipping")

		return nil
	}

	if err := CheckContext(ctx); err != nil {
		return err
	}

	workflowDir := filepath.Join(".github", "workflows")
	if err := os.MkdirAll(workflowDir, directoryPermission); err != nil {
		return domain.NewFileError(
			domain.ErrFileOperation,
			"Failed to create workflow directory",
			err.Error(),
		).WithCause(err)
	}

	// Create templates with custom delimiters to avoid GitHub Actions syntax conflict
	for _, file := range []struct {
		name     string
		template string
	}{
		{"ci.yml", templates.GitHubCITemplate},
		{"release.yml", templates.GitHubActionsTemplate},
	} {
		output, renderErr := g.render(file.name, file.template)
		if renderErr != nil {
			return renderErr
		}

		if err := WriteFile(filepath.Join(workflowDir, file.name), output, filePermission); err != nil {
			return domain.NewFileError(
				domain.ErrFileOperation,
				"Failed to write GitHub Actions workflow",
				err.Error(),
			).WithCause(err)
		}
	}

	g.logger.Info("GitHub Actions workflows generated successfully", "dir", workflowDir)

	return nil
}

// render parses and executes one GitHub Actions template with [[ ]] delimiters.
func (g *GitHubActionsGenerator) render(name, templateText string) ([]byte, error) {
	tmpl, err := template.New("github-actions-" + name).Delims("[[", "]]").Parse(templateText)
	if err != nil {
		return nil, domain.NewConfigError(
			domain.ErrTemplateParsing,
			"Failed to parse GitHub Actions template: "+name,
			err.Error(),
		).WithCause(err)
	}

	var output bytes.Buffer
	if err := tmpl.Execute(&output, g.templateData); err != nil {
		return nil, domain.NewConfigError(
			domain.ErrTemplateRendering,
			"Failed to execute GitHub Actions template: "+name,
			err.Error(),
		).WithCause(err)
	}

	return output.Bytes(), nil
}

// shouldGenerate checks if GitHub Actions should be generated.
func (g *GitHubActionsGenerator) shouldGenerate() bool {
	// Check if we have triggers defined
	return len(g.templateData.Triggers) > 0
}

// ValidateTemplate validates both GitHub Actions templates.
func (g *GitHubActionsGenerator) ValidateTemplate() error {
	if err := ValidateTemplateWithDelims("github-actions-ci", "[[", "]]", templates.GitHubCITemplate); err != nil {
		return err
	}

	return ValidateTemplateWithDelims("github-actions", "[[", "]]", templates.GitHubActionsTemplate)
}

// GeneratePreview generates a preview without writing to file.
func (g *GitHubActionsGenerator) GeneratePreview(ctx context.Context) (string, error) {
	// Check if should generate
	if !g.shouldGenerate() {
		return "// GitHub Actions generation is disabled", nil
	}

	return GeneratePreviewWithDelims(
		ctx,
		g.logger,
		"github-actions",
		"[[", "]]",
		templates.GitHubActionsTemplate,
		"Generating GitHub Actions workflow preview",
		g.templateData,
	)
}

// Rollback removes generated GitHub Actions workflow.
func (g *GitHubActionsGenerator) Rollback(ctx context.Context) error {
	g.logger.Info("Rolling back GitHub Actions workflow generation")

	if err := CheckContext(ctx); err != nil {
		return err
	}

	for _, name := range []string{"ci.yml", "release.yml"} {
		workflowPath := filepath.Join(".github", "workflows", name)

		err := removeGeneratedFile(
			g.logger,
			workflowPath,
			"Failed to remove generated workflow",
			"Removed generated workflow",
		)
		if err != nil {
			return err
		}
	}

	removeEmptyDirectories(g.logger, []string{
		filepath.Join(".github", "workflows"),
		".github",
	})

	return nil
}

// UpdateConfig updates the generator configuration.
func (g *GitHubActionsGenerator) UpdateConfig(config *domain.SafeProjectConfig) {
	g.templateData = types.NewGitHubActionsTemplateData(config)
}

// GetWorkflowPath returns the path where workflow will be generated.
func (g *GitHubActionsGenerator) GetWorkflowPath() string {
	return filepath.Join(".github", "workflows", "release.yml")
}
