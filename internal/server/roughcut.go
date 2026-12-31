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
	"sort"
	"strings"
	"time"
)

func (s *Server) handleRoughCutExport(w http.ResponseWriter, r *http.Request) {
	var req RoughCutRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Mode == "" {
		req.Mode = "precise"
	}
	if req.Quality == "" {
		req.Quality = "balanced"
	}
	if req.Mode != "precise" && req.Mode != "fast" {
		writeError(w, http.StatusBadRequest, "不支持的导出模式")
		return
	}
	switch req.Quality {
	case "high", "balanced", "small":
	default:
		writeError(w, http.StatusBadRequest, "不支持的导出画质")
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
	if len(req.Segments) == 0 {
		writeError(w, http.StatusBadRequest, "至少需要保留一个片段")
		return
	}
	if len(req.Segments) > 200 {
		writeError(w, http.StatusBadRequest, "片段数量过多（最多 200 个）")
		return
	}
	segments := make([]Segment, 0, len(req.Segments))
	total := 0.0
	for _, seg := range req.Segments {
		if math.IsNaN(seg.Start) || math.IsNaN(seg.End) || math.IsInf(seg.Start, 0) || math.IsInf(seg.End, 0) {
			writeError(w, http.StatusBadRequest, "片段的时间范围无效")
			return
		}
		start := clampFloat(seg.Start, 0, media.Duration)
		end := clampFloat(seg.End, 0, media.Duration)
		if end-start < 0.05 {
			writeError(w, http.StatusBadRequest, "存在过短的片段（至少 0.05 秒），请调整剪切点")
			return
		}
		segments = append(segments, Segment{Start: roundMillis(start), End: roundMillis(end)})
		total += end - start
	}
	// 源时间轴上不允许重叠（输出顺序可以任意）。
	bySource := append([]Segment(nil), segments...)
	sort.Slice(bySource, func(i, j int) bool { return bySource[i].Start < bySource[j].Start })
	for i := 1; i < len(bySource); i++ {
		if bySource[i].Start < bySource[i-1].End-0.02 {
			writeError(w, http.StatusBadRequest, "片段在源时间线上存在重叠，请重新拆分")
			return
		}
	}
	if req.Mode == "fast" && !media.FastCopyOK {
		reason := media.FastCopyReason
		if reason == "" {
			reason = "当前素材的编码格式不支持直接拼接"
		}
		writeError(w, http.StatusBadRequest, reason+"，请改用「精准重编码」")
		return
	}
	if req.Mode == "fast" && len(segments) > 60 {
		writeError(w, http.StatusBadRequest, "快速拼接最多支持 60 个片段，请减少片段或改用精准重编码")
		return
	}

	now := time.Now()
	base := sanitizeBaseName(media.Name)
	outName := fmt.Sprintf("%s_cut_%s.mp4", base, now.Format("20060102-150405"))
	modeLabel := "精准重编码"
	summary := ""
	switch req.Mode {
	case "precise":
		qLabel := map[string]string{"high": "高画质 CRF 18", "balanced": "均衡 CRF 21", "small": "小体积 CRF 24"}[req.Quality]
		summary = fmt.Sprintf("%s · %s · %d 个片段 · %s · H.264", modeLabel, qLabel, len(segments), fmtClock(total))
	case "fast":
		modeLabel = "快速拼接"
		summary = fmt.Sprintf("%s · 不重编码 · %d 个片段 · %s · 切点对齐关键帧", modeLabel, len(segments), fmtClock(total))
	}
	job := &Job{
		ID:          newID(12),
		Type:        "roughcut",
		Status:      "queued",
		Stage:       "排队中",
		MediaID:     media.ID,
		MediaName:   media.Name,
		Title:       "粗剪导出 · " + media.Name,
		Summary:     summary,
		OutputName:  outName,
		TotalPasses: 1,
		CreatedAt:   now,
		Params: map[string]any{
			"mode": req.Mode, "quality": req.Quality, "segments": len(segments),
			"duration": round1(total), "width": media.Width, "height": media.Height,
		},
	}
	cleanReq := RoughCutRequest{MediaID: media.ID, Segments: segments, Mode: req.Mode, Quality: req.Quality}
	if err := s.enqueueJob(job, cleanReq); err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.mu.RLock()
	view := cloneJob(job)
	s.mu.RUnlock()
	writeJSON(w, http.StatusCreated, view)
}

func roundMillis(v float64) float64 {
	return math.Round(v*1000) / 1000
}

func (s *Server) setOutputInfo(id string, info *probeInfo, fallbackDur float64, fallbackW, fallbackH int, fallbackCodec string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobByIDLocked(id)
	if j == nil || j.Status != "running" {
		return
	}
	if info != nil {
		j.OutputDuration = info.Duration
		j.OutputWidth = info.Width
		j.OutputHeight = info.Height
		j.OutputCodec = info.VideoCodec
		return
	}
	j.OutputDuration = fallbackDur
	j.OutputWidth = fallbackW
	j.OutputHeight = fallbackH
	j.OutputCodec = fallbackCodec
}

func (s *Server) executeRoughCut(ctx context.Context, j *Job) error {
	var req RoughCutRequest
	if err := json.Unmarshal(j.Request, &req); err != nil {
		return errors.New("导出参数损坏，请重新提交")
	}
	s.mu.RLock()
	m := s.mediaByIDLocked(req.MediaID)
	var media *Media
	if m != nil {
		media = cloneMedia(m)
	}
	s.mu.RUnlock()
	if media == nil {
		return errors.New("素材已被删除，无法导出")
	}
	dir := s.jobDir(j.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建输出目录失败: %w", err)
	}
	out := filepath.Join(dir, j.OutputName)
	total := 0.0
	for _, seg := range req.Segments {
		total += seg.End - seg.Start
	}
	var err error
	if req.Mode == "fast" {
		err = s.executeRoughCutFast(ctx, j, media, req, dir, out, total)
	} else {
		err = s.executeRoughCutPrecise(ctx, j, media, req, out, total)
	}
	if err != nil {
		return err
	}
	info, perr := s.probeFile(ctx, out, ".mp4")
	if perr != nil || info == nil {
		if ctx.Err() != nil {
			return errJobCanceled
		}
		s.setOutputInfo(j.ID, nil, total, media.Width, media.Height, "h264")
	} else {
		s.setOutputInfo(j.ID, info, total, media.Width, media.Height, "h264")
	}
	return nil
}

func (s *Server) executeRoughCutPrecise(ctx context.Context, j *Job, media *Media, req RoughCutRequest, out string, total float64) error {
	crf := map[string]int{"high": 18, "balanced": 21, "small": 24}[req.Quality]
	if crf == 0 {
		crf = 21
	}
	n := len(req.Segments)
	var filter strings.Builder
	concatInputs := strings.Builder{}
	for i, seg := range req.Segments {
		fmt.Fprintf(&filter, "[0:v]trim=start=%.3f:end=%.3f,setpts=PTS-STARTPTS[v%d];", seg.Start, seg.End, i)
		concatInputs.WriteString(fmt.Sprintf("[v%d]", i))
		if media.HasAudio {
			fmt.Fprintf(&filter, "[0:a]atrim=start=%.3f:end=%.3f,asetpts=PTS-STARTPTS[a%d];", seg.Start, seg.End, i)
			concatInputs.WriteString(fmt.Sprintf("[a%d]", i))
		}
	}
	if media.HasAudio {
		fmt.Fprintf(&filter, "%sconcat=n=%d:v=1:a=1[vout][aout]", concatInputs.String(), n)
	} else {
		fmt.Fprintf(&filter, "%sconcat=n=%d:v=1:a=0[vout]", concatInputs.String(), n)
	}
	args := []string{
		"-i", media.FilePath,
		"-filter_complex", filter.String(),
		"-map", "[vout]",
	}
	if media.HasAudio {
		args = append(args, "-map", "[aout]", "-c:a", "aac", "-b:a", "192k", "-ac", "2")
	} else {
		args = append(args, "-an")
	}
	args = append(args,
		"-c:v", "libx264", "-preset", "medium", "-crf", fmt.Sprintf("%d", crf),
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		"-f", "mp4", out,
	)
	return s.runFFmpeg(ctx, j.ID, ffmpegSpec{
		Args:        args,
		Dir:         s.jobDir(j.ID),
		Total:       total,
		Base:        0,
		Span:        100,
		Stage:       "正在重编码并拼接片段",
		TotalPasses: 1,
	})
}

func (s *Server) executeRoughCutFast(ctx context.Context, j *Job, media *Media, req RoughCutRequest, dir, out string, total float64) error {
	n := len(req.Segments)
	if n == 1 {
		seg := req.Segments[0]
		args := []string{"-ss", fmt.Sprintf("%.3f", seg.Start), "-i", media.FilePath, "-t", fmt.Sprintf("%.3f", seg.End-seg.Start), "-map", "0:v:0"}
		if media.HasAudio {
			args = append(args, "-map", "0:a:0?")
		}
		args = append(args, "-c", "copy", "-avoid_negative_ts", "make_zero", "-movflags", "+faststart", "-f", "mp4", out)
		return s.runFFmpeg(ctx, j.ID, ffmpegSpec{
			Args: args, Dir: dir, Total: total, Base: 0, Span: 100, Stage: "正在快速截取片段", TotalPasses: 1,
		})
	}

	tmpDir := filepath.Join(dir, "segments")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	var list strings.Builder
	segSpan := 72.0 / float64(n)
	for i, seg := range req.Segments {
		name := fmt.Sprintf("seg_%03d.mp4", i)
		segOut := filepath.Join(tmpDir, name)
		args := []string{"-ss", fmt.Sprintf("%.3f", seg.Start), "-i", media.FilePath, "-t", fmt.Sprintf("%.3f", seg.End-seg.Start), "-map", "0:v:0"}
		if media.HasAudio {
			args = append(args, "-map", "0:a:0?")
		}
		args = append(args, "-c", "copy", "-avoid_negative_ts", "make_zero", "-movflags", "+faststart", "-f", "mp4", segOut)
		err := s.runFFmpeg(ctx, j.ID, ffmpegSpec{
			Args:        args,
			Dir:         tmpDir,
			Total:       seg.End - seg.Start,
			Base:        float64(i) * segSpan,
			Span:        segSpan,
			Stage:       fmt.Sprintf("正在快速切分片段（%d/%d）", i+1, n),
			TotalPasses: 1,
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(&list, "file '%s'\n", name)
	}
	listPath := filepath.Join(tmpDir, "list.txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o644); err != nil {
		return fmt.Errorf("写入拼接清单失败: %w", err)
	}
	args := []string{
		"-f", "concat", "-safe", "0", "-i", listPath,
		"-map", "0:v:0",
	}
	if media.HasAudio {
		args = append(args, "-map", "0:a:0?")
	}
	args = append(args, "-c", "copy", "-avoid_negative_ts", "make_zero", "-movflags", "+faststart", "-f", "mp4", out)
	return s.runFFmpeg(ctx, j.ID, ffmpegSpec{
		Args:        args,
		Dir:         tmpDir,
		Total:       total,
		Base:        72,
		Span:        28,
		Stage:       "正在合并片段",
		TotalPasses: 1,
	})
}
