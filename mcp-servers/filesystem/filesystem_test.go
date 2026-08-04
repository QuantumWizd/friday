package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileSystem_isPathAllowed(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{
			name:    "allowed path",
			path:    filepath.Join(tempDir, "test.txt"),
			wantErr: false,
		},
		{
			name:    "path outside allowed dirs",
			path:    "/etc/passwd",
			wantErr: true,
		},
		{
			name:    "blocked .env file",
			path:    filepath.Join(tempDir, ".env"),
			wantErr: true,
		},
		{
			name:    "blocked .env.local file",
			path:    filepath.Join(tempDir, ".env.local"),
			wantErr: true,
		},
		{
			name:    "blocked credentials file",
			path:    filepath.Join(tempDir, "credentials.json"),
			wantErr: true,
		},
		{
			name:    "blocked ssh directory",
			path:    filepath.Join(tempDir, ".ssh", "id_rsa"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := fs.isPathAllowed(tt.path)
			if (err != nil) != tt.wantErr {
				t.Errorf("isPathAllowed() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestFileSystem_ReadWriteFile(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	testFile := filepath.Join(tempDir, "test.txt")
	testContent := "Hello, World!"

	// Test write
	err := fs.WriteFile(ctx, testFile, testContent)
	if err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	// Test read
	content, err := fs.ReadFile(ctx, testFile)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if content != testContent {
		t.Errorf("ReadFile() = %q, want %q", content, testContent)
	}
}

func TestFileSystem_ListDirectory(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	// Create some test files
	os.WriteFile(filepath.Join(tempDir, "file1.txt"), []byte("content1"), 0644)
	os.WriteFile(filepath.Join(tempDir, "file2.txt"), []byte("content2"), 0644)
	os.Mkdir(filepath.Join(tempDir, "subdir"), 0755)

	files, err := fs.ListDirectory(ctx, tempDir)
	if err != nil {
		t.Fatalf("ListDirectory() error = %v", err)
	}

	if len(files) != 3 {
		t.Errorf("ListDirectory() returned %d files, want 3", len(files))
	}
}

func TestFileSystem_CreateDirectory(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	newDir := filepath.Join(tempDir, "new", "nested", "dir")
	err := fs.CreateDirectory(ctx, newDir)
	if err != nil {
		t.Fatalf("CreateDirectory() error = %v", err)
	}

	info, err := os.Stat(newDir)
	if err != nil {
		t.Fatalf("Directory was not created")
	}

	if !info.IsDir() {
		t.Error("Created path is not a directory")
	}
}

func TestFileSystem_DeleteFile(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	// Create and delete a file
	testFile := filepath.Join(tempDir, "to_delete.txt")
	os.WriteFile(testFile, []byte("content"), 0644)

	err := fs.DeleteFile(ctx, testFile)
	if err != nil {
		t.Fatalf("DeleteFile() error = %v", err)
	}

	if _, err := os.Stat(testFile); !os.IsNotExist(err) {
		t.Error("File was not deleted")
	}
}

func TestFileSystem_SearchFiles(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	// Create test files
	os.WriteFile(filepath.Join(tempDir, "test1.go"), []byte("package main"), 0644)
	os.WriteFile(filepath.Join(tempDir, "test2.go"), []byte("package main"), 0644)
	os.WriteFile(filepath.Join(tempDir, "other.txt"), []byte("text"), 0644)

	files, err := fs.SearchFiles(ctx, tempDir, "*.go")
	if err != nil {
		t.Fatalf("SearchFiles() error = %v", err)
	}

	if len(files) != 2 {
		t.Errorf("SearchFiles() returned %d files, want 2", len(files))
	}
}

func TestFileSystem_SearchContent(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	// Create test files
	os.WriteFile(filepath.Join(tempDir, "file1.go"), []byte("package main\n\nfunc main() {}"), 0644)
	os.WriteFile(filepath.Join(tempDir, "file2.go"), []byte("package other\n\nfunc helper() {}"), 0644)

	results, err := fs.SearchContent(ctx, tempDir, "func main", 10)
	if err != nil {
		t.Fatalf("SearchContent() error = %v", err)
	}

	if len(results) != 1 {
		t.Errorf("SearchContent() returned %d results, want 1", len(results))
	}
}

func TestFileSystem_MoveFile(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	source := filepath.Join(tempDir, "source.txt")
	dest := filepath.Join(tempDir, "dest.txt")

	os.WriteFile(source, []byte("content"), 0644)

	err := fs.MoveFile(ctx, source, dest)
	if err != nil {
		t.Fatalf("MoveFile() error = %v", err)
	}

	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Error("Source file still exists")
	}

	if _, err := os.Stat(dest); err != nil {
		t.Error("Destination file does not exist")
	}
}

func TestFileSystem_CopyFile(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 10)
	ctx := context.Background()

	source := filepath.Join(tempDir, "source.txt")
	dest := filepath.Join(tempDir, "dest.txt")
	content := "test content"

	os.WriteFile(source, []byte(content), 0644)

	err := fs.CopyFile(ctx, source, dest)
	if err != nil {
		t.Fatalf("CopyFile() error = %v", err)
	}

	// Both files should exist
	if _, err := os.Stat(source); err != nil {
		t.Error("Source file was removed")
	}

	destContent, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("Failed to read destination file: %v", err)
	}

	if string(destContent) != content {
		t.Errorf("Destination content = %q, want %q", string(destContent), content)
	}
}

func TestFileSystem_FileSizeLimit(t *testing.T) {
	tempDir := t.TempDir()
	fs := NewFileSystem([]string{tempDir}, 1) // 1MB limit
	ctx := context.Background()

	// Create a file larger than limit
	largeFile := filepath.Join(tempDir, "large.txt")
	largeContent := make([]byte, 2*1024*1024) // 2MB
	os.WriteFile(largeFile, largeContent, 0644)

	_, err := fs.ReadFile(ctx, largeFile)
	if err == nil {
		t.Error("Expected error for file exceeding size limit")
	}
}
