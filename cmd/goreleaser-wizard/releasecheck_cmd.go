package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/LarsArtmann/GoReleaser-Wizard/cmd/goreleaser-wizard/releasecheck"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/domain"
	"github.com/LarsArtmann/GoReleaser-Wizard/internal/typesafe"
	"github.com/spf13/cobra"
)

const (
	// exitReleaseCheckError covers every failed check: git, configuration, API.
	exitReleaseCheckError = 1
	// exitReleaseCheckReview signals a verdict that needs a human, for
	// workflows that gate on it.
	exitReleaseCheckReview = 2
)

// releaseCheckAPIKeyEnv names the variable the TypeSafe key is read from.
const releaseCheckAPIKeyEnv = "TYPESAFE_API_KEY"

var releaseCheckCmd = &cobra.Command{
	Use:   "release-check",
	Short: "Decide whether a project is due for a release and which version bump",
	Long: `Check what changed since the last release tag and recommend a version bump.

Every commit since the tag and every unreleased changelog entry is judged on
its own by a System One model (TypeSafe "Jev"): is this change breaking, a new
capability, a defect fix, a dependency update, or invisible to users? Code then
turns those judgments into a MAJOR, MINOR, PATCH or none verdict. The model
never answers "is it time"; the policy is the truth table in this binary.

  goreleaser-wizard release-check                          # newest tag of the repo in .
  goreleaser-wizard release-check --repo ../dnsblockd --json
  goreleaser-wizard release-check --offline                # facts only, no API

The key is read from ` + releaseCheckAPIKeyEnv + `.`,
	Run: func(cmd *cobra.Command, _ []string) {
		os.Exit(performReleaseCheck(cmd))
	},
}

func init() {
	configureReleaseCheckCommand(releaseCheckCmd)
}

func configureReleaseCheckCommand(cmd *cobra.Command) {
	cmd.Flags().String("repo", ".", "repository to check")
	cmd.Flags().String("since", "", "last release tag (default: newest tag reachable from HEAD)")
	cmd.Flags().Bool("json", false, "print the full report as JSON instead of text")
	cmd.Flags().String("step-output", "", "also write KEY=VALUE lines to this file for a workflow runner")
	cmd.Flags().String("dump-request", "", "write the exact request sent to the model to this file")
	cmd.Flags().Bool("offline", false, "collect facts only; do not call the API")
	cmd.Flags().Int("max-changes", releasecheck.DefaultMaxChanges, "most recent commits sent to the model")
	cmd.Flags().Int("max-entries", releasecheck.DefaultMaxEntries, "most recent changelog entries sent to the model")
	cmd.Flags().String("model", typesafe.DefaultModel, "System One model")
	cmd.Flags().String("base-url", typesafe.DefaultBaseURL, "System One API base URL")
	cmd.Flags().Duration("timeout", 60*time.Second, "time allowed for one API call")
	cmd.Flags().Bool("fail-on-review", false, "exit 2 when the verdict needs a human review")
}

// performReleaseCheck runs one check and returns the exit code. It is
// separate from the command's Run so tests can call it without os.Exit.
func performReleaseCheck(cmd *cobra.Command) int {
	defer recoverFromPanic("release-check command")

	flags := cmd.Flags()
	for name, parse := range map[string]func(string) error{
		"timeout": func(value string) error {
			_, err := time.ParseDuration(value)

			return err
		},
		"max-changes": func(value string) error { _, err := strconv.Atoi(value); return err },
		"max-entries": func(value string) error { _, err := strconv.Atoi(value); return err },
	} {
		value := flags.Lookup(name).Value.String()
		if err := parse(value); err != nil {
			displayError(releaseCheckUsageError(name, value))

			return exitReleaseCheckError
		}
	}

	timeout, _ := time.ParseDuration(flags.Lookup("timeout").Value.String())

	key, err := releaseCheckAPIKey(cmd)
	if err != nil {
		displayError(err)

		return exitReleaseCheckError
	}

	result, err := releasecheck.Run(context.Background(), releasecheck.Options{
		RepoDir:    getStringFlag(cmd, "repo"),
		Since:      getStringFlag(cmd, "since"),
		MaxChanges: mustIntFlag(cmd, "max-changes"),
		MaxEntries: mustIntFlag(cmd, "max-entries"),
		Offline:    getBoolFlag(cmd, "offline"),
		Model:      getStringFlag(cmd, "model"),
		BaseURL:    getStringFlag(cmd, "base-url"),
		Timeout:    timeout,
		APIKey:     key,
	})
	if err != nil {
		displayError(err)

		return exitReleaseCheckError
	}

	out := cmd.OutOrStdout()
	if err := renderReleaseCheck(out, cmd, result); err != nil {
		displayError(err)

		return exitReleaseCheckError
	}

	if getBoolFlag(cmd, "fail-on-review") && result.Verdict.NeedsReview {
		return exitReleaseCheckReview
	}

	return 0
}

// releaseCheckAPIKey reads the key from the environment. There is no flag on
// purpose: a key on a command line lands in shell history.
func releaseCheckAPIKey(cmd *cobra.Command) (string, error) {
	key := os.Getenv(releaseCheckAPIKeyEnv)
	if key == "" && !getBoolFlag(cmd, "offline") {
		return "", domain.NewConfigError(
			domain.ErrInvalidConfig,
			"TypeSafe API key is missing",
			fmt.Sprintf(
				"Set %s, or run with --offline to see the measured facts without a verdict. "+
					"Put the key in your shell or a workflow secret; never pass it on the command line, "+
					"where it lands in shell history.",
				releaseCheckAPIKeyEnv,
			),
		)
	}

	return key, nil
}

func renderReleaseCheck(out io.Writer, cmd *cobra.Command, result releasecheck.Result) error {
	if path := getStringFlag(cmd, "dump-request"); path != "" {
		if len(result.Payload) == 0 {
			return domain.NewConfigError(
				domain.ErrInvalidConfig,
				"Nothing to dump",
				"The model was not asked anything, so there is no request. Drop --offline, or check that the tag has commits since it.",
			)
		}

		if err := os.WriteFile(path, result.Payload, 0o600); err != nil {
			return domain.NewSystemError(
				domain.ErrConfigGeneration, "Cannot write the request dump", path, err,
			)
		}
	}

	if getBoolFlag(cmd, "json") {
		raw, err := releasecheck.RenderJSON(result)
		if err != nil {
			return err
		}

		_, err = out.Write(raw)

		return err
	}

	if path := getStringFlag(cmd, "step-output"); path != "" {
		if err := os.WriteFile(path, []byte(releasecheck.StepOutput(result)), 0o644); err != nil {
			return domain.NewSystemError(
				domain.ErrConfigGeneration, "Cannot write the step output", path, err,
			)
		}
	}

	_, err := io.WriteString(out, releasecheck.RenderText(result))

	return err
}

// releaseCheckUsageError reports a flag value that cannot be parsed.
func releaseCheckUsageError(name, value string) error {
	want := "a duration such as 30s or 2m"
	if name != "timeout" {
		want = "a whole number"
	}

	return domain.NewConfigError(
		domain.ErrInvalidConfig,
		"Invalid --"+name,
		fmt.Sprintf("Pass %s; %s is not one.", want, strconv.Quote(value)),
	)
}

// mustIntFlag reads an int flag; the command's flag set owns the default, so a
// missing value reads as zero.
func mustIntFlag(cmd *cobra.Command, name string) int {
	value, err := strconv.Atoi(cmd.Flags().Lookup(name).Value.String())
	if err != nil {
		return 0
	}

	return value
}
