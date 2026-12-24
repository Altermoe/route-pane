package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tc-hib/winres/version"
)

func TestFileVersion(t *testing.T) {
	for tag, want := range map[string][4]uint16{
		"v1.2.3":           {1, 2, 3, 0},
		"v0.0.1-alpha.0":   {0, 0, 1, 0},
		"v0.1.0-beta.1":    {0, 1, 0, 1},
		"v65535.1.2-rc.42": {65535, 1, 2, 42},
	} {
		if got, err := fileVersion(tag); err != nil || got != want {
			t.Errorf("%s: got %v, %v, want %v", tag, got, err, want)
		}
	}
	for _, tag := range []string{"1.2.3", "v1.2", "v01.2.3", "v1.2.3-dev", "v1.2.3-beta.01",
		"v1.2.3+local", "v1.2.3-rc.65536", "v65536.2.3", "v1.2.3\n", "--help"} {
		if _, err := fileVersion(tag); err == nil {
			t.Errorf("accepted invalid tag %q", tag)
		}
	}
}

func TestVersionWithoutGit(t *testing.T) {
	t.Chdir(t.TempDir())
	info, err := buildVersion("")
	if err != nil || info.Table().GetMainTranslation()[version.ProductVersion] != "v0.0.0-dev" {
		t.Fatalf("unexpected source archive version: %v, %v", info, err)
	}
	if _, err := buildVersion("v1.0.0"); err == nil {
		t.Fatal("release from a source archive should fail")
	}
}

func TestVersionFromGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git is unavailable")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	// Keep the test independent of the contributor's Git hooks and index.
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_WORK_TREE", dir)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(dir, ".git", "index"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	git := func(args ...string) string {
		t.Helper()
		config := []string{"-c", "user.name=Tests", "-c", "user.email=tests@example.invalid"}
		out, err := gitOutput(append(config, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet", "--template=")
	git("commit", "--allow-empty", "-m", "first")
	git("tag", "v0.0.1")
	git("commit", "--allow-empty", "-m", "second")
	commit := git("rev-parse", "HEAD")
	const tag = "v0.1.0-beta.1"
	git("tag", "-a", "-m", "preview", tag)
	check := func(request, product, file string, preview bool) {
		t.Helper()
		info, err := buildVersion(request)
		if err != nil {
			t.Fatal(err)
		}
		fields := info.Table().GetMainTranslation()
		if fields[version.ProductVersion] != product || fields[version.FileVersion] != file ||
			fields[version.Comments] != "Git commit "+commit || info.Flags.Prerelease != preview {
			t.Fatalf("incorrect metadata: %v, flags %v", fields, info.Flags)
		}
	}
	check(tag, tag, "0.1.0.1", true)
	check("", "v0.0.0-dev+"+commit[:12], "0.0.0.0", true)
	if _, err := buildVersion("v0.0.1"); err == nil {
		t.Fatal("accepted a tag from a different commit")
	}
	if _, err := buildVersion("v0.1.0"); err == nil {
		t.Fatal("accepted a missing release tag")
	}
	git("tag", "v0.1.0")
	check("v0.1.0", "v0.1.0", "0.1.0.0", false)
	if err := os.WriteFile("untracked", nil, 0600); err != nil {
		t.Fatal(err)
	}
	check("", "v0.0.0-dev+"+commit[:12]+".dirty", "0.0.0.0", true)
	if _, err := buildVersion(tag); err == nil {
		t.Fatal("accepted a dirty release")
	}
}
