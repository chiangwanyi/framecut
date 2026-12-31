package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var allowedVideoExt = map[string]bool{
	".mp4": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true,
	".m4v": true, ".ts": true, ".mts": true, ".mpg": true, ".mpeg": true,
	".flv": true, ".wmv": true, ".3gp": true,
}

type probeInfo struct {
	Duration        float64
	Width           int
	Height          int
	FPS             float64
	VideoCodec      string
	AudioCodec      string
	HasAudio        bool
	Channels        int
	SampleRate      int
	Bitrate         int64
	Container       string
	Rotation        int
	PixFmt          string
	BrowserPlayable bool
	FastCopyOK      bool
	FastCopyReason  string
}

type probeOutput struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		BitRate    string `json:"bit_rate"`
		Size       string `json:"size"`
	} `json:"format"`
	Streams []probeStream `json:"streams"`
}

type probeStream struct {
	CodecType    string            `json:"codec_type"`
	CodecName    string            `json:"codec_name"`
	PixFmt       string            `json:"pix_fmt"`
	Width        int               `json:"width"`
	Height       int               `json:"height"`
	AvgFrameRate string            `json:"avg_frame_rate"`
	RFrameRate   string            `json:"r_frame_rate"`
	Duration     string            `json:"duration"`
	BitRate      string            `json:"bit_rate"`
	SampleRate   string            `json:"sample_rate"`
	Channels     int               `json:"channels"`
	Tags         map[string]string `json:"tags"`
	SideDataList []struct {
		Rotation float64 `json:"rotation"`
	} `json:"side_data_list"`
	Disposition map[string]int `json:"disposition"`
}

func (s *Server) probeFile(ctx context.Context, path, ext string) (*probeInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, s.rt.FFprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := err.Error()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			lines := nonEmptyLines(stderr.String())
			if len(lines) == 0 {
				lines = nonEmptyLines(string(ee.Stderr))
			}
			if len(lines) > 0 {
				msg = lines[len(lines)-1]
			}
		}
		return nil, fmt.Errorf("ffprobe: %s", msg)
	}
	var po probeOutput
	if err := json.Unmarshal(out, &po); err != nil {
		return nil, fmt.Errorf("解析探测结果失败: %w", err)
	}
	var vs, as *probeStream
	for i := range po.Streams {
		st := &po.Streams[i]
		switch st.CodecType {
		case "video":
			if vs == nil && st.Disposition["attached_pic"] != 1 {
				vs = st
			}
		case "audio":
			if as == nil {
				as = st
			}
		}
	}
	if vs == nil {
		return nil, errors.New("文件中没有可用的视频轨道")
	}
	info := &probeInfo{
		VideoCodec: strings.ToLower(vs.CodecName),
		PixFmt:     strings.ToLower(vs.PixFmt),
		Width:      vs.Width,
		Height:     vs.Height,
		Container:  normalizeContainer(po.Format.FormatName, ext),
	}
	if info.Width <= 0 || info.Height <= 0 {
		return nil, errors.New("无法识别视频分辨率")
	}
	info.Duration = parseFloat(po.Format.Duration)
	if info.Duration <= 0 {
		info.Duration = parseFloat(vs.Duration)
	}
	if info.Duration <= 0 {
		if as != nil {
			info.Duration = parseFloat(as.Duration)
		}
	}
	if info.Duration <= 0 {
		return nil, errors.New("无法识别视频时长")
	}
	info.FPS = parseRatio(vs.AvgFrameRate)
	if info.FPS <= 0 || info.FPS > 240 {
		info.FPS = parseRatio(vs.RFrameRate)
	}
	if info.FPS > 240 || info.FPS < 0 {
		info.FPS = 0
	}
	info.FPS = math.Round(info.FPS*1000) / 1000

	rot := 0
	if v, err := strconv.ParseFloat(strings.TrimSpace(vs.Tags["rotate"]), 64); err == nil {
		rot = int(math.Round(v))
	}
	if rot == 0 {
		for _, sd := range vs.SideDataList {
			if sd.Rotation != 0 {
				rot = int(math.Round(sd.Rotation))
				break
			}
		}
	}
	rot = ((rot % 360) + 360) % 360
	info.Rotation = rot
	if rot == 90 || rot == 270 {
		info.Width, info.Height = info.Height, info.Width
	}

	if as != nil {
		info.HasAudio = true
		info.AudioCodec = strings.ToLower(as.CodecName)
		info.Channels = as.Channels
		info.SampleRate = int(parseFloat(as.SampleRate))
	}
	if st, err := os.Stat(path); err == nil {
		info.Bitrate = int64(parseFloat(po.Format.BitRate))
		if info.Bitrate <= 0 {
			info.Bitrate = int64(float64(st.Size()) * 8 / info.Duration)
		}
	}
	info.BrowserPlayable = isBrowserPlayable(info)
	info.FastCopyOK, info.FastCopyReason = fastCopySupport(info)
	return info, nil
}

func isBrowserPlayable(p *probeInfo) bool {
	hasAudio := !p.HasAudio || p.AudioCodec == "aac" || p.AudioCodec == "mp3"
	switch p.Container {
	case "MP4", "MOV":
		return p.VideoCodec == "h264" && (p.PixFmt == "yuv420p" || p.PixFmt == "yuvj420p") && hasAudio
	case "WEBM":
		okV := p.VideoCodec == "vp8" || p.VideoCodec == "vp9" || p.VideoCodec == "av1"
		okA := !p.HasAudio || p.AudioCodec == "opus" || p.AudioCodec == "vorbis"
		return okV && okA
	}
	return false
}

func fastCopySupport(p *probeInfo) (bool, string) {
	switch p.VideoCodec {
	case "h264", "hevc", "mpeg4", "av1", "vp9":
	default:
		return false, fmt.Sprintf("视频编码为 %s，无法直接封装为 MP4", strings.ToUpper(p.VideoCodec))
	}
	if p.HasAudio {
		switch p.AudioCodec {
		case "aac", "mp3":
		default:
			return false, fmt.Sprintf("音频编码为 %s，快速拼接仅支持 AAC / MP3", strings.ToUpper(p.AudioCodec))
		}
	}
	return true, ""
}

func normalizeContainer(formatName, ext string) string {
	e := strings.TrimPrefix(strings.ToLower(ext), ".")
	switch e {
	case "mp4", "m4v":
		return "MP4"
	case "mov":
		return "MOV"
	case "mkv":
		return "MKV"
	case "webm":
		return "WEBM"
	case "avi":
		return "AVI"
	case "ts", "mts":
		return "TS"
	case "flv":
		return "FLV"
	case "wmv":
		return "WMV"
	case "mpg", "mpeg":
		return "MPG"
	case "3gp":
		return "3GP"
	}
	f := strings.ToLower(formatName)
	switch {
	case strings.Contains(f, "mp4"):
		return "MP4"
	case strings.Contains(f, "matroska"):
		return "MKV"
	case strings.Contains(f, "avi"):
		return "AVI"
	case strings.Contains(f, "mpegts"):
		return "TS"
	case strings.Contains(f, "flv"):
		return "FLV"
	}
	if f == "" {
		return "VIDEO"
	}
	if i := strings.IndexByte(f, ','); i > 0 {
		f = f[:i]
	}
	return strings.ToUpper(f)
}

func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func parseRatio(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if i := strings.IndexByte(s, '/'); i > 0 {
		a, err1 := strconv.ParseFloat(s[:i], 64)
		b, err2 := strconv.ParseFloat(s[i+1:], 64)
		if err1 == nil && err2 == nil && b != 0 {
			return a / b
		}
		return 0
	}
	return parseFloat(s)
}

func nonEmptyLines(s string) []string {
	raw := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// handleUpload 以流式方式接收视频文件，探测元数据后加入素材库。
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "上传请求格式不正确")
		return
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				writeError(w, http.StatusRequestEntityTooLarge, "文件超过 16 GB 上限")
				return
			}
			writeError(w, http.StatusBadRequest, "读取上传内容失败")
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		origName := cleanDisplayName(part.FileName())
		ext := strings.ToLower(filepath.Ext(origName))
		if ext == "" || !allowedVideoExt[ext] {
			part.Close()
			writeError(w, http.StatusBadRequest, fmt.Sprintf("暂不支持 %s 格式，请导入 MP4 / MOV / MKV / AVI / WebM 等常见视频", ext))
			return
		}

		id := newID(12)
		dir := s.mediaDir(id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			part.Close()
			writeError(w, http.StatusInternalServerError, "创建素材目录失败")
			return
		}
		tmp := filepath.Join(dir, "upload.tmp")
		out, err := os.Create(tmp)
		if err != nil {
			part.Close()
			_ = os.RemoveAll(dir)
			writeError(w, http.StatusInternalServerError, "保存上传文件失败")
			return
		}
		n, copyErr := io.Copy(out, io.LimitReader(part, maxUploadBytes+1))
		closeErr := out.Close()
		part.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.RemoveAll(dir)
			var mbe *http.MaxBytesError
			if errors.As(copyErr, &mbe) {
				writeError(w, http.StatusRequestEntityTooLarge, "文件超过 16 GB 上限")
				return
			}
			writeError(w, http.StatusBadRequest, "上传中断，文件未能完整保存")
			return
		}
		if n > maxUploadBytes {
			_ = os.RemoveAll(dir)
			writeError(w, http.StatusRequestEntityTooLarge, "文件超过 16 GB 上限")
			return
		}
		if n == 0 {
			_ = os.RemoveAll(dir)
			writeError(w, http.StatusBadRequest, "文件内容为空")
			return
		}
		info, err := s.probeFile(r.Context(), tmp, ext)
		if err != nil {
			log.Printf("[upload] 探测失败 %s: %v", origName, err)
			_ = os.RemoveAll(dir)
			writeError(w, http.StatusBadRequest, "无法解析该文件，请确认它是完整、有效的视频")
			return
		}
		srcName := "source" + ext
		srcPath := filepath.Join(dir, srcName)
		if err := os.Rename(tmp, srcPath); err != nil {
			_ = os.RemoveAll(dir)
			writeError(w, http.StatusInternalServerError, "保存素材文件失败")
			return
		}
		m := &Media{
			ID:              id,
			Name:            origName,
			Size:            n,
			Duration:        info.Duration,
			Width:           info.Width,
			Height:          info.Height,
			FPS:             info.FPS,
			VideoCodec:      info.VideoCodec,
			AudioCodec:      info.AudioCodec,
			HasAudio:        info.HasAudio,
			Channels:        info.Channels,
			SampleRate:      info.SampleRate,
			Bitrate:         info.Bitrate,
			Container:       info.Container,
			Rotation:        info.Rotation,
			BrowserPlayable: info.BrowserPlayable,
			FastCopyOK:      info.FastCopyOK,
			FastCopyReason:  info.FastCopyReason,
			ProxyStatus:     "none",
			CreatedAt:       time.Now(),
			FilePath:        srcPath,
		}
		needProxy := !m.BrowserPlayable
		if needProxy {
			m.ProxyStatus = "processing"
		}
		s.decorateMedia(m)

		s.mu.Lock()
		s.media = append(s.media, m)
		s.saveStateLocked()
		s.mu.Unlock()
		if needProxy {
			s.startProxy(m)
		}
		writeJSON(w, http.StatusCreated, m)
		return
	}
	writeError(w, http.StatusBadRequest, "请求中没有找到视频文件")
}

func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	idx := -1
	for i, m := range s.media {
		if m.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	for _, j := range s.jobs {
		if j.MediaID == id && (j.Status == "queued" || j.Status == "running") {
			s.mu.Unlock()
			writeError(w, http.StatusConflict, "该素材正在导出中，请先取消对应任务")
			return
		}
	}
	if s.media[idx].ProxyStatus == "processing" {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "正在生成预览代理，请稍候再删除")
		return
	}
	s.media = append(s.media[:idx], s.media[idx+1:]...)
	s.saveStateLocked()
	s.mu.Unlock()
	if err := os.RemoveAll(s.mediaDir(id)); err != nil {
		log.Printf("[media] 删除素材目录失败: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMediaStream(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	m := s.mediaByIDLocked(r.PathValue("id"))
	var path, name string
	if m != nil {
		path, name = m.FilePath, m.Name
	}
	s.mu.RUnlock()
	if m == nil {
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	serveMediaFile(w, r, path, name, "inline")
}

func (s *Server) handleMediaPreview(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	m := s.mediaByIDLocked(r.PathValue("id"))
	var path, name string
	var ok bool
	if m != nil {
		if m.BrowserPlayable {
			path, name, ok = m.FilePath, m.Name, true
		} else if m.ProxyStatus == "ready" && m.ProxyFile != "" {
			path, name, ok = m.ProxyFile, "preview.mp4", true
		}
	}
	s.mu.RUnlock()
	if m == nil {
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, "预览代理尚未就绪")
		return
	}
	serveMediaFile(w, r, path, name, "inline")
}

func (s *Server) handleMediaProxy(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	m := s.mediaByIDLocked(r.PathValue("id"))
	var path string
	if m != nil {
		path = m.ProxyFile
	}
	s.mu.RUnlock()
	if m == nil {
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	if path == "" {
		writeError(w, http.StatusNotFound, "预览代理尚未生成")
		return
	}
	serveMediaFile(w, r, path, "preview.mp4", "inline")
}

func (s *Server) handleMediaThumb(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.RLock()
	m := s.mediaByIDLocked(id)
	var src string
	var duration float64
	if m != nil {
		src, duration = m.FilePath, m.Duration
	}
	s.mu.RUnlock()
	if m == nil {
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	q := r.URL.Query()
	width := 320
	if v, err := strconv.Atoi(q.Get("w")); err == nil {
		width = v
	}
	if width < 120 {
		width = 120
	}
	if width > 1280 {
		width = 1280
	}
	var t float64
	if raw := q.Get("t"); raw != "" {
		t = parseFloat(raw)
	} else {
		n, _ := strconv.Atoi(q.Get("n"))
		i, _ := strconv.Atoi(q.Get("i"))
		if n <= 0 {
			n = 1
		}
		if n > 48 {
			n = 48
		}
		if i < 0 {
			i = 0
		}
		if i >= n {
			i = n - 1
		}
		t = duration * (float64(i) + 0.5) / float64(n)
	}
	if t < 0 {
		t = 0
	}
	if duration > 0 && t > duration-0.05 {
		t = math.Max(0, duration-0.05)
	}
	ms := int(math.Round(t * 1000))
	cache := filepath.Join(s.mediaDir(id), "thumbs", fmt.Sprintf("t%d-w%d.jpg", ms, width))

	if st, err := os.Stat(cache); err != nil || st.Size() == 0 {
		lock := s.thumbLock(cache)
		lock.Lock()
		defer lock.Unlock()
		if st, err := os.Stat(cache); err != nil || st.Size() == 0 {
			if err := s.generateThumb(r.Context(), src, cache, t, width); err != nil {
				log.Printf("[thumb] 生成失败 media=%s t=%.2f: %v", id, t, err)
				writeError(w, http.StatusInternalServerError, "缩略图生成失败")
				return
			}
		}
	}
	st, err := os.Stat(cache)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "缩略图读取失败")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	f, err := os.Open(cache)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "缩略图读取失败")
		return
	}
	defer f.Close()
	http.ServeContent(w, r, "thumb.jpg", st.ModTime(), f)
}

func (s *Server) thumbLock(key string) *sync.Mutex {
	s.thumbMu.Lock()
	defer s.thumbMu.Unlock()
	l, ok := s.thumbLocks[key]
	if !ok {
		l = &sync.Mutex{}
		s.thumbLocks[key] = l
	}
	return l
}

func (s *Server) generateThumb(ctx context.Context, src, cache string, t float64, width int) error {
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	tmp := cache + "." + newID(6) + ".tmp.jpg"
	defer os.Remove(tmp)
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-ss", strconv.FormatFloat(t, 'f', 3, 64),
		"-i", src,
		"-frames:v", "1",
		"-vf", fmt.Sprintf("scale='min(%d,iw)':-2", width),
		"-q:v", "4",
		"-f", "image2", tmp,
	}
	cmd := exec.CommandContext(cctx, s.rt.FFmpeg, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Rename(tmp, cache)
}

// startProxy 为浏览器无法直接播放的素材生成 H.264 预览代理。
func (s *Server) startProxy(m *Media) {
	id, src, hasAudio := m.ID, m.FilePath, m.HasAudio
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		select {
		case s.proxySem <- struct{}{}:
			defer func() { <-s.proxySem }()
		case <-s.ctx.Done():
			return
		}
		dir := s.mediaDir(id)
		tmp := filepath.Join(dir, "proxy.tmp.mp4")
		dst := filepath.Join(dir, "proxy.mp4")
		_ = os.Remove(tmp)
		args := []string{
			"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
			"-i", src,
			"-vf", "scale=-2:'trunc(min(ih,720)/2)*2'",
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "26", "-pix_fmt", "yuv420p",
		}
		if hasAudio {
			args = append(args, "-c:a", "aac", "-b:a", "128k", "-ac", "2")
		} else {
			args = append(args, "-an")
		}
		args = append(args, "-movflags", "+faststart", "-f", "mp4", tmp)
		cctx, cancel := context.WithTimeout(s.ctx, 30*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(cctx, s.rt.FFmpeg, args...)
		out, err := cmd.CombinedOutput()
		if err == nil {
			err = os.Rename(tmp, dst)
		} else {
			_ = os.Remove(tmp)
			if cctx.Err() == nil {
				log.Printf("[proxy] 生成预览代理失败 media=%s: %v: %s", id, err, tailString(string(out), 400))
			}
		}
		s.mu.Lock()
		if m := s.mediaByIDLocked(id); m != nil {
			if err == nil {
				m.ProxyFile = dst
				m.ProxyStatus = "ready"
			} else if s.ctx.Err() == nil {
				m.ProxyStatus = "failed"
			}
			s.decorateMedia(m)
			s.saveStateLocked()
		}
		s.mu.Unlock()
	}()
}

func mediaContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".ts", ".mts":
		return "video/mp2t"
	case ".flv":
		return "video/x-flv"
	case ".wmv":
		return "video/x-ms-wmv"
	case ".mpg", ".mpeg":
		return "video/mpeg"
	case ".3gp":
		return "video/3gpp"
	}
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func serveMediaFile(w http.ResponseWriter, r *http.Request, path, name, disposition string) {
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "文件不存在或已被移除")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取文件失败")
		return
	}
	w.Header().Set("Content-Type", mediaContentType(path))
	if cd := mime.FormatMediaType(disposition, map[string]string{"filename": name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func tailString(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}
