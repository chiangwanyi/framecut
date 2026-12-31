package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	ffmpegruntime "framecut/internal/ffmpeg"
	"framecut/internal/webui"
)

const (
	maxUploadBytes = int64(16) << 30 // 16 GiB
	maxActiveJobs  = 1               // 视频编码非常吃 CPU，顺序执行更稳定
)

type Config struct {
	DataDir string
	Version string
	Runtime *ffmpegruntime.Runtime
}

type Server struct {
	cfg Config
	rt  *ffmpegruntime.Runtime

	mu    sync.RWMutex
	media []*Media
	jobs  []*Job

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	queue      chan string
	jobCancels map[string]context.CancelFunc

	thumbMu    sync.Mutex
	thumbLocks map[string]*sync.Mutex

	proxySem chan struct{}
	mux      *http.ServeMux
}

// New 初始化数据目录、恢复历史状态并启动任务执行器。
func New(cfg Config) (*Server, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("缺少 FFmpeg 运行时")
	}
	if cfg.DataDir == "" {
		return nil, errors.New("缺少数据目录")
	}
	abs, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	cfg.DataDir = abs
	for _, dir := range []string{filepath.Join(cfg.DataDir, "media"), filepath.Join(cfg.DataDir, "outputs")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建数据目录失败: %w", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		cfg:        cfg,
		rt:         cfg.Runtime,
		ctx:        ctx,
		cancel:     cancel,
		queue:      make(chan string, 256),
		jobCancels: make(map[string]context.CancelFunc),
		thumbLocks: make(map[string]*sync.Mutex),
		proxySem:   make(chan struct{}, 2),
		mux:        http.NewServeMux(),
	}
	s.loadState()
	s.routes()
	s.wg.Add(1)
	go s.worker()
	return s, nil
}

func (s *Server) mediaRoot(dataDir string) string   { return filepath.Join(dataDir, "media") }
func (s *Server) outputsRoot(dataDir string) string { return filepath.Join(dataDir, "outputs") }

func (s *Server) mediaDir(id string) string { return filepath.Join(s.mediaRoot(s.cfg.DataDir), id) }

func (s *Server) jobDir(id string) string { return filepath.Join(s.outputsRoot(s.cfg.DataDir), id) }

func (s *Server) outputPath(j *Job) string {
	if j.OutputName == "" {
		return ""
	}
	return filepath.Join(s.jobDir(j.ID), j.OutputName)
}

// Close 取消正在进行的编码并等待工作协程退出。
func (s *Server) Close() {
	s.cancel()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		log.Println("[server] 等待后台任务退出超时")
	}
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			sw := &statusWriter{ResponseWriter: w, status: 200}
			start := time.Now()
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, rec)
					if !sw.wrote {
						writeError(sw, http.StatusInternalServerError, "服务器内部错误，请查看终端日志")
					}
				}
				if r.Method != http.MethodGet || sw.status >= 400 {
					log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
				}
			}()
			s.mux.ServeHTTP(sw, r)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(b)
}

// Unwrap 让 http.ServeContent 等能够访问底层 ResponseController。
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) routes() {
	mux := s.mux
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/system", s.handleSystem)

	mux.HandleFunc("GET /api/media", s.handleListMedia)
	mux.HandleFunc("POST /api/media/upload", s.handleUpload)
	mux.HandleFunc("GET /api/media/{id}", s.handleGetMedia)
	mux.HandleFunc("DELETE /api/media/{id}", s.handleDeleteMedia)
	mux.HandleFunc("GET /api/media/{id}/stream", s.handleMediaStream)
	mux.HandleFunc("GET /api/media/{id}/preview", s.handleMediaPreview)
	mux.HandleFunc("GET /api/media/{id}/proxy", s.handleMediaProxy)
	mux.HandleFunc("GET /api/media/{id}/thumb", s.handleMediaThumb)

	mux.HandleFunc("POST /api/roughcut/export", s.handleRoughCutExport)
	mux.HandleFunc("POST /api/compress", s.handleCompress)

	mux.HandleFunc("GET /api/jobs", s.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)
	mux.HandleFunc("DELETE /api/jobs/{id}", s.handleDeleteJob)
	mux.HandleFunc("GET /api/jobs/{id}/download", s.handleJobDownload)
	mux.HandleFunc("GET /api/jobs/{id}/stream", s.handleJobStream)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "接口不存在")
	})
	mux.Handle("/", webui.Handler())
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	display := s.rt.Version
	if i := strings.IndexByte(display, '-'); i > 0 {
		display = display[:i]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    "帧间 FrameCut",
		"version": s.cfg.Version,
		"ffmpeg": map[string]any{
			"version":        s.rt.Version,
			"displayVersion": display,
			"source":         s.rt.Source,
			"bundled":        s.rt.Source == "bundled",
		},
		"limits": map[string]any{
			"maxUploadBytes": maxUploadBytes,
		},
	})
}

// ---------- 状态持久化 ----------

func (s *Server) statePath() string { return filepath.Join(s.cfg.DataDir, "state.json") }

func (s *Server) loadState() {
	data, err := os.ReadFile(s.statePath())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[state] 读取失败: %v", err)
		}
		return
	}
	var st persistedState
	if err := json.Unmarshal(data, &st); err != nil {
		log.Printf("[state] 解析失败，将以空状态启动: %v", err)
		return
	}
	now := time.Now()
	changed := false
	for _, m := range st.Media {
		if m == nil || m.ID == "" {
			continue
		}
		dir := s.mediaDir(m.ID)
		if matches, _ := filepath.Glob(filepath.Join(dir, "source.*")); len(matches) > 0 {
			m.FilePath = matches[0]
		}
		if m.FilePath == "" {
			changed = true
			continue // 源文件已丢失，不展示失效素材
		}
		if m.ProxyStatus == "processing" || m.ProxyStatus == "ready" {
			proxy := filepath.Join(dir, "proxy.mp4")
			if st, err := os.Stat(proxy); err == nil && st.Size() > 0 {
				m.ProxyFile = proxy
				m.ProxyStatus = "ready"
			} else if m.BrowserPlayable {
				m.ProxyStatus = "none"
			} else {
				m.ProxyStatus = "failed"
				changed = true
			}
		}
		s.decorateMedia(m)
		s.media = append(s.media, m)
	}
	for _, j := range st.Jobs {
		if j == nil || j.ID == "" {
			continue
		}
		switch j.Status {
		case "queued", "running":
			j.Status = "failed"
			j.Stage = "已中断"
			j.Error = "服务重启导致任务中断，请重新提交导出"
			j.Speed = ""
			j.ETA = 0
			j.FinishedAt = &now
			changed = true
		case "done":
			if j.OutputName != "" {
				if st, err := os.Stat(filepath.Join(s.jobDir(j.ID), j.OutputName)); err != nil {
					j.Status = "failed"
					j.Stage = "输出文件已丢失"
					j.Error = "输出文件已被移除，请重新导出"
					changed = true
				} else {
					j.OutputSize = st.Size()
				}
			}
		}
		s.jobs = append(s.jobs, j)
	}
	if changed {
		s.mu.Lock()
		s.saveStateLocked()
		s.mu.Unlock()
	}
}

// saveStateLocked 必须以写锁调用。
func (s *Server) saveStateLocked() {
	st := persistedState{Version: 1, Media: s.media, Jobs: s.jobs}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		log.Printf("[state] 序列化失败: %v", err)
		return
	}
	tmp := s.statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		log.Printf("[state] 写入失败: %v", err)
		return
	}
	if err := os.Rename(tmp, s.statePath()); err != nil {
		// Windows 上目标被占用时重命名偶尔失败，退化为直接覆盖。
		if werr := os.WriteFile(s.statePath(), data, 0o644); werr != nil {
			log.Printf("[state] 保存失败: %v / %v", err, werr)
		}
		_ = os.Remove(tmp)
	}
}

func (s *Server) decorateMedia(m *Media) {
	m.SourceURL = "/api/media/" + m.ID + "/stream"
	if m.BrowserPlayable {
		m.PreviewURL = "/api/media/" + m.ID + "/stream"
		m.ProxyStatus = "none"
	} else if m.ProxyStatus == "ready" {
		m.PreviewURL = "/api/media/" + m.ID + "/proxy"
	} else {
		m.PreviewURL = ""
	}
	m.PosterURL = "/api/media/" + m.ID + "/thumb?i=1&n=10&w=640"
}

// ---------- 查询辅助 ----------

func (s *Server) mediaByIDLocked(id string) *Media {
	for _, m := range s.media {
		if m.ID == id {
			return m
		}
	}
	return nil
}

func (s *Server) jobByIDLocked(id string) *Job {
	for _, j := range s.jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func cloneMedia(m *Media) *Media {
	cp := *m
	return &cp
}

func cloneJob(j *Job) *Job {
	cp := *j
	if j.StartedAt != nil {
		t := *j.StartedAt
		cp.StartedAt = &t
	}
	if j.FinishedAt != nil {
		t := *j.FinishedAt
		cp.FinishedAt = &t
	}
	if j.Params != nil {
		params := make(map[string]any, len(j.Params))
		for k, v := range j.Params {
			params[k] = v
		}
		cp.Params = params
	}
	cp.Request = nil
	return &cp
}

func (s *Server) listMedia() []*Media {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Media, 0, len(s.media))
	for i := len(s.media) - 1; i >= 0; i-- {
		out = append(out, cloneMedia(s.media[i]))
	}
	return out
}

func (s *Server) listJobs() []*Job {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Job, 0, len(s.jobs))
	for i := len(s.jobs) - 1; i >= 0; i-- {
		out = append(out, cloneJob(s.jobs[i]))
	}
	return out
}

func (s *Server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"media": s.listMedia()})
}

func (s *Server) handleGetMedia(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	m := s.mediaByIDLocked(r.PathValue("id"))
	var view *Media
	if m != nil {
		view = cloneMedia(m)
	}
	s.mu.RUnlock()
	if view == nil {
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.listJobs()})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	j := s.jobByIDLocked(r.PathValue("id"))
	var view *Job
	if j != nil {
		view = cloneJob(j)
	}
	s.mu.RUnlock()
	if view == nil {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, view)
}
