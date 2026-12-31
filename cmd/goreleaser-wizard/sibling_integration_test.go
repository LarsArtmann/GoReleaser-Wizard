package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard/generators"
	"github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard/types"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
)

func TestGitHubActionsGeneratesCIWithBuildFlowGate(t *testing.T) {
	t.Chdir(t.TempDir())

	cfg := baseTestProjectConfig()
	cfg.ProjectName = "gate-app"
	cfg.BinaryName = "gate-app"
	cfg.MainPath = "."

	if err := generateGitHubActions(&cfg, quietLogger()); err != nil {
		t.Fatalf("generateGitHubActions() failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("ci.yml not generated: %v", err)
	}

	content := string(data)
	for _, want := range []string{
		"buildflow --build-mode full",
		`BUILDFLOW_TELEMETRY_DISABLED: "true"`,
		types.BuildFlowNixPin,
		"DeterminateSystems/nix-installer-action",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("ci.yml missing %q\n---\n%s", want, content)
		}
	}
}

func TestGitHubActionsReleaseHasBuildFlowAndGoReleaserChecks(t *testing.T) {
	cfg := baseTestProjectConfig()
	cfg.ProjectName = "gate-app"
	cfg.BinaryName = "gate-app"
	cfg.MainPath = "."

	content := renderReleaseWorkflow(t, &cfg)

	for _, want := range []string{
		"buildflow --build-mode full",
		"args: check",
		"goreleaser/goreleaser-action@v6",
		types.BuildFlowNixPin,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("release.yml missing %q\n---\n%s", want, content)
		}
	}
}

func TestGeneratedGitHubWorkflowsPassActionLint(t *testing.T) {
	binary, err := exec.LookPath("actionlint")
	if err != nil {
		t.Skip("actionlint not in PATH")
	}

	t.Chdir(t.TempDir())

	cfg := baseTestProjectConfig()
	cfg.ProjectName = "lint-app"
	cfg.BinaryName = "lint-app"
	cfg.MainPath = "."
	cfg.DockerSupport = domain.DockerSupportBoth
	cfg.DockerRegistry = domain.DockerRegistryGitHub
	cfg.SigningLevel = domain.SigningLevelBasic

	if err := generateGitHubActions(&cfg, quietLogger()); err != nil {
		t.Fatalf("generateGitHubActions() failed: %v", err)
	}

	for _, name := range []string{"ci.yml", "release.yml"} {
		path := filepath.Join(".github", "workflows", name)
		if out, lintErr := exec.Command(binary, path).CombinedOutput(); lintErr != nil {
			t.Errorf("actionlint %s failed: %v\n%s", name, lintErr, out)
		}
	}
}

func TestNixContainerModeSuppressesDockerTemplate(t *testing.T) {
	config := goldenConfig(t, domain.DockerSupportBoth, domain.SigningLevelNone, domain.ProjectTypeWebAPI)
	config.ContainerMode = domain.ContainerModeNixContainer

	goreleaserOutput, err := generators.NewGoReleaserGenerator(config, discardGeneratorLogger{}).
		GeneratePreview(context.Background())
	if err != nil {
		t.Fatalf("goreleaser preview failed: %v", err)
	}

	if strings.Contains(goreleaserOutput, "dockers_v2:") {
		t.Errorf("nix-container mode must not emit dockers_v2:\n%s", goreleaserOutput)
	}

	nixOutput, err := generators.NewNixContainerGenerator(config, discardGeneratorLogger{}).
		GeneratePreview(context.Background())
	if err != nil {
		t.Fatalf("nix container preview failed: %v", err)
	}

	for _, want := range []string{"container = {", "enable = true;", "imageName = \"", "exposedPorts = [ \"8080/tcp\" ];"} {
		if !strings.Contains(nixOutput, want) {
			t.Errorf("nix container snippet missing %q\n---\n%s", want, nixOutput)
		}
	}
}

func TestNixContainerJobWritesSnippetNotDockerfile(t *testing.T) {
	t.Chdir(t.TempDir())

	cfg := baseTestProjectConfig()
	cfg.ProjectName = "nix-app"
	cfg.BinaryName = "nix-app"
	cfg.MainPath = "."
	cfg.DockerSupport = domain.DockerSupportBoth
	cfg.DockerRegistry = domain.DockerRegistryGitHub
	cfg.ContainerMode = domain.ContainerModeNixContainer

	job := NewDockerfileGenerationJob(&cfg, false, quietLogger())
	if err := job.Execute(context.Background()); err != nil {
		t.Fatalf("Execute() failed: %v", err)
	}

	if _, err := os.Stat("Dockerfile"); !os.IsNotExist(err) {
		t.Error("nix-container mode must not write Dockerfile")
	}

	data, err := os.ReadFile("nix/container.nix")
	if err != nil {
		t.Fatalf("nix/container.nix not written: %v", err)
	}

	if !strings.Contains(string(data), "enable = true;") {
		t.Errorf("nix/container.nix missing container enable block:\n%s", data)
	}

	if err := job.Rollback(context.Background()); err != nil {
		t.Fatalf("Rollback() failed: %v", err)
	}

	if _, err := os.Stat("nix/container.nix"); !os.IsNotExist(err) {
		t.Error("Rollback must remove nix/container.nix")
	}
}
