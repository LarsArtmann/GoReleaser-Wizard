package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func releaseCheckCommand(args ...string) (*cobra.Command, *bytes.Buffer) {
	cmd := &cobra.Command{Use: "release-check"}
	configureReleaseCheckCommand(cmd)

	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)

	return cmd, &out
}

func TestReleaseCheckOfflineReportsFactsWithoutKey(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")

	cmd, out := releaseCheckCommand("--offline", "--repo", ".")
	_ = cmd.Execute()

	if code := performReleaseCheck(cmd); code != 0 {
		t.Fatalf("exit = %d, output:\n%s", code, out.String())
	}

	if !strings.Contains(out.String(), "Release check: GoReleaser-Wizard") || !strings.Contains(out.String(), "since v") {
		t.Errorf("offline report should name the project and the tag:\n%s", out.String())
	}
}

func TestReleaseCheckMissingKeyExplainsHowToFix(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")

	cmd, out := releaseCheckCommand("--repo", ".")
	_ = cmd.Execute()

	if code := performReleaseCheck(cmd); code != exitReleaseCheckError {
		t.Fatalf("exit = %d, want %d", code, exitReleaseCheckError)
	}

	text := out.String()
	for _, want := range []string{"TYPESAFE_API_KEY", "--offline"} {
		if !strings.Contains(text, want) {
			t.Errorf("error should mention %q:\n%s", want, text)
		}
	}
}

func TestReleaseCheckStepOutputAndBadFlags(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")

	dir := t.TempDir()
	stepPath := filepath.Join(dir, "out.txt")

	cmd, _ := releaseCheckCommand("--offline", "--repo", ".", "--step-output", stepPath)
	_ = cmd.Execute()

	if code := performReleaseCheck(cmd); code != 0 {
		t.Fatalf("offline exit = %d", code)
	}

	written, err := os.ReadFile(stepPath)
	if err != nil {
		t.Fatalf("step output: %v", err)
	}

	if !strings.Contains(string(written), "project=GoReleaser-Wizard\n") || !strings.Contains(string(written), "bump=\n") {
		t.Errorf("step output = %q", written)
	}

	for _, flag := range []string{"--max-changes=abc", "--timeout=later"} {
		cmd, _ := releaseCheckCommand("--offline", "--repo", ".", flag)
		_ = cmd.Execute()

		if code := performReleaseCheck(cmd); code != exitReleaseCheckError {
			t.Errorf("%s: exit = %d, want %d", flag, code, exitReleaseCheckError)
		}
	}
}

func TestReleaseCheckDumpRequestRefusesWhenNothingWasAsked(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")

	dump := filepath.Join(t.TempDir(), "request.json")

	cmd, out := releaseCheckCommand("--offline", "--repo", ".", "--dump-request", dump)
	_ = cmd.Execute()

	if code := performReleaseCheck(cmd); code != exitReleaseCheckError {
		t.Fatalf("exit = %d", code)
	}

	if !strings.Contains(out.String(), "Nothing to dump") {
		t.Errorf("error should explain the empty request:\n%s", out.String())
	}
}

func TestReleaseCheckIsRegistered(t *testing.T) {
	if _, _, err := rootCmd.Find([]string{"release-check"}); err != nil {
		t.Errorf("release-check is not on the root command: %v", err)
	}
}
