package hook

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks", "pre-commit")

	if err := Install(path, "svc", Abort); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "#!/bin/sh\n") || !strings.Contains(string(data), `cd "svc"`) {
		t.Errorf("unexpected hook:\n%s", data)
	}

	// Re-installing replaces our block instead of duplicating it.
	if err := Install(path, "", Abort); err != nil {
		t.Fatal(err)
	}

	data, _ = os.ReadFile(path)
	if strings.Count(string(data), beginMarker) != 1 || strings.Contains(string(data), "cd ") {
		t.Errorf("block not replaced in place:\n%s", data)
	}
}

func TestInstallForeignHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pre-commit")

	foreign := "#!/bin/sh\necho mine\n"
	if err := os.WriteFile(path, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Install(path, "", Abort); !errors.Is(err, ErrExists) {
		t.Fatalf("Install(Abort) = %v, want ErrExists", err)
	}

	if data, _ := os.ReadFile(path); string(data) != foreign {
		t.Fatal("foreign hook was modified")
	}

	if err := Install(path, "", Chain); err != nil {
		t.Fatal(err)
	}

	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), foreign) || !strings.Contains(string(data), beginMarker) {
		t.Errorf("chain lost the original or missed our block:\n%s", data)
	}
}

// TestBlockPrefersPinnedTool runs the hook block with fake `go` and
// `gochecks` commands on PATH, to check which one it picks.
func TestBlockPrefersPinnedTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook is a POSIX shell script")
	}

	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}

	tests := []struct {
		name     string
		pinned   bool // `go tool gochecks` is available
		onPath   bool // a gochecks binary is on PATH
		want     string
		wantCode int
	}{
		{name: "pinned and on PATH", pinned: true, onPath: true, want: "pinned"},
		{name: "pinned only", pinned: true, want: "pinned"},
		{name: "on PATH only", onPath: true, want: "path"},
		{name: "neither", want: "gochecks not found", wantCode: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()

			// The fake go answers `go tool -n gochecks` and runs the pinned
			// tool only when pinned is set.
			goScript := "#!/bin/sh\nexit 1\n"
			if tt.pinned {
				goScript = "#!/bin/sh\n" +
					"[ \"$1 $2\" = \"tool -n\" ] && exit 0\n" +
					"[ \"$1 $2\" = \"tool gochecks\" ] && { echo pinned; exit 0; }\n" +
					"exit 1\n"
			}

			writeScript(t, filepath.Join(bin, "go"), goScript)

			if tt.onPath {
				writeScript(t, filepath.Join(bin, "gochecks"), "#!/bin/sh\necho path\n")
			}

			cmd := exec.Command(sh, "-c", Block(""))
			cmd.Dir = t.TempDir()
			// Only the fake commands are on PATH, so real installs don't
			// affect the result. The shell itself is started by absolute path.
			cmd.Env = []string{"PATH=" + bin}

			out, err := cmd.CombinedOutput()

			code := 0

			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}

			if code != tt.wantCode || !strings.Contains(string(out), tt.want) {
				t.Errorf("got exit %d, output %q; want exit %d, output containing %q", code, out, tt.wantCode, tt.want)
			}
		})
	}
}

func writeScript(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o755); err != nil { // #nosec G306 -- test script must be executable
		t.Fatal(err)
	}
}
