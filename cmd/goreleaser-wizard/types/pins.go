package types

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
)

var buildFlowPinOverride string

// SetBuildFlowPinOverride sets an explicit BuildFlow flake pin, taking
// precedence over repo flake.lock resolution and the compiled constant. Used
// by --buildflow-pin.
func SetBuildFlowPinOverride(pin string) {
	buildFlowPinOverride = pin
}

// BuildFlowPinForRepo resolves the BuildFlow flake pin for a target repo: an
// explicit --buildflow-pin override wins, then a BuildFlow input recorded in
// the repo's flake.lock, then the compiled BuildFlowNixPin constant.
func BuildFlowPinForRepo(repoDir string) string {
	if buildFlowPinOverride != "" {
		return buildFlowPinOverride
	}

	if pin := buildFlowPinFromFlakeLock(repoDir); pin != "" {
		return pin
	}

	return BuildFlowNixPin
}

type flakeLockJSON struct {
	Nodes map[string]struct {
		Locked struct {
			Rev string `json:"rev"`
		} `json:"locked"`
		Original struct {
			Owner string `json:"owner"`
			Repo  string `json:"repo"`
		} `json:"original"`
	} `json:"nodes"`
}

func buildFlowPinFromFlakeLock(repoDir string) string {
	data, err := os.ReadFile(filepath.Join(repoDir, "flake.lock"))
	if err != nil {
		return ""
	}

	var lock flakeLockJSON
	if unmarshalErr := json.Unmarshal(data, &lock); unmarshalErr != nil {
		return ""
	}

	for name, node := range lock.Nodes {
		if node.Locked.Rev == "" {
			continue
		}

		owner := strings.ToLower(node.Original.Owner)
		repo := strings.ToLower(node.Original.Repo)
		isBuildFlow := owner == "larsartmann" && repo == "buildflow"
		isNamed := strings.EqualFold(name, "buildflow")

		if isBuildFlow || isNamed {
			return "github:LarsArtmann/BuildFlow/" + node.Locked.Rev
		}
	}

	return ""
}
