// Package webui 把前端构建产物嵌入 Go 可执行文件，并提供 SPA 静态资源服务。
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var distFS embed.FS

// Handler 返回托管前端 SPA 的处理器：静态文件直接返回，未知路径回退到 index.html。
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "frontend assets unavailable", http.StatusInternalServerError)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		name := strings.TrimPrefix(clean, "/")
		if name == "" {
			serveIndex(w, r, sub)
			return
		}
		info, err := fs.Stat(sub, name)
		if err != nil || info.IsDir() {
			// 带扩展名的资源缺失时返回 404，避免把 JS/CSS 误当成 HTML。
			if strings.Contains(path.Base(name), ".") && !strings.HasSuffix(name, ".html") {
				http.NotFound(w, r)
				return
			}
			serveIndex(w, r, sub)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		http.ServeContent(w, r, name, info.ModTime(), mustOpen(sub, name))
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, sub fs.FS) {
	data, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		http.Error(w, "frontend not built", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(data))
}

type readSeekCloser struct {
	*bytes.Reader
}

func (readSeekCloser) Close() error { return nil }

func mustOpen(sub fs.FS, name string) *readSeekCloser {
	data, err := fs.ReadFile(sub, name)
	if err != nil {
		return &readSeekCloser{bytes.NewReader(nil)}
	}
	return &readSeekCloser{bytes.NewReader(data)}
}
