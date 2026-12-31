package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var resolutionHeights = map[string]int{
	"original": 0,
	"1080p":    1080,
	"720p":     720,
	"480p":     480,
	"360p":     360,
}

var resolutionLabels = map[string]string{
	"original": "原始分辨率",
	"1080p":    "1080P",
	"720p":     "720P",
	"480p":     "480P",
	"360p":     "360P",
}

func parseAudioBitrate(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, "k")
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	switch n {
	case 64, 96, 128, 192, 256, 320:
		return n, true
	}
	return 0, false
}

func targetDimensions(media *Media, resolution string) (int, int) {
	h := resolutionHeights[resolution]
	if h == 0 || h >= media.Height {
		return media.Width, media.Height
	}
	w := int(math.Round(float64(media.Width) * float64(h) / float64(media.Height)))
	if w%2 == 1 {
		w++
	}
	return w, h
}

func (s *Server) handleCompress(w http.ResponseWriter, r *http.Request) {
	var req CompressRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Method != "size" && req.Method != "quality" {
		writeError(w, http.StatusBadRequest, "请选择「目标大小」或「画质优先」压缩方式")
		return
	}
	if req.Codec == "" {
		req.Codec = "h264"
	}
	if req.Codec != "h264" && req.Codec != "h265" {
		writeError(w, http.StatusBadRequest, "不支持的编码器")
		return
	}
	if req.Resolution == "" {
		req.Resolution = "original"
	}
	if _, ok := resolutionHeights[req.Resolution]; !ok {
		writeError(w, http.StatusBadRequest, "不支持的输出分辨率")
		return
	}
	if req.FPS == "" {
		req.FPS = "original"
	}
	switch req.FPS {
	case "original", "30", "25", "24":
	default:
		writeError(w, http.StatusBadRequest, "不支持的帧率")
		return
	}
	if req.Speed == "" {
		req.Speed = "medium"
	}
	switch req.Speed {
	case "veryfast", "medium", "slow":
	default:
		writeError(w, http.StatusBadRequest, "不支持的编码速度")
		return
	}
	if req.AudioBitrate == "" {
		req.AudioBitrate = "128k"
	}
	audioKbps, ok := parseAudioBitrate(req.AudioBitrate)
	if !ok {
		writeError(w, http.StatusBadRequest, "不支持的音频码率")
		return
	}
	s.mu.RLock()
	m := s.mediaByIDLocked(req.MediaID)
	var media *Media
	if m != nil {
		media = cloneMedia(m)
	}
	s.mu.RUnlock()
	if media == nil {
		writeError(w, http.StatusNotFound, "素材不存在")
		return
	}
	if media.Duration <= 0 {
		writeError(w, http.StatusBadRequest, "素材时长无效，无法压缩")
		return
	}
	req.AudioEnabled = req.AudioEnabled && media.HasAudio
	if !req.AudioEnabled {
		audioKbps = 0
	}

	videoKbps := 0
	if req.Method == "size" {
		if math.IsNaN(req.TargetMB) || math.IsInf(req.TargetMB, 0) || req.TargetMB < 0.1 {
			writeError(w, http.StatusBadRequest, "目标大小至少为 0.1 MB")
			return
		}
		if req.TargetMB > 102400 {
			writeError(w, http.StatusBadRequest, "目标大小过大（最大 100 GB）")
			return
		}
		totalKbps := req.TargetMB * 8192 / media.Duration
		videoKbps = int(math.Floor(totalKbps*0.97)) - audioKbps
		if videoKbps < 80 {
			minMB := math.Ceil(((80+float64(audioKbps))*media.Duration/8192/0.97)*10) / 10
			if minMB < 0.1 {
				minMB = 0.1
			}
			writeError(w, http.StatusBadRequest, fmt.Sprintf("目标大小过小：当前时长下至少需要约 %.1f MB，请调大目标或降低音频码率", minMB))
			return
		}
		if videoKbps > 200000 {
			writeError(w, http.StatusBadRequest, "目标大小过大（视频码率超过 200 Mbps），请调低目标")
			return
		}
	} else {
		if req.CRF == 0 {
			req.CRF = 23
		}
		if math.IsNaN(req.CRF) || req.CRF < 16 || req.CRF > 35 {
			writeError(w, http.StatusBadRequest, "CRF 取值范围为 16 – 35")
			return
		}
		req.CRF = math.Round(req.CRF)
	}

	codecLabel := map[string]string{"h264": "H.264", "h265": "H.265"}[req.Codec]
	now := time.Now()
	outName := fmt.Sprintf("%s_compressed_%s.mp4", sanitizeBaseName(media.Name), now.Format("20060102-150405"))
	summary := ""
	if req.Method == "size" {
		summary = fmt.Sprintf("目标 %.1f MB · %s · %s · %dkbps 视频 · 两遍编码", req.TargetMB, codecLabel, resolutionLabels[req.Resolution], videoKbps)
	} else {
		summary = fmt.Sprintf("画质优先 CRF %g · %s · %s · 单遍编码", req.CRF, codecLabel, resolutionLabels[req.Resolution])
	}
	audioLabel := "移除音频"
	if req.AudioEnabled {
		audioLabel = fmt.Sprintf("AAC %dkbps", audioKbps)
	}
	summary += " · " + audioLabel
	job := &Job{
		ID:          newID(12),
		Type:        "compress",
		Status:      "queued",
		Stage:       "排队中",
		MediaID:     media.ID,
		MediaName:   media.Name,
		Title:       "压缩导出 · " + media.Name,
		Summary:     summary,
		OutputName:  outName,
		TotalPasses: 1,
		CreatedAt:   now,
		Params: map[string]any{
			"method": req.Method, "targetMB": req.TargetMB, "crf": req.CRF, "codec": req.Codec,
			"resolution": req.Resolution, "fps": req.FPS, "audioEnabled": req.AudioEnabled,
			"audioBitrate": req.AudioBitrate, "speed": req.Speed, "videoKbps": videoKbps,
			"sourceSize": media.Size, "sourceDuration": media.Duration,
		},
	}
	if req.Method == "size" {
		job.TotalPasses = 2
	}
	if err := s.enqueueJob(job, req); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.mu.RLock()
	view := cloneJob(job)
	s.mu.RUnlock()
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) executeCompress(ctx context.Context, j *Job) error {
	var req CompressRequest
	if err := json.Unmarshal(j.Request, &req); err != nil {
		return errors.New("压缩参数损坏，请重新提交")
	}
	s.mu.RLock()
	m := s.mediaByIDLocked(req.MediaID)
	var media *Media
	if m != nil {
		media = cloneMedia(m)
	}
	s.mu.RUnlock()
	if media == nil {
		return errors.New("素材已被删除，无法压缩")
	}
	dir := s.jobDir(j.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建输出目录失败: %w", err)
	}
	out := filepath.Join(dir, j.OutputName)

	// 视频滤镜：先保证偶数尺寸，再按需缩放与限帧。
	filters := make([]string, 0, 2)
	targetH := resolutionHeights[req.Resolution]
	if targetH > 0 && targetH < media.Height {
		filters = append(filters, fmt.Sprintf("scale=-2:%d", targetH))
	} else {
		filters = append(filters, "scale=trunc(iw/2)*2:trunc(ih/2)*2")
	}
	if req.FPS != "original" {
		if f, err := strconv.Atoi(req.FPS); err == nil && f > 0 && math.Abs(float64(f)-media.FPS) > 0.05 {
			filters = append(filters, fmt.Sprintf("fps=%d", f))
		}
	}
	vf := strings.Join(filters, ",")
	encoder := "libx264"
	if req.Codec == "h265" {
		encoder = "libx265"
	}
	baseVideo := []string{"-vf", vf, "-c:v", encoder}
	if req.Codec == "h265" {
		baseVideo = append(baseVideo, "-x265-params", "log-level=error")
	}
	audioKbps, _ := parseAudioBitrate(req.AudioBitrate)
	audioArgs := []string{"-an"}
	if req.AudioEnabled && media.HasAudio {
		audioArgs = []string{"-c:a", "aac", "-b:a", fmt.Sprintf("%dk", audioKbps), "-ac", "2"}
	}
	fallbackW, fallbackH := targetDimensions(media, req.Resolution)
	codecShort := req.Codec

	if req.Method == "size" {
		totalKbps := req.TargetMB * 8192 / media.Duration
		audioTotal := 0
		if req.AudioEnabled && media.HasAudio {
			audioTotal = audioKbps
		}
		videoKbps := int(math.Floor(totalKbps*0.97)) - audioTotal
		if videoKbps < 80 {
			videoKbps = 80
		}
		bitrateArg := fmt.Sprintf("%dk", videoKbps)
		passLog := "x264pass"
		if req.Codec == "h265" {
			passLog = "x265pass"
		}
		// 第一遍：只分析，不输出。
		args1 := []string{"-i", media.FilePath, "-vf", vf, "-c:v", encoder}
		if req.Codec == "h265" {
			args1 = append(args1, "-x265-params", "log-level=error")
		}
		args1 = append(args1, "-preset", req.Speed, "-b:v", bitrateArg, "-pix_fmt", "yuv420p", "-pass", "1", "-passlogfile", passLog, "-an", "-f", "null", os.DevNull)
		if err := s.runFFmpeg(ctx, j.ID, ffmpegSpec{
			Args: args1, Dir: dir, Total: media.Duration, Base: 0, Span: 46,
			Stage: "第 1 遍 · 分析画面", Pass: 1, TotalPasses: 2,
		}); err != nil {
			return err
		}
		// 第二遍：正式编码输出。
		args2 := []string{"-i", media.FilePath, "-vf", vf, "-c:v", encoder}
		if req.Codec == "h265" {
			args2 = append(args2, "-x265-params", "log-level=error")
		}
		args2 = append(args2, "-preset", req.Speed, "-b:v", bitrateArg, "-pix_fmt", "yuv420p", "-pass", "2", "-passlogfile", passLog)
		if req.Codec == "h265" {
			args2 = append(args2, "-tag:v", "hvc1")
		}
		args2 = append(args2, audioArgs...)
		args2 = append(args2, "-movflags", "+faststart", "-f", "mp4", out)
		if err := s.runFFmpeg(ctx, j.ID, ffmpegSpec{
			Args: args2, Dir: dir, Total: media.Duration, Base: 46, Span: 54,
			Stage: "第 2 遍 · 编码输出", Pass: 2, TotalPasses: 2,
		}); err != nil {
			return err
		}
	} else {
		args := append([]string{"-i", media.FilePath}, baseVideo...)
		args = append(args, "-preset", req.Speed, "-crf", fmt.Sprintf("%.0f", req.CRF), "-pix_fmt", "yuv420p")
		if req.Codec == "h265" {
			args = append(args, "-tag:v", "hvc1")
		}
		args = append(args, audioArgs...)
		args = append(args, "-movflags", "+faststart", "-f", "mp4", out)
		if err := s.runFFmpeg(ctx, j.ID, ffmpegSpec{
			Args: args, Dir: dir, Total: media.Duration, Base: 0, Span: 100,
			Stage: fmt.Sprintf("正在压缩（CRF %.0f）", req.CRF), TotalPasses: 1,
		}); err != nil {
			return err
		}
	}

	info, perr := s.probeFile(ctx, out, ".mp4")
	if perr != nil || info == nil {
		if ctx.Err() != nil {
			return errJobCanceled
		}
		s.setOutputInfo(j.ID, nil, media.Duration, fallbackW, fallbackH, codecShort)
	} else {
		s.setOutputInfo(j.ID, info, media.Duration, fallbackW, fallbackH, codecShort)
	}
	return nil
}
