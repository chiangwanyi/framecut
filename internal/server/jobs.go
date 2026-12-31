package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errJobCanceled = errors.New("任务已取消")

// worker 串行执行队列中的编码任务，避免多个转码进程互相抢 CPU。
func (s *Server) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case id := <-s.queue:
			s.runJob(id)
		}
	}
}

func (s *Server) enqueueJob(j *Job, req any) error {
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	j.Request = raw
	s.mu.Lock()
	s.jobs = append(s.jobs, j)
	s.saveStateLocked()
	s.mu.Unlock()
	select {
	case s.queue <- j.ID:
		return nil
	default:
		s.mu.Lock()
		j.Status = "failed"
		j.Stage = "队列已满"
		j.Error = "同时排队的任务过多，请稍后重试"
		now := time.Now()
		j.FinishedAt = &now
		s.saveStateLocked()
		s.mu.Unlock()
		return errors.New("任务队列已满")
	}
}

func (s *Server) runJob(id string) {
	s.mu.Lock()
	j := s.jobByIDLocked(id)
	if j == nil || j.Status != "queued" {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.jobCancels[id] = cancel
	j.Status = "running"
	j.Stage = "准备中"
	now := time.Now()
	j.StartedAt = &now
	s.saveStateLocked()
	s.mu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.jobCancels, id)
		s.mu.Unlock()
	}()

	var err error
	switch j.Type {
	case "roughcut":
		err = s.executeRoughCut(ctx, j)
	case "compress":
		err = s.executeCompress(ctx, j)
	default:
		err = fmt.Errorf("未知的任务类型: %s", j.Type)
	}
	if err == nil {
		s.finalizeJobSuccess(id)
		return
	}
	s.finalizeJobFailure(id, err)
}

func (s *Server) finalizeJobSuccess(id string) {
	s.mu.Lock()
	j := s.jobByIDLocked(id)
	if j == nil {
		s.mu.Unlock()
		return
	}
	if j.Status == "canceled" {
		s.mu.Unlock()
		_ = os.RemoveAll(s.jobDir(id))
		return
	}
	outPath := s.outputPath(j)
	st, err := os.Stat(outPath)
	if err != nil || st.Size() == 0 {
		j.Status = "failed"
		j.Stage = "导出失败"
		j.Error = "未生成有效的输出文件"
		j.Speed = ""
		j.ETA = 0
		j.OutputName = ""
		now := time.Now()
		j.FinishedAt = &now
		s.saveStateLocked()
		s.mu.Unlock()
		_ = os.RemoveAll(s.jobDir(id))
		return
	}
	now := time.Now()
	j.Status = "done"
	j.Stage = "已完成"
	j.Progress = 100
	j.Speed = ""
	j.ETA = 0
	j.Error = ""
	j.OutputSize = st.Size()
	j.FinishedAt = &now
	s.saveStateLocked()
	s.mu.Unlock()
	s.cleanJobTemp(id)
}

func (s *Server) finalizeJobFailure(id string, err error) {
	s.mu.Lock()
	j := s.jobByIDLocked(id)
	if j == nil {
		s.mu.Unlock()
		_ = os.RemoveAll(s.jobDir(id))
		return
	}
	now := time.Now()
	j.Speed = ""
	j.ETA = 0
	j.FinishedAt = &now
	j.OutputName = ""
	if j.Status == "canceled" || errors.Is(err, errJobCanceled) || errors.Is(err, context.Canceled) {
		j.Status = "canceled"
		j.Stage = "已取消"
		j.Error = ""
	} else {
		j.Status = "failed"
		j.Stage = "导出失败"
		msg := err.Error()
		if msg == "" {
			msg = "未知错误"
		}
		j.Error = msg
		log.Printf("[job] %s 失败: %v", id, err)
	}
	s.saveStateLocked()
	s.mu.Unlock()
	_ = os.RemoveAll(s.jobDir(id))
}

func (s *Server) cleanJobTemp(id string) {
	dir := s.jobDir(id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".mbtree") || strings.HasSuffix(name, ".tmp") {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

type jobProgress struct {
	Progress    float64
	Speed       string
	ETA         float64
	Stage       string
	Pass        int
	TotalPasses int
}

func (s *Server) updateProgress(id string, p jobProgress) {
	s.mu.Lock()
	if j := s.jobByIDLocked(id); j != nil && j.Status == "running" {
		if p.Progress > j.Progress {
			j.Progress = math.Min(99.4, p.Progress)
		}
		if p.Speed != "" {
			j.Speed = p.Speed
		}
		j.ETA = p.ETA
		if p.Stage != "" {
			j.Stage = p.Stage
		}
		if p.Pass > 0 {
			j.Pass = p.Pass
			j.TotalPasses = p.TotalPasses
		}
	}
	s.mu.Unlock()
}

type ffmpegSpec struct {
	Args        []string
	Dir         string
	Total       float64 // 输出总时长（秒），用于换算进度
	Base        float64 // 本次进度起点（0-100）
	Span        float64 // 本次进度跨度
	Stage       string
	Pass        int
	TotalPasses int
}

// runFFmpeg 执行一次 ffmpeg 调用并把 -progress 输出换算为任务进度。
func (s *Server) runFFmpeg(ctx context.Context, jobID string, spec ffmpegSpec) error {
	if err := ctx.Err(); err != nil {
		return errJobCanceled
	}
	args := append([]string{"-hide_banner", "-nostdin", "-y", "-progress", "pipe:1", "-nostats"}, spec.Args...)
	cmd := exec.CommandContext(ctx, s.rt.FFmpeg, args...)
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr := &tailBuffer{max: 12 * 1024}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 FFmpeg: %w", err)
	}

	total := spec.Total
	if total <= 0 {
		total = 1
	}
	span := spec.Span
	if span <= 0 {
		span = 100 - spec.Base
	}
	stage := spec.Stage
	pass := spec.Pass
	totalPasses := spec.TotalPasses
	base := spec.Base

	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		var outSec, speed float64
		var lastEmit time.Time
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			key, val, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch key {
			case "out_time_us", "out_time_ms":
				if v, err := strconv.ParseFloat(val, 64); err == nil && v >= 0 {
					outSec = v / 1_000_000
				}
			case "speed":
				if strings.HasSuffix(val, "x") {
					speed = parseFloat(strings.TrimSuffix(val, "x"))
				} else {
					speed = 0
				}
			case "progress":
				if val != "continue" && val != "end" {
					continue
				}
				now := time.Now()
				if val == "continue" && now.Sub(lastEmit) < 180*time.Millisecond {
					continue
				}
				lastEmit = now
				frac := clampFloat(outSec/total, 0, 1)
				if val == "end" {
					frac = 1
				}
				sp := ""
				eta := 0.0
				if speed > 0 {
					sp = fmt.Sprintf("%.2fx", speed)
					if val != "end" && total > outSec {
						eta = (total - outSec) / speed
					}
				}
				s.updateProgress(jobID, jobProgress{
					Progress:    base + span*frac,
					Speed:       sp,
					ETA:         eta,
					Stage:       stage,
					Pass:        pass,
					TotalPasses: totalPasses,
				})
			}
		}
	}()

	<-scanDone
	waitErr := cmd.Wait()
	if waitErr != nil {
		if ctx.Err() != nil {
			return errJobCanceled
		}
		return errors.New(friendlyFFmpegError(stderr.String(), waitErr))
	}
	if ctx.Err() != nil {
		return errJobCanceled
	}
	return nil
}

func friendlyFFmpegError(stderr string, waitErr error) string {
	lines := nonEmptyLines(stderr)
	msg := ""
	// 优先寻找明确的错误行。
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		low := strings.ToLower(l)
		if strings.Contains(low, "error") || strings.Contains(low, "invalid") || strings.Contains(low, "unable") ||
			strings.Contains(low, "not supported") || strings.Contains(low, "no such file") || strings.Contains(low, "unknown encoder") {
			msg = l
			break
		}
	}
	if msg == "" && len(lines) > 0 {
		msg = lines[len(lines)-1]
	}
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "no space left"):
		return "磁盘空间不足，无法写出输出文件"
	case strings.Contains(low, "unknown encoder") || strings.Contains(low, "encoder not found"):
		return "内置 FFmpeg 不支持所选编码器"
	case strings.Contains(low, "permission denied"):
		return "没有写入输出文件的权限，请检查数据目录"
	}
	// 去掉 ffmpeg 的方括号前缀，保留关键信息。
	msg = strings.TrimSpace(strings.TrimPrefix(msg, "["))
	if len(msg) > 220 {
		msg = msg[:220] + "…"
	}
	if msg == "" {
		return "FFmpeg 执行失败：" + waitErr.Error()
	}
	return "FFmpeg 执行失败：" + msg
}

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.max:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// ---------- 任务接口 ----------

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	j := s.jobByIDLocked(id)
	if j == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	if j.Status != "queued" && j.Status != "running" {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "任务已经结束，无需取消")
		return
	}
	wasQueued := j.Status == "queued"
	now := time.Now()
	j.Status = "canceled"
	j.Stage = "已取消"
	j.Speed = ""
	j.ETA = 0
	j.FinishedAt = &now
	cancel := s.jobCancels[id]
	view := cloneJob(j)
	s.saveStateLocked()
	s.mu.Unlock()
	if !wasQueued && cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	idx := -1
	for i, j := range s.jobs {
		if j.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	if s.jobs[idx].Status == "queued" || s.jobs[idx].Status == "running" {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "任务正在进行中，请先取消后再删除")
		return
	}
	s.jobs = append(s.jobs[:idx], s.jobs[idx+1:]...)
	s.saveStateLocked()
	s.mu.Unlock()
	_ = os.RemoveAll(s.jobDir(id))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) jobFileForResponse(w http.ResponseWriter, r *http.Request, disposition string) {
	id := r.PathValue("id")
	s.mu.RLock()
	j := s.jobByIDLocked(id)
	var path, name, status string
	if j != nil {
		status = j.Status
		name = j.OutputName
		if j.OutputName != "" {
			path = s.outputPath(j)
		}
	}
	s.mu.RUnlock()
	if j == nil {
		writeError(w, http.StatusNotFound, "任务不存在")
		return
	}
	if status != "done" || path == "" {
		writeError(w, http.StatusConflict, "任务尚未完成，暂无输出文件")
		return
	}
	if _, err := os.Stat(path); err != nil {
		writeError(w, http.StatusNotFound, "输出文件已被移除")
		return
	}
	serveMediaFile(w, r, path, name, disposition)
}

func (s *Server) handleJobDownload(w http.ResponseWriter, r *http.Request) {
	s.jobFileForResponse(w, r, "attachment")
}

func (s *Server) handleJobStream(w http.ResponseWriter, r *http.Request) {
	s.jobFileForResponse(w, r, "inline")
}
