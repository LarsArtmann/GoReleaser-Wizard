package types

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildFlowPinForRepo_FlakeLock(t *testing.T) {
	dir := t.TempDir()
	lock := `{
  "nodes": {
    "buildflow": {
      "locked": { "rev": "0123456789abcdef0123456789abcdef01234567" },
      "original": { "owner": "LarsArtmann", "repo": "BuildFlow" }
    }
  },
  "root": "root"
}`
	if err := os.WriteFile(filepath.Join(dir, "flake.lock"), []byte(lock), 0o600); err != nil {
		t.Fatal(err)
	}

	got := BuildFlowPinForRepo(dir)
	want := "github:LarsArtmann/BuildFlow/0123456789abcdef0123456789abcdef01234567"
	if got != want {
		t.Fatalf("BuildFlowPinForRepo = %q, want %q", got, want)
	}
}

func TestBuildFlowPinForRepo_OverrideWins(t *testing.T) {
	SetBuildFlowPinOverride("github:LarsArtmann/BuildFlow/override")
	t.Cleanup(func() { SetBuildFlowPinOverride("") })

	if got := BuildFlowPinForRepo(t.TempDir()); got != "github:LarsArtmann/BuildFlow/override" {
		t.Fatalf("override not honored: %q", got)
	}
}

func TestBuildFlowPinForRepo_FallbackConstant(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "flake.lock"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := BuildFlowPinForRepo(dir); got != BuildFlowNixPin {
		t.Fatalf("malformed lock fallback = %q, want constant %q", got, BuildFlowNixPin)
	}
}
