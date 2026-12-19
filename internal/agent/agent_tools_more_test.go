package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectToolVersionByPathParsesSemver(t *testing.T) {
	cmd := "/bin/sh"
	args := []string{"-c", "printf '%s\\n' 'mytool version 1.2.3'"}
	if runtime.GOOS == "windows" {
		cmd = "cmd.exe"
		args = []string{"/d", "/c", "echo mytool version 1.2.3"}
	}
	if got := detectToolVersionByPath(cmd, args...); got != "1.2.3" {
		t.Fatalf("expected parsed version 1.2.3, got %q", got)
	}
}

func TestDetectWraptoolVersionUsesMacInstallPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the macOS install path probe needs a Unix executable")
	}
	toolPath := filepath.Join(t.TempDir(), "wraptool")
	if err := os.WriteFile(toolPath, []byte("#!/bin/sh\necho 'wraptool - 6.0.3 GM'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := detectWraptoolVersionForOS("darwin", toolPath); got != "6.0.3" {
		t.Fatalf("expected installed wraptool version 6.0.3, got %q", got)
	}
}

func TestDetectWraptoolVersionFallsBackToPATH(t *testing.T) {
	orig := detectToolVersionInShellFn
	t.Cleanup(func() { detectToolVersionInShellFn = orig })
	detectToolVersionInShellFn = func(shell, cmd string, args ...string) string {
		if cmd == "wraptool" && len(args) == 1 && args[0] == "--version" {
			return "6.0.3"
		}
		return ""
	}
	if got := detectWraptoolVersionForOS("darwin", filepath.Join(t.TempDir(), "missing")); got != "6.0.3" {
		t.Fatalf("expected PATH fallback, got %q", got)
	}
	if got := detectWraptoolVersionForOS("windows", ""); got != "6.0.3" {
		t.Fatalf("expected cross-platform PATH probe, got %q", got)
	}
}

func TestDetectWraptoolVersionAbsent(t *testing.T) {
	origProbe, origLookPath := detectToolVersionInShellFn, lookPathFn
	t.Cleanup(func() {
		detectToolVersionInShellFn, lookPathFn = origProbe, origLookPath
	})
	detectToolVersionInShellFn = func(string, string, ...string) string { return "" }
	lookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	if got := detectWraptoolVersionForOS("darwin", filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Fatalf("expected no wraptool capability, got %q", got)
	}
}

func TestParseToolVersionOutputParsesGoVersionOutput(t *testing.T) {
	if got := parseToolVersionOutput([]byte("go version go1.26.0 darwin/arm64\n")); got != "1.26.0" {
		t.Fatalf("expected go version 1.26.0, got %q", got)
	}
}

func TestDetectToolVersionByPathEdgeCases(t *testing.T) {
	if got := detectToolVersionByPath(""); got != "" {
		t.Fatalf("expected empty version for empty command path, got %q", got)
	}
	if got := parseToolVersionOutput([]byte("hello\n")); got != "" {
		t.Fatalf("expected empty version for output without semver, got %q", got)
	}
}

func TestDetectCodesignVersionViaWhatFallback(t *testing.T) {
	binDir := t.TempDir()
	pathSep := string(os.PathListSeparator)
	origPath := os.Getenv("PATH")
	setPath := binDir
	if strings.TrimSpace(origPath) != "" {
		setPath = binDir + pathSep + origPath
	}
	t.Setenv("PATH", setPath)

	makeTool := func(name, body string) {
		toolPath := filepath.Join(binDir, name)
		if runtime.GOOS == "windows" {
			toolPath += ".bat"
			if err := os.WriteFile(toolPath, []byte(body+"\r\n"), 0o755); err != nil {
				t.Fatalf("write fake %s: %v", name, err)
			}
			return
		}
		if err := os.WriteFile(toolPath, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
	}

	// Simulate codesign existing but not supporting --version.
	makeTool("codesign", "exit 1")
	// Simulate BSD `what` output for codesign.
	makeTool("what", "echo 'PROGRAM:codesign  PROJECT:codesign-69.100.1'")

	if got := detectCodesignVersion(); got == "" {
		t.Fatalf("expected codesign version from what fallback, got empty")
	}
}

func TestDetectProductsignVersionFallsBackToPresence(t *testing.T) {
	binDir := t.TempDir()
	toolPath := filepath.Join(binDir, "productsign")
	if runtime.GOOS == "windows" {
		toolPath += ".bat"
		if err := os.WriteFile(toolPath, []byte("@exit /b 1\r\n"), 0o755); err != nil {
			t.Fatalf("write fake productsign: %v", err)
		}
	} else {
		if err := os.WriteFile(toolPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatalf("write fake productsign: %v", err)
		}
	}
	t.Setenv("PATH", binDir)

	if got := detectProductsignVersion(); got != "1" {
		t.Fatalf("expected productsign presence fallback \"1\", got %q", got)
	}
}

func TestDetectZipVersionFallsBackToPresence(t *testing.T) {
	binDir := t.TempDir()
	toolPath := filepath.Join(binDir, "zip")
	if runtime.GOOS == "windows" {
		toolPath += ".bat"
		if err := os.WriteFile(toolPath, []byte("@exit /b 1\r\n"), 0o755); err != nil {
			t.Fatalf("write fake zip: %v", err)
		}
	} else {
		if err := os.WriteFile(toolPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatalf("write fake zip: %v", err)
		}
	}
	t.Setenv("PATH", binDir)

	if got := detectZipVersion(); got != "1" {
		t.Fatalf("expected zip presence fallback \"1\", got %q", got)
	}
}

func TestCandidateVSWherePathsIncludesLookupAndEnvRoots(t *testing.T) {
	binDir := t.TempDir()
	lookupPath := filepath.Join(binDir, "vswhere.exe")
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(lookupPath, []byte("@echo C:\\VS\r\n"), 0o755); err != nil {
			t.Fatalf("write fake vswhere: %v", err)
		}
	} else {
		if err := os.WriteFile(lookupPath, []byte("#!/bin/sh\necho /VS\n"), 0o755); err != nil {
			t.Fatalf("write fake vswhere: %v", err)
		}
	}
	t.Setenv("PATH", binDir)
	t.Setenv("ProgramFiles(x86)", `C:\Program Files (x86)`)
	t.Setenv("ProgramW6432", `C:\Program Files`)
	t.Setenv("ProgramFiles", `C:\Program Files`)

	paths := candidateVSWherePaths()
	if len(paths) < 2 {
		t.Fatalf("expected candidateVSWherePaths to include lookup and env roots, got %v", paths)
	}
}

func TestFileExistsAndHasXorgDev(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if !fileExists(f) {
		t.Fatalf("expected fileExists true for regular file")
	}
	if fileExists(filepath.Dir(f)) {
		t.Fatalf("expected fileExists false for directory")
	}
	t.Setenv("PATH", "")
	if hasXorgDev() {
		t.Fatalf("expected hasXorgDev false without pkg-config in PATH")
	}
}

func TestDetectAgentCapabilitiesBasicShape(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("INVOCATION_ID", "")
	caps := detectAgentCapabilities()
	if caps["executor"] != executorScript {
		t.Fatalf("unexpected executor capability: %v", caps)
	}
	if caps["os"] == "" || caps["arch"] == "" || caps["shells"] == "" {
		t.Fatalf("expected base capability keys, got %v", caps)
	}
	if caps["run_mode"] == "" {
		t.Fatalf("expected run_mode capability")
	}
}

func TestQueryVSWhereInstallPathParsesFirstNonEmptyLine(t *testing.T) {
	tmp := t.TempDir()
	vswhere := filepath.Join(tmp, "vswhere.exe")
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(vswhere, []byte("@echo.\r\n@echo C:\\VS\\2022\\BuildTools\r\n"), 0o755); err != nil {
			t.Fatalf("write fake vswhere: %v", err)
		}
	} else {
		if err := os.WriteFile(vswhere, []byte("#!/bin/sh\necho\necho /opt/vs/2022/BuildTools\n"), 0o755); err != nil {
			t.Fatalf("write fake vswhere: %v", err)
		}
	}
	got := queryVSWhereInstallPath(vswhere)
	if strings.TrimSpace(got) == "" {
		t.Fatalf("expected parsed install path")
	}
}

func TestFindWindowsMSVCCompilerPathWithOverride(t *testing.T) {
	tmp := t.TempDir()
	cl := filepath.Join(tmp, "cl.exe")
	if err := os.WriteFile(cl, []byte("stub"), 0o644); err != nil {
		t.Fatalf("write override cl.exe: %v", err)
	}
	t.Setenv("CIWI_MSVC_CL_PATH", cl)
	if got := findWindowsMSVCCompilerPath(); got != cl {
		t.Fatalf("expected CIWI_MSVC_CL_PATH override, got %q", got)
	}
}

func TestFindWindowsMSVCCompilerPathViaVswhere(t *testing.T) {
	tmp := t.TempDir()
	installPath := filepath.Join(tmp, "VS", "2022", "BuildTools")
	cl := filepath.Join(installPath, "VC", "Tools", "MSVC", "14.39.33519", "bin", "Hostx64", "x64", "cl.exe")
	if err := os.MkdirAll(filepath.Dir(cl), 0o755); err != nil {
		t.Fatalf("mkdir cl path: %v", err)
	}
	if err := os.WriteFile(cl, []byte("stub"), 0o644); err != nil {
		t.Fatalf("write cl.exe: %v", err)
	}

	vswhere := filepath.Join(tmp, "vswhere.exe")
	if runtime.GOOS == "windows" {
		content := "@echo " + installPath + "\r\n"
		if err := os.WriteFile(vswhere, []byte(content), 0o755); err != nil {
			t.Fatalf("write fake vswhere: %v", err)
		}
	} else {
		content := "#!/bin/sh\necho '" + installPath + "'\n"
		if err := os.WriteFile(vswhere, []byte(content), 0o755); err != nil {
			t.Fatalf("write fake vswhere: %v", err)
		}
	}
	t.Setenv("PATH", tmp)
	t.Setenv("CIWI_MSVC_CL_PATH", "")
	if got := findWindowsMSVCCompilerPath(); got != cl {
		t.Fatalf("expected vswhere-discovered cl.exe %q, got %q", cl, got)
	}
}
