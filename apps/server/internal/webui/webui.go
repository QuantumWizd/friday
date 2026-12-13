// Package webui serves Friday's Svelte front end (apps/web), which Vite builds
// into ./dist. The build is embedded in the server binary, so one process
// serves both the API and the UI.
//
// Build the UI first (from the repo root: `npm run build`); without it the
// server still runs and shows a short "UI not built" page.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

const notBuilt = `<!doctype html><meta charset="utf-8"><title>Friday</title>
<body style="font:15px system-ui;background:#0B0B0C;color:#F2F0EB;display:grid;place-items:center;height:100vh;margin:0">
<div style="max-width:460px;line-height:1.5"><h2 style="margin:0 0 8px">Friday's UI isn't built yet</h2>
<p style="color:#A09D95">From the repo root run <code style="color:#FFB547">npm install &amp;&amp; npm run build</code>, then rebuild the server.
For live reload during development use <code style="color:#FFB547">npm run dev</code> and open http://localhost:5173.</p></div></body>`

// Handler serves files from the build and falls back to index.html for any
// other GET, so client-side routes (/stocks, /planner, …) load the app.
func Handler() http.Handler {
	root, _ := fs.Sub(dist, "dist")
	files := http.FileServer(http.FS(root))
	index, _ := fs.ReadFile(root, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && p != "index.html" && !strings.HasPrefix(p, ".") {
			if st, err := fs.Stat(root, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					// Vite fingerprints these file names, so they never change.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			// A missing file (has an extension) or an API-looking path is a real 404.
			if path.Ext(p) != "" || strings.HasPrefix(p, "v1/") || strings.HasPrefix(p, "auth/") {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if len(index) == 0 {
			w.Write([]byte(notBuilt))
			return
		}
		w.Write(index)
	})
}
