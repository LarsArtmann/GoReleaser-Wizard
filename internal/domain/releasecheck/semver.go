package releasecheck

import (
	"fmt"
	"regexp"
	"strconv"
)

// Version is a semantic version without build metadata.
type Version struct {
	Major int
	Minor int
	Patch int
	Pre   string
}

var versionPattern = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?`)

// ParseVersion reads the last `vX.Y.Z` triple in a tag or version string, so
// prefixed tags such as `charts/echarts/v1.28.0` resolve like plain ones.
func ParseVersion(raw string) (Version, error) {
	matches := versionPattern.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		return Version{}, fmt.Errorf("%q is not a semantic version", raw)
	}

	match := matches[len(matches)-1]

	version := Version{Pre: match[4]}
	for index, target := range []*int{&version.Major, &version.Minor, &version.Patch} {
		value, err := strconv.Atoi(match[index+1])
		if err != nil {
			return Version{}, fmt.Errorf("parse %q: %w", raw, err)
		}

		*target = value
	}

	return version, nil
}

// String renders the version with a leading `v`.
func (v Version) String() string {
	return "v" + strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch) + v.Pre
}

// IsPreRelease reports whether the project has not reached 1.0 yet.
func (v Version) IsPreRelease() bool {
	return v.Major == 0
}

// Next applies a bump. An unknown bump returns the version unchanged, as a
// `none` bump does.
func (v Version) Next(bump Bump) Version {
	next := v
	next.Pre = ""

	switch bump {
	case BumpMajor:
		next.Major++
		next.Minor = 0
		next.Patch = 0
	case BumpMinor:
		next.Minor++
		next.Patch = 0
	case BumpPatch:
		next.Patch++
	case BumpNone:
	}

	return next
}
