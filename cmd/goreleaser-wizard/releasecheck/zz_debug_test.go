package releasecheck

import (
	"strings"
	"testing"
)

func TestDebugSection(t *testing.T) {
	lines := strings.Split("## [Unreleased]\n\n### Added\n\n- a\n", "\n")
	start, end, version, header := findReleaseSection(lines)
	t.Logf("start=%d end=%d version=%q header=%q lines=%q", start, end, version, header, lines)
	t.Logf("hasBullet=%v", hasBullet(lines[start+1:end]))
	t.Logf("match=%v", versionHeaderPattern.FindStringSubmatch("## [Unreleased]"))
}
