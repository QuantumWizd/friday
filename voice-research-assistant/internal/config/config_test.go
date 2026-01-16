package config

import (
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	os.Setenv("DATABASE_URL", "postgres://test@localhost/testdb")
	os.Setenv("SERVER_PORT", "9090")
	os.Setenv("MAX_FETCH_SIZE_MB", "5")
	os.Setenv("MAX_FETCH_COUNT", "10")
	os.Setenv("ALLOWED_DOMAINS", "example.com,test.com")
	defer func() {
		os.Unsetenv("DATABASE_URL")
		os.Unsetenv("SERVER_PORT")
		os.Unsetenv("MAX_FETCH_SIZE_MB")
		os.Unsetenv("MAX_FETCH_COUNT")
		os.Unsetenv("ALLOWED_DOMAINS")
	}()

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Server.Port != "9090" {
		t.Errorf("Server.Port = %v, want 9090", cfg.Server.Port)
	}

	if cfg.Database.URL != "postgres://test@localhost/testdb" {
		t.Errorf("Database.URL = %v", cfg.Database.URL)
	}

	if cfg.Security.MaxFetchSizeMB != 5 {
		t.Errorf("Security.MaxFetchSizeMB = %v, want 5", cfg.Security.MaxFetchSizeMB)
	}

	if cfg.Security.MaxFetchCount != 10 {
		t.Errorf("Security.MaxFetchCount = %v, want 10", cfg.Security.MaxFetchCount)
	}

	if len(cfg.Security.AllowedDomains) != 2 {
		t.Errorf("Security.AllowedDomains length = %v, want 2", len(cfg.Security.AllowedDomains))
	}
}

func TestLoad_MissingDatabaseURL(t *testing.T) {
	os.Unsetenv("DATABASE_URL")

	_, err := Load()
	if err == nil {
		t.Error("Load() expected error for missing DATABASE_URL, got nil")
	}
}
