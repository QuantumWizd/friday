package main

import (
	"os"
	"runtime/debug"
)

// buildRevision identifies the running code in backtest results: the git
// revision baked in by `go build`, or the deploy platform's commit variable.
func buildRevision() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		rev, dirty := "", ""
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				if s.Value == "true" {
					dirty = "+modified"
				}
			}
		}
		if rev != "" {
			if len(rev) > 12 {
				rev = rev[:12]
			}
			return rev + dirty
		}
	}
	for _, k := range []string{"RAILWAY_GIT_COMMIT_SHA", "SOURCE_COMMIT", "GIT_COMMIT"} {
		if v := os.Getenv(k); v != "" {
			if len(v) > 12 {
				v = v[:12]
			}
			return v
		}
	}
	return "unknown"
}
