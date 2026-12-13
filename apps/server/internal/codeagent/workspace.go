// Package codeagent is Friday's coding agent: point it at a folder on this
// machine and it reads, searches and edits files there via LLM tool calls.
// Shell commands only run after the user approves each one.
package codeagent

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	maxReadLines   = 400
	maxFileBytes   = 1 << 20 // skip larger files when reading/searching
	maxSearchHits  = 100
	maxListEntries = 300
	maxCommandOut  = 12 << 10
	commandTimeout = 2 * time.Minute
	maxToolResult  = 20 << 10
)

// skipDirs are never descended into when searching.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true,
	".venv": true, "venv": true, "__pycache__": true, ".next": true, "target": true, ".idea": true,
}

// Workspace confines every file operation to Root.
type Workspace struct {
	Root string // absolute, symlinks resolved
}

func NewWorkspace(dir string) (*Workspace, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("folder not found: %s", dir)
	}
	st, err := os.Stat(real)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("not a folder: %s", dir)
	}
	if real == "/" {
		return nil, errors.New("refusing to use / as a workspace")
	}
	return &Workspace{Root: real}, nil
}

// resolve maps a user/LLM-supplied path to an absolute path inside Root,
// following symlinks on the existing part of the path so a link can't point
// the agent outside the folder.
func (w *Workspace) resolve(p string) (string, error) {
	if p == "" {
		p = "."
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(w.Root, p)
	}
	p = filepath.Clean(p)

	// Resolve symlinks on the longest prefix that exists.
	existing, rest := p, ""
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
	real, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", err
	}
	full := filepath.Join(real, rest)
	if rel, err := filepath.Rel(w.Root, full); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q is outside the project folder", p)
	}
	return full, nil
}

func (w *Workspace) rel(abs string) string {
	if r, err := filepath.Rel(w.Root, abs); err == nil {
		return r
	}
	return abs
}

// ListDir lists one directory level.
func (w *Workspace) ListDir(p string) (string, error) {
	dir, err := w.resolve(p)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, e := range entries {
		if i >= maxListEntries {
			fmt.Fprintf(&b, "... (%d more)\n", len(entries)-i)
			break
		}
		if e.IsDir() {
			fmt.Fprintf(&b, "%s/\n", e.Name())
		} else if info, err := e.Info(); err == nil {
			fmt.Fprintf(&b, "%s  (%d bytes)\n", e.Name(), info.Size())
		}
	}
	if b.Len() == 0 {
		return "(empty directory)", nil
	}
	return b.String(), nil
}

// ReadFile returns lines [start,end] (1-based, inclusive) with line numbers.
func (w *Workspace) ReadFile(p string, start, end int) (string, error) {
	path, err := w.resolve(p)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(data) > maxFileBytes {
		return "", fmt.Errorf("file is %d bytes — too large to read whole; use search to find the relevant lines", len(data))
	}
	if isBinary(data) {
		return "", errors.New("binary file")
	}
	lines := strings.Split(string(data), "\n")
	if start < 1 {
		start = 1
	}
	if end < start || end > len(lines) {
		end = len(lines)
	}
	if end-start+1 > maxReadLines {
		end = start + maxReadLines - 1
	}
	var b strings.Builder
	for i := start; i <= end && i <= len(lines); i++ {
		fmt.Fprintf(&b, "%5d  %s\n", i, lines[i-1])
	}
	if end < len(lines) {
		fmt.Fprintf(&b, "... (file has %d lines; showing %d-%d)\n", len(lines), start, end)
	}
	return b.String(), nil
}

// Search finds lines matching pattern (a Go regexp; falls back to a literal
// match if it doesn't compile) under p.
func (w *Workspace) Search(pattern, p string) (string, error) {
	root, err := w.resolve(p)
	if err != nil {
		return "", err
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		re = regexp.MustCompile(regexp.QuoteMeta(pattern))
	}
	var hits []string
	errStop := errors.New("stop")
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > maxFileBytes || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || isBinary(data) {
			return nil
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 64<<10), maxFileBytes)
		for n := 1; sc.Scan(); n++ {
			if re.MatchString(sc.Text()) {
				line := strings.TrimSpace(sc.Text())
				if len(line) > 200 {
					line = line[:200] + "…"
				}
				hits = append(hits, fmt.Sprintf("%s:%d: %s", w.rel(path), n, line))
				if len(hits) >= maxSearchHits {
					return errStop
				}
			}
		}
		return nil
	})
	if err != nil && err != errStop {
		return "", err
	}
	if len(hits) == 0 {
		return "No matches.", nil
	}
	out := strings.Join(hits, "\n")
	if len(hits) >= maxSearchHits {
		out += fmt.Sprintf("\n... (stopped at %d matches — narrow the pattern or path)", maxSearchHits)
	}
	return out, nil
}

// WriteFile creates or overwrites a file (and its parent directories). It
// returns the previous content ("" for a new file) for diffing.
func (w *Workspace) WriteFile(p, content string) (before string, err error) {
	path, err := w.resolve(p)
	if err != nil {
		return "", err
	}
	if old, err := os.ReadFile(path); err == nil {
		before = string(old)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	mode := fs.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	return before, os.WriteFile(path, []byte(content), mode)
}

// EditFile replaces oldText with newText. oldText must occur exactly once
// unless replaceAll is set. It returns the before/after content for diffing.
func (w *Workspace) EditFile(p, oldText, newText string, replaceAll bool) (before, after string, err error) {
	path, err := w.resolve(p)
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	before = string(data)
	if oldText == "" {
		return "", "", errors.New("old_text is empty — use write_file to create a file")
	}
	n := strings.Count(before, oldText)
	if n == 0 {
		// Models often copy ReadFile's "   12  " line-number prefixes into
		// old_text/new_text. If every line carries one, strip them and retry.
		if o, ok := stripLineNumbers(oldText); ok && strings.Count(before, o) > 0 {
			oldText, n = o, strings.Count(before, o)
			if nt, ok := stripLineNumbers(newText); ok {
				newText = nt
			}
		}
	}
	switch {
	case n == 0:
		return "", "", errors.New("old_text not found — read the file again and copy the exact text, including indentation")
	case n > 1 && !replaceAll:
		return "", "", fmt.Errorf("old_text occurs %d times — include more surrounding lines to make it unique, or set replace_all", n)
	}
	if replaceAll {
		after = strings.ReplaceAll(before, oldText, newText)
	} else {
		after = strings.Replace(before, oldText, newText, 1)
	}
	st, _ := os.Stat(path)
	return before, after, os.WriteFile(path, []byte(after), st.Mode().Perm())
}

// RunCommand runs a shell command in Root. Callers must have the user's
// approval before calling it.
func (w *Workspace) RunCommand(ctx context.Context, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = w.Root
	out, err := cmd.CombinedOutput()
	s := string(out)
	if len(s) > maxCommandOut {
		s = "... (output truncated)\n" + s[len(s)-maxCommandOut:]
	}
	if ctx.Err() == context.DeadlineExceeded {
		return s, fmt.Errorf("timed out after %s", commandTimeout)
	}
	if err != nil {
		return s, fmt.Errorf("exit: %w", err)
	}
	if strings.TrimSpace(s) == "" {
		s = "(no output)"
	}
	return s, nil
}

// lineNumberPrefix matches ReadFile's "%5d  " line prefix.
var lineNumberPrefix = regexp.MustCompile(`^ *\d+  `)

// stripLineNumbers removes ReadFile-style line-number prefixes, reporting
// false unless every non-empty line had one.
func stripLineNumbers(s string) (string, bool) {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l == "" {
			continue
		}
		loc := lineNumberPrefix.FindStringIndex(l)
		if loc == nil {
			return s, false
		}
		lines[i] = l[loc[1]:]
	}
	return strings.Join(lines, "\n"), true
}

func isBinary(data []byte) bool {
	n := min(len(data), 8000)
	return bytes.IndexByte(data[:n], 0) >= 0
}

// BrowseDirs lists the non-hidden subfolders of dir, for the folder picker.
func BrowseDirs(dir string) (abs string, dirs []string, err error) {
	if dir == "" {
		if dir, err = os.UserHomeDir(); err != nil {
			return "", nil, err
		}
	}
	abs, err = filepath.Abs(dir)
	if err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return "", nil, err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.IsDir() || (e.Type()&fs.ModeSymlink != 0 && isDir(filepath.Join(abs, e.Name()))) {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
	return abs, dirs, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
