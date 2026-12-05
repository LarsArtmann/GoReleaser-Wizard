// Package releasecheck runs a release check for one Go repository: it collects
// what changed since the last release, asks TypeSafe's Jev model to judge each
// change, and lets the domain package turn the answers into a verdict.
//
// Code owns everything that can be measured (commit counts, dates, tag
// selection, the changelog split); the model only judges single changes.
package releasecheck

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain/releasecheck"
)

// Limits that keep one request well inside the model's 64k-token request
// context: forty commits and forty changelog bullets cost roughly 12k tokens.
const (
	DefaultMaxChanges = 40
	DefaultMaxEntries = 40

	maxSubjectLength = 240
	maxEntryLength   = 320
	maxDescription   = 400
	maxAreas         = 6
)

// GitRunner runs git inside the repository under check. Tests supply a fake.
type GitRunner interface {
	Run(ctx context.Context, args ...string) (string, error)
}

// CollectOptions configures what a collection reads.
type CollectOptions struct {
	// RepoDir is the repository root.
	RepoDir string
	// Since is the last release tag. Empty picks the newest semantic-version
	// tag reachable from HEAD.
	Since string
	// MaxChanges and MaxEntries cap the two lists sent to the model.
	MaxChanges int
	MaxEntries int
	// Runner and ReadFile exist for tests; nil means git and the real disk.
	Runner   GitRunner
	ReadFile func(path string) ([]byte, error)
	// Today anchors the day count; zero means time.Now.
	Today time.Time
}

// Facts are the numbers code measures around a state. They stay out of the
// state on purpose: the model judges changes, code owns arithmetic.
type Facts struct {
	Repo               string `json:"repo"`
	Tag                string `json:"tag"`
	TagDate            string `json:"tag_date"`
	DaysSinceTag       int    `json:"days_since_tag"`
	TotalCommits       int    `json:"total_commits"`
	NoiseCommits       int    `json:"noise_commits"`
	InformativeCommits int    `json:"informative_commits"`
	ListedChanges      int    `json:"listed_changes"`
	TruncatedChanges   bool   `json:"truncated_changes"`
	ListedEntries      int    `json:"listed_entries"`
	ChangelogSource    string `json:"changelog_source,omitempty"`
}

var (
	noisePattern = regexp.MustCompile(
		`(?i)^(chore: auto-commit|merge (pull request|branch|remote-tracking|remote|tag)|squash and merge)`,
	)
	semverTag  = regexp.MustCompile(`(^|/)v?\d+\.\d+\.\d+$`)
	moduleLine = regexp.MustCompile(`(?m)^module\s+(\S+)`)
)

// execRunner runs the real git binary in the repository.
type execRunner struct{ dir string }

func (r execRunner) Run(ctx context.Context, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", r.dir}, args...)...)

	var stdout, stderr bytes.Buffer

	command.Stdout = &stdout

	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}

	return stdout.String(), nil
}

func gitError(operation string, err error) error {
	return domain.NewGitError(
		domain.ErrGitCommand,
		"Git failed while collecting the unreleased changes",
		operation,
	).WithContext(operation).WithCause(err)
}

// Collect gathers the state and the facts for a repository.
func Collect(ctx context.Context, opts CollectOptions) (releasecheck.State, Facts, error) {
	state := releasecheck.State{}
	facts := Facts{Repo: filepath.Base(filepath.Clean(opts.RepoDir))}

	if opts.MaxChanges <= 0 {
		opts.MaxChanges = DefaultMaxChanges
	}

	if opts.MaxEntries <= 0 {
		opts.MaxEntries = DefaultMaxEntries
	}

	if opts.Runner == nil {
		opts.Runner = execRunner{dir: opts.RepoDir}
	}

	readDir := opts.RepoDir

	if opts.ReadFile == nil {
		opts.ReadFile = os.ReadFile

		// go.mod, README and CHANGELOG live at the repository root, which is
		// not the working directory when the check starts in a subdirectory.
		if top, err := opts.Runner.Run(ctx, "rev-parse", "--show-toplevel"); err == nil {
			readDir = strings.TrimSpace(top)
		}
	}

	if opts.Today.IsZero() {
		opts.Today = time.Now()
	}

	tag := opts.Since
	if tag == "" {
		newest, err := newestTag(ctx, opts.Runner)
		if err != nil {
			return state, facts, err
		}

		tag = newest
	}

	rangeArg := "HEAD"
	if tag != "" {
		rangeArg = tag + "..HEAD"
	}

	totalRaw, err := opts.Runner.Run(ctx, "rev-list", "--count", rangeArg)
	if err != nil {
		return state, facts, gitError("rev-list --count "+rangeArg, err)
	}

	facts.TotalCommits, err = strconv.Atoi(strings.TrimSpace(totalRaw))
	if err != nil {
		return state, facts, gitError("rev-list --count "+rangeArg, err)
	}

	facts.Tag = tag

	if tag != "" {
		tagDate, err := opts.Runner.Run(ctx, "log", "-1", "--format=%cs", tag)
		if err != nil {
			return state, facts, gitError("log -1 "+tag, err)
		}

		facts.TagDate = strings.TrimSpace(tagDate)
		if tagTime, err := time.Parse("2006-01-02", facts.TagDate); err == nil {
			facts.DaysSinceTag = int(opts.Today.Sub(tagTime).Hours() / 24)
		}
	}

	logRaw, err := opts.Runner.Run(ctx, "log", "--no-merges", "--format=@@%h%x09%cs%x09%s", "--name-only", rangeArg)
	if err != nil {
		return state, facts, gitError("log "+rangeArg, err)
	}

	changes := parseLog(logRaw)
	state.Project = projectName(opts.ReadFile, readDir, facts.Repo)
	state.CurrentVersion = tag
	state.Description = readmeDescription(opts.ReadFile, readDir)

	var listed []releasecheck.Change

	for _, change := range changes {
		if noisePattern.MatchString(change.Subject) {
			facts.NoiseCommits++

			continue
		}

		listed = append(listed, change)
	}

	facts.InformativeCommits = len(listed)
	if len(listed) > opts.MaxChanges {
		facts.TruncatedChanges = true
		state.ChangesNote = fmt.Sprintf(
			"changes lists the %d most recent of %d changes since %s",
			opts.MaxChanges,
			len(listed),
			tag,
		)
		listed = listed[:opts.MaxChanges]
	}

	state.Changes = listed
	facts.ListedChanges = len(listed)

	entries, source := changelogEntries(opts.ReadFile, readDir, tag, opts.MaxEntries)
	state.ChangelogEntries = entries
	facts.ListedEntries = len(entries)
	facts.ChangelogSource = source

	return state, facts, nil
}

// newestTag returns the highest semantic-version tag reachable from HEAD, or
// an empty string for a repository that has none yet.
func newestTag(ctx context.Context, runner GitRunner) (string, error) {
	raw, err := runner.Run(ctx, "tag", "--merged", "HEAD", "--sort=-v:refname")
	if err != nil {
		return "", gitError("tag --merged HEAD", err)
	}

	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if semverTag.MatchString(line) {
			return line, nil
		}
	}

	return "", nil
}

func parseLog(raw string) []releasecheck.Change {
	var (
		changes []releasecheck.Change
		current *releasecheck.Change
	)

	for line := range strings.SplitSeq(raw, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			parts := strings.SplitN(line[2:], "\t", 3)
			if len(parts) != 3 {
				continue
			}

			changes = append(changes, releasecheck.Change{
				ID:      parts[0],
				Date:    parts[1],
				Subject: truncate(strings.TrimSpace(parts[2]), maxSubjectLength),
			})
			current = &changes[len(changes)-1]
		case current == nil || strings.TrimSpace(line) == "":
			continue
		default:
			current.Areas = append(current.Areas, areaOf(strings.TrimSpace(line)))
		}
	}

	for index := range changes {
		changes[index].Areas = summarizeAreas(changes[index].Areas)
		changes[index].Size = sizeBucket(changes[index].Areas)
	}

	return changes
}

// areaOf reduces a file path to the directory a maintainer would name.
func areaOf(path string) string {
	segments := strings.Split(path, "/")
	if len(segments) == 1 {
		return segments[0]
	}

	switch segments[0] {
	case "internal", "cmd", "pkg", "modules":
		if len(segments) >= 3 {
			return segments[0] + "/" + segments[1]
		}

		return segments[0]
	default:
		return segments[0]
	}
}

// summarizeAreas keeps the most-touched areas, at most maxAreas, in name
// order so the same commit always reads the same.
func summarizeAreas(areas []string) []string {
	counts := map[string]int{}
	for _, area := range areas {
		counts[area]++
	}

	unique := make([]string, 0, len(counts))
	for area := range counts {
		unique = append(unique, area)
	}

	sort.Slice(unique, func(i, j int) bool {
		if counts[unique[i]] != counts[unique[j]] {
			return counts[unique[i]] > counts[unique[j]]
		}

		return unique[i] < unique[j]
	})

	if len(unique) > maxAreas {
		unique = unique[:maxAreas]
	}

	sort.Strings(unique)

	if len(unique) == 0 {
		return nil
	}

	return unique
}

// sizeBucket names the size of a change instead of counting files: the model
// reads a word such as "large" better than a number.
func sizeBucket(areas []string) string {
	switch len(areas) {
	case 0, 1, 2, 3:
		return "small"
	case 4, 5, 6, 7, 8:
		return "medium"
	default:
		return "large"
	}
}

func projectName(readFile func(string) ([]byte, error), repoDir, fallback string) string {
	if raw, err := readFile(filepath.Join(repoDir, "go.mod")); err == nil {
		if match := moduleLine.FindSubmatch(raw); match != nil {
			return filepath.Base(string(match[1]))
		}
	}

	return fallback
}

var readmeNames = []string{"README.md", "readme.md", "README", "Readme.md"}

// readmeDescription returns the first sentence-like line of the README, which
// tells the model what the project is for.
func readmeDescription(readFile func(string) ([]byte, error), repoDir string) string {
	for _, name := range readmeNames {
		raw, err := readFile(filepath.Join(repoDir, name))
		if err != nil {
			continue
		}

		for line := range strings.SplitSeq(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "[![") ||
				strings.HasPrefix(
					trimmed,
					"![",
				) || strings.HasPrefix(trimmed, "---") || strings.HasPrefix(trimmed, "|") ||
				strings.HasPrefix(trimmed, "<") || strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, ">") ||
				strings.HasPrefix(trimmed, "[") {
				continue
			}

			return truncate(trimmed, maxDescription)
		}
	}

	return ""
}

var (
	changelogNames = []string{
		"CHANGELOG.md",
		"Changelog.md",
		"CHANGELOG",
		"changelog.md",
		"CHANGELOG.yml",
		"CHANGELOG.yaml",
	}
	versionHeaderPattern = regexp.MustCompile(
		`\[((?i:unreleased)|v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\s*-\s*[0-9-]+)?)\]`,
	)
	versionCore       = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)
	placeholderBullet = regexp.MustCompile(`(?i)^(nothing yet\.?|no changes\.?|tbd\.?|n/?a\.?)$`)
)

// changelogEntries returns the top-level bullets of the changelog section that
// describes unreleased work: the `[Unreleased]` section when it has content,
// otherwise the newest versioned section when it is newer than the tag.
func changelogEntries(
	readFile func(string) ([]byte, error),
	repoDir, tag string,
	maxEntries int,
) ([]releasecheck.ChangelogEntry, string) {
	var (
		raw     []byte
		found   string
		readErr error
	)
	for _, name := range changelogNames {
		raw, readErr = readFile(filepath.Join(repoDir, name))
		if readErr == nil {
			found = name

			break
		}
	}

	if readErr != nil || found == "" {
		return nil, ""
	}

	lines := strings.Split(string(raw), "\n")

	start, end, version, header := findReleaseSection(lines)
	if start == -1 {
		return nil, ""
	}

	if version != "" && tag != "" {
		tagMatch := versionCore.FindStringSubmatch(tag)

		versionMatch := versionCore.FindStringSubmatch(version)
		if tagMatch != nil && versionMatch != nil && !isNewer(versionMatch, tagMatch) {
			return nil, ""
		}
	}

	body := lines[start+1 : end]
	if version == "" && !hasBullet(body) {
		return nil, ""
	}

	section := header
	entries := make([]releasecheck.ChangelogEntry, 0, len(body))
	current := ""

	for _, line := range body {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "### "):
			section = strings.TrimSpace(strings.TrimPrefix(line, "### "))
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			text := strings.TrimSpace(line[2:])
			if placeholderBullet.MatchString(text) {
				continue
			}

			current = text
			entries = append(entries, releasecheck.ChangelogEntry{
				ID:      "entry" + strconv.Itoa(len(entries)+1),
				Section: section,
				Text:    truncate(text, maxEntryLength),
			})
		case trimmed == "" || strings.HasPrefix(line, "## "):
			current = ""
		case current != "":
			current = truncate(current+" "+trimmed, maxEntryLength)
			entries[len(entries)-1].Text = current
		}
	}

	if len(entries) > maxEntries {
		entries = entries[:maxEntries]
	}

	return entries, header
}

// findReleaseSection locates the first `##` header that names a release: an
// Unreleased section or a bracketed version. Introductory sections such as a
// changelog policy are skipped.
func findReleaseSection(lines []string) (start, end int, version, header string) {
	for index, line := range lines {
		if !strings.HasPrefix(line, "## ") {
			continue
		}

		match := versionHeaderPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		start = index
		header = strings.TrimSpace(line)

		if !strings.EqualFold(match[1], "unreleased") {
			version = match[1]
		}

		for next := index + 1; next < len(lines); next++ {
			if strings.HasPrefix(lines[next], "## ") {
				return start, next, version, header
			}
		}

		return start, len(lines), version, header
	}

	return -1, -1, "", ""
}

func hasBullet(lines []string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			if !placeholderBullet.MatchString(strings.TrimSpace(line[2:])) {
				return true
			}
		}
	}

	return false
}

// isNewer compares two three-part version matches.
func isNewer(left, right []string) bool {
	for index := 1; index <= 3; index++ {
		leftValue, _ := strconv.Atoi(left[index])

		rightValue, _ := strconv.Atoi(right[index])
		if leftValue != rightValue {
			return leftValue > rightValue
		}
	}

	return false
}

func truncate(text string, max int) string {
	if len(text) <= max {
		return text
	}

	cut := text[:max]
	if index := strings.LastIndexAny(cut, " \t"); index > max/2 {
		cut = cut[:index]
	}

	return strings.TrimSpace(cut) + "…"
}
