package generators

import (
	"context"
	"os"
	"path/filepath"

	"github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard/templates"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
)

// nixContainerFilename is the generated go-standard container option snippet.
const nixContainerFilename = "nix/container.nix"

// NixContainerTemplateData is the typed data for the go-standard container
// option block.
type NixContainerTemplateData struct {
	ProjectName string
	ImageName   string
	ExposePort  string
}

// NixContainerGenerator writes the go-standard `container` option block for
// containerMode=nix-container, replacing Dockerfile + GoReleaser dockers_v2.
type NixContainerGenerator struct {
	templateData *NixContainerTemplateData
	logger       Logger
}

// NewNixContainerGenerator creates a new generator.
func NewNixContainerGenerator(config *domain.SafeProjectConfig, logger Logger) *NixContainerGenerator {
	return &NixContainerGenerator{
		templateData: createNixContainerTemplateData(config),
		logger:       logger,
	}
}

func createNixContainerTemplateData(config *domain.SafeProjectConfig) *NixContainerTemplateData {
	data := &NixContainerTemplateData{
		ProjectName: config.ProjectName,
		ImageName:   config.DockerRegistry.GetURL() + "/" + config.GetDockerImageName(),
	}

	if config.ProjectType == domain.ProjectTypeWebAPI {
		data.ExposePort = webAPIExposePort
	}

	return data
}

// Generate writes nix/container.nix.
func (g *NixContainerGenerator) Generate(ctx context.Context) error {
	if err := CheckContext(ctx); err != nil {
		return err
	}

	output, err := GenerateTemplate(
		ctx,
		g.logger,
		"nix-container",
		templates.NixContainerTemplate,
		"Generating nix container option",
		g.templateData,
	)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(nixContainerFilename), directoryPermission); err != nil {
		return WrapFileError(err, "Failed to create nix directory")
	}

	if err := WriteFile(nixContainerFilename, output, filePermission); err != nil {
		return WrapFileError(err, "Failed to write nix container option")
	}

	g.logger.Info("Nix container option generated successfully", "path", nixContainerFilename)

	return nil
}

// ValidateTemplate validates the nix container template.
func (g *NixContainerGenerator) ValidateTemplate() error {
	return ValidateTemplate("nix-container", templates.NixContainerTemplate)
}

// GeneratePreview renders the template without writing it.
func (g *NixContainerGenerator) GeneratePreview(ctx context.Context) (string, error) {
	return GeneratePreview(
		ctx,
		g.logger,
		"nix-container",
		templates.NixContainerTemplate,
		"Generating nix container option preview",
		g.templateData,
	)
}

// Rollback removes the generated snippet.
func (g *NixContainerGenerator) Rollback(ctx context.Context) error {
	if err := CheckContext(ctx); err != nil {
		return err
	}

	return removeGeneratedFile(
		g.logger,
		nixContainerFilename,
		"Failed to remove nix container option",
		"Removed nix container option",
	)
}

// UpdateConfig refreshes template data.
func (g *NixContainerGenerator) UpdateConfig(config *domain.SafeProjectConfig) {
	g.templateData = createNixContainerTemplateData(config)
}
