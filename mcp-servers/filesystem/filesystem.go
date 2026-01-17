package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// FileSystem provides secure filesystem operations
type FileSystem struct {
	allowedDirs    []string
	blockedFiles   []string
	maxFileSize    int64
	blockedPatterns []*regexp.Regexp
}

// FileInfo represents information about a file
type FileInfo struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"mod_time"`
	IsDir   bool   `json:"is_dir"`
}

// NewFileSystem creates a new FileSystem with security settings
func NewFileSystem(allowedDirs []string, maxFileSizeMB int) *FileSystem {
	// Default blocked files/patterns for security
	blockedFiles := []string{
		".env",
		".env.local",
		".env.production",
		"credentials.json",
		"secrets.json",
		"id_rsa",
		"id_ed25519",
		".ssh/",
		".aws/credentials",
		".git/config",
	}

	blockedPatterns := []*regexp.Regexp{
		regexp.MustCompile(`\.env(\..+)?$`),
		regexp.MustCompile(`(^|/)\.ssh/`),
		regexp.MustCompile(`(^|/)\.aws/`),
		regexp.MustCompile(`(^|/)\.gnupg/`),
		regexp.MustCompile(`(password|secret|credential|token|key).*\.(json|yaml|yml|txt)$`),
	}

	return &FileSystem{
		allowedDirs:     allowedDirs,
		blockedFiles:    blockedFiles,
		maxFileSize:     int64(maxFileSizeMB) * 1024 * 1024,
		blockedPatterns: blockedPatterns,
	}
}

// isPathAllowed checks if a path is within allowed directories
func (f *FileSystem) isPathAllowed(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("invalid path: %w", err)
	}

	// Check if path is in allowed directories
	if len(f.allowedDirs) > 0 {
		allowed := false
		for _, dir := range f.allowedDirs {
			absDir, err := filepath.Abs(dir)
			if err != nil {
				continue
			}
			if strings.HasPrefix(absPath, absDir) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("path not in allowed directories: %s", path)
		}
	}

	// Check blocked files
	baseName := filepath.Base(absPath)
	for _, blocked := range f.blockedFiles {
		if baseName == blocked || strings.HasSuffix(absPath, blocked) {
			return fmt.Errorf("access to %s is blocked for security", baseName)
		}
	}

	// Check blocked patterns
	for _, pattern := range f.blockedPatterns {
		if pattern.MatchString(absPath) {
			return fmt.Errorf("access to this file type is blocked for security")
		}
	}

	return nil
}

// ReadFile reads a file's contents
func (f *FileSystem) ReadFile(ctx context.Context, path string) (string, error) {
	if err := f.isPathAllowed(path); err != nil {
		return "", err
	}

	absPath, _ := filepath.Abs(path)

	// Check file info
	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("file not found: %w", err)
	}

	if info.IsDir() {
		return "", fmt.Errorf("path is a directory, not a file")
	}

	if info.Size() > f.maxFileSize {
		return "", fmt.Errorf("file too large: %d bytes (max: %d bytes)", info.Size(), f.maxFileSize)
	}

	content, err := os.ReadFile(absPath)
	if err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}

	return string(content), nil
}

// WriteFile writes content to a file
func (f *FileSystem) WriteFile(ctx context.Context, path, content string) error {
	if err := f.isPathAllowed(path); err != nil {
		return err
	}

	absPath, _ := filepath.Abs(path)

	// Ensure parent directory exists
	dir := filepath.Dir(absPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	if err := os.WriteFile(absPath, []byte(content), 0644); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}

	return nil
}

// ListDirectory lists files in a directory
func (f *FileSystem) ListDirectory(ctx context.Context, path string) ([]*FileInfo, error) {
	if err := f.isPathAllowed(path); err != nil {
		return nil, err
	}

	absPath, _ := filepath.Abs(path)

	entries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	result := make([]*FileInfo, 0, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}

		fullPath := filepath.Join(absPath, entry.Name())

		// Skip blocked files in listing
		if f.isPathAllowed(fullPath) != nil {
			continue
		}

		result = append(result, &FileInfo{
			Path:    fullPath,
			Name:    entry.Name(),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().Format("2006-01-02T15:04:05Z"),
			IsDir:   entry.IsDir(),
		})
	}

	return result, nil
}

// GetFileInfo gets information about a file
func (f *FileSystem) GetFileInfo(ctx context.Context, path string) (*FileInfo, error) {
	if err := f.isPathAllowed(path); err != nil {
		return nil, err
	}

	absPath, _ := filepath.Abs(path)

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("file not found: %w", err)
	}

	return &FileInfo{
		Path:    absPath,
		Name:    info.Name(),
		Size:    info.Size(),
		Mode:    info.Mode().String(),
		ModTime: info.ModTime().Format("2006-01-02T15:04:05Z"),
		IsDir:   info.IsDir(),
	}, nil
}

// CreateDirectory creates a directory
func (f *FileSystem) CreateDirectory(ctx context.Context, path string) error {
	if err := f.isPathAllowed(path); err != nil {
		return err
	}

	absPath, _ := filepath.Abs(path)

	if err := os.MkdirAll(absPath, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	return nil
}

// DeleteFile deletes a file or empty directory
func (f *FileSystem) DeleteFile(ctx context.Context, path string) error {
	if err := f.isPathAllowed(path); err != nil {
		return err
	}

	absPath, _ := filepath.Abs(path)

	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("file not found: %w", err)
	}

	if info.IsDir() {
		// Only allow deleting empty directories
		entries, err := os.ReadDir(absPath)
		if err != nil {
			return fmt.Errorf("failed to read directory: %w", err)
		}
		if len(entries) > 0 {
			return fmt.Errorf("directory is not empty")
		}
	}

	if err := os.Remove(absPath); err != nil {
		return fmt.Errorf("failed to delete: %w", err)
	}

	return nil
}

// SearchFiles searches for files matching a pattern
func (f *FileSystem) SearchFiles(ctx context.Context, basePath, pattern string) ([]*FileInfo, error) {
	if err := f.isPathAllowed(basePath); err != nil {
		return nil, err
	}

	absPath, _ := filepath.Abs(basePath)

	var results []*FileInfo

	err := filepath.WalkDir(absPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // Skip errors
		}

		// Check context cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Skip if not allowed
		if f.isPathAllowed(path) != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Match pattern against file name
		matched, err := filepath.Match(pattern, d.Name())
		if err != nil {
			return nil
		}

		if matched {
			info, err := d.Info()
			if err != nil {
				return nil
			}

			results = append(results, &FileInfo{
				Path:    path,
				Name:    d.Name(),
				Size:    info.Size(),
				Mode:    info.Mode().String(),
				ModTime: info.ModTime().Format("2006-01-02T15:04:05Z"),
				IsDir:   d.IsDir(),
			})
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("search failed: %w", err)
	}

	return results, nil
}

// SearchContent searches for files containing a string
func (f *FileSystem) SearchContent(ctx context.Context, basePath, query string, maxResults int) ([]*SearchResult, error) {
	if err := f.isPathAllowed(basePath); err != nil {
		return nil, err
	}

	absPath, _ := filepath.Abs(basePath)

	var results []*SearchResult
	queryLower := strings.ToLower(query)

	err := filepath.WalkDir(absPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		// Check context cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Skip directories and blocked files
		if d.IsDir() {
			return nil
		}

		if f.isPathAllowed(path) != nil {
			return nil
		}

		// Check file size
		info, err := d.Info()
		if err != nil || info.Size() > f.maxFileSize {
			return nil
		}

		// Read and search content
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		contentLower := strings.ToLower(string(content))
		if strings.Contains(contentLower, queryLower) {
			// Find line numbers with matches
			lines := strings.Split(string(content), "\n")
			var matches []LineMatch
			for i, line := range lines {
				if strings.Contains(strings.ToLower(line), queryLower) {
					matches = append(matches, LineMatch{
						LineNumber: i + 1,
						Content:    strings.TrimSpace(line),
					})
					if len(matches) >= 5 { // Limit matches per file
						break
					}
				}
			}

			results = append(results, &SearchResult{
				Path:    path,
				Matches: matches,
			})

			if len(results) >= maxResults {
				return filepath.SkipAll
			}
		}

		return nil
	})

	if err != nil && err != filepath.SkipAll {
		return nil, fmt.Errorf("search failed: %w", err)
	}

	return results, nil
}

// SearchResult represents a content search result
type SearchResult struct {
	Path    string      `json:"path"`
	Matches []LineMatch `json:"matches"`
}

// LineMatch represents a matching line
type LineMatch struct {
	LineNumber int    `json:"line_number"`
	Content    string `json:"content"`
}

// MoveFile moves or renames a file
func (f *FileSystem) MoveFile(ctx context.Context, source, destination string) error {
	if err := f.isPathAllowed(source); err != nil {
		return err
	}
	if err := f.isPathAllowed(destination); err != nil {
		return err
	}

	absSource, _ := filepath.Abs(source)
	absDest, _ := filepath.Abs(destination)

	// Ensure destination directory exists
	destDir := filepath.Dir(absDest)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	if err := os.Rename(absSource, absDest); err != nil {
		return fmt.Errorf("failed to move file: %w", err)
	}

	return nil
}

// CopyFile copies a file
func (f *FileSystem) CopyFile(ctx context.Context, source, destination string) error {
	if err := f.isPathAllowed(source); err != nil {
		return err
	}
	if err := f.isPathAllowed(destination); err != nil {
		return err
	}

	absSource, _ := filepath.Abs(source)
	absDest, _ := filepath.Abs(destination)

	// Check source exists and is a file
	sourceInfo, err := os.Stat(absSource)
	if err != nil {
		return fmt.Errorf("source not found: %w", err)
	}
	if sourceInfo.IsDir() {
		return fmt.Errorf("source is a directory, use move for directories")
	}
	if sourceInfo.Size() > f.maxFileSize {
		return fmt.Errorf("file too large to copy")
	}

	// Read source
	content, err := os.ReadFile(absSource)
	if err != nil {
		return fmt.Errorf("failed to read source: %w", err)
	}

	// Ensure destination directory exists
	destDir := filepath.Dir(absDest)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Write destination
	if err := os.WriteFile(absDest, content, sourceInfo.Mode()); err != nil {
		return fmt.Errorf("failed to write destination: %w", err)
	}

	return nil
}
