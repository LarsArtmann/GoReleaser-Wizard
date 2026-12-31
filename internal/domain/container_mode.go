package domain

import "strings"

// ContainerMode selects how a Docker-enabled project ships its image:
// goreleaser-dockerfile (legacy: Dockerfile + GoReleaser dockers_v2) or
// nix-container (go-standard container option via go-nix-helpers, nix2container).
type ContainerMode string

const (
	// ContainerModeDockerfile is the legacy hand-written Dockerfile path.
	ContainerModeDockerfile ContainerMode = "goreleaser-dockerfile"
	// ContainerModeNixContainer emits the go-standard container option block
	// and suppresses Dockerfile / dockers_v2.
	ContainerModeNixContainer ContainerMode = "nix-container"
)

// IsValid returns true for a known mode (empty means the legacy default).
func (m ContainerMode) IsValid() bool {
	return m == "" || m == ContainerModeDockerfile || m == ContainerModeNixContainer
}

// IsNix reports whether the go-standard nix2container path is selected.
func (m ContainerMode) IsNix() bool {
	return m == ContainerModeNixContainer
}

// String returns a human-readable label.
func (m ContainerMode) String() string {
	switch m {
	case ContainerModeNixContainer:
		return "Nix container (go-standard)"
	case ContainerModeDockerfile, "":
		return "GoReleaser Dockerfile"
	default:
		return string(m)
	}
}

// ConvertToContainerMode parses a flag value, defaulting to the legacy mode.
func ConvertToContainerMode(value string) ContainerMode {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case string(ContainerModeNixContainer):
		return ContainerModeNixContainer
	case string(ContainerModeDockerfile), "":
		return ContainerModeDockerfile
	default:
		return ContainerModeDockerfile
	}
}
