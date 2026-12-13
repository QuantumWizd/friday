package codeagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newWS(t *testing.T) *Workspace {
	t.Helper()
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestResolveConfinesToRoot(t *testing.T) {
	ws := newWS(t)
	for _, bad := range []string{"../escape.txt", "/etc/passwd", "a/../../x", ".."} {
		if _, err := ws.resolve(bad); err == nil {
			t.Errorf("resolve(%q) should be refused", bad)
		}
	}
	for _, good := range []string{"", ".", "a.txt", "new/dir/file.go", ws.Root + "/x"} {
		if _, err := ws.resolve(good); err != nil {
			t.Errorf("resolve(%q): %v", good, err)
		}
	}
}

func TestResolveBlocksSymlinkEscape(t *testing.T) {
	ws := newWS(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(ws.Root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.WriteFile("link/pwned.txt", "x"); err == nil {
		t.Fatal("write through symlink to outside folder should be refused")
	}
	if _, err := os.Stat(filepath.Join(outside, "pwned.txt")); err == nil {
		t.Fatal("file was written outside the workspace")
	}
}

func TestWriteReadEditSearch(t *testing.T) {
	ws := newWS(t)
	if _, err := ws.WriteFile("pkg/main.go", "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"); err != nil {
		t.Fatal(err)
	}
	out, err := ws.ReadFile("pkg/main.go", 0, 0)
	if err != nil || !strings.Contains(out, "    4  \tprintln(\"hi\")") {
		t.Fatalf("read: %v\n%s", err, out)
	}
	if _, _, err := ws.EditFile("pkg/main.go", "nope", "x", false); err == nil {
		t.Error("edit with missing old_text should fail")
	}
	// The exact mistake seen from real models: ReadFile's line numbers copied into the edit.
	if _, after, err := ws.EditFile("pkg/main.go", "    3  func main() {\n    4  \tprintln(\"hi\")", "    3  func main() {\n    4  \tprintln(\"hey\")", false); err != nil || !strings.Contains(after, "\tprintln(\"hey\")\n") || strings.Contains(after, "    4  ") {
		t.Fatalf("line-numbered edit: %v\n%s", err, after)
	}
	before, after, err := ws.EditFile("pkg/main.go", `println("hey")`, `println("hello")`, false)
	if err != nil || before == after {
		t.Fatalf("edit: %v", err)
	}
	if d := Diff(before, after); !strings.Contains(d, `- 	println("hey")`) || !strings.Contains(d, `+ 	println("hello")`) {
		t.Errorf("diff:\n%s", d)
	}
	hits, _ := ws.Search(`println\(`, "")
	if !strings.Contains(hits, "pkg/main.go:4:") {
		t.Errorf("search: %s", hits)
	}
	list, _ := ws.ListDir(".")
	if !strings.Contains(list, "pkg/") {
		t.Errorf("list: %s", list)
	}
}

func TestRunCommandRunsInRoot(t *testing.T) {
	ws := newWS(t)
	out, err := ws.RunCommand(context.Background(), "pwd")
	if err != nil || strings.TrimSpace(out) != ws.Root {
		t.Fatalf("pwd = %q, %v; want %q", out, err, ws.Root)
	}
	if _, err := ws.RunCommand(context.Background(), "exit 3"); err == nil {
		t.Error("non-zero exit should be an error")
	}
}
