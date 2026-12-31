package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ffmpegruntime "framecut/internal/ffmpeg"
)

func TestSanitizeBaseName(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`C:\videos\我的 视频.mp4`, "我的 视频"},
		{"/home/u/clip.final.mov", "clip.final"},
		{`a<b>c:d"e|f?g*h.mp4`, "a_b_c_d_e_f_g_h"},
		{"  ..name..  .mp4", "name"},
		{"", "video"},
		{"...", "video"},
		{strings.Repeat("长", 80) + ".mp4", strings.Repeat("长", 60)},
	}
	for _, c := range cases {
		if got := sanitizeBaseName(c.in); got != c.want {
			t.Errorf("sanitizeBaseName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanDisplayName(t *testing.T) {
	if got := cleanDisplayName(`dir/sub/片段.mp4`); got != "片段.mp4" {
		t.Errorf("got %q", got)
	}
	if got := cleanDisplayName("a\x00b\x1fc.mp4"); got != "abc.mp4" {
		t.Errorf("控制字符未清理: %q", got)
	}
	long := strings.Repeat("x", 200) + ".mp4"
	got := cleanDisplayName(long)
	if rs := []rune(got); len(rs) != 120 || !strings.HasSuffix(got, ".mp4") {
		t.Errorf("长文件名截断异常: len=%d got=%q", len(rs), got[len(got)-10:])
	}
}

func TestFmtClockAndBytes(t *testing.T) {
	clocks := map[float64]string{0: "00:00", 45.4: "00:45", 59.6: "01:00", 3725: "1:02:05", -3: "00:00"}
	for sec, want := range clocks {
		if got := fmtClock(sec); got != want {
			t.Errorf("fmtClock(%v) = %q, want %q", sec, got, want)
		}
	}
	bytes := map[int64]string{512: "512 B", 1536: "1.5 KB", 5 * 1024 * 1024: "5.0 MB", 2 * 1024 * 1024 * 1024: "2.0 GB"}
	for n, want := range bytes {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestTargetDimensions(t *testing.T) {
	m := &Media{Width: 1280, Height: 720}
	cases := []struct {
		res        string
		wantW, wantH int
	}{
		{"original", 1280, 720},
		{"720p", 1280, 720}, // 不低于源高度时保持原尺寸
		{"1080p", 1280, 720},
		{"480p", 854, 480},
		{"360p", 640, 360},
	}
	for _, c := range cases {
		w, h := targetDimensions(m, c.res)
		if w != c.wantW || h != c.wantH {
			t.Errorf("targetDimensions(%s) = %dx%d, want %dx%d", c.res, w, h, c.wantW, c.wantH)
		}
	}
	// 宽度四舍五入后为奇数时需要补成偶数
	odd := &Media{Width: 1279, Height: 720}
	if w, h := targetDimensions(odd, "480p"); w != 854 || h != 480 {
		t.Errorf("奇数宽度未取偶: %dx%d", w, h)
	}
}

func TestParseAudioBitrate(t *testing.T) {
	for _, ok := range []string{"64k", "96k", "128k", "192k", "256k", "320k", "128", " 192K "} {
		if n, valid := parseAudioBitrate(ok); !valid || n <= 0 {
			t.Errorf("parseAudioBitrate(%q) 应有效", ok)
		}
	}
	for _, bad := range []string{"", "100k", "128000", "abc", "0k", "999k", "-128k"} {
		if _, valid := parseAudioBitrate(bad); valid {
			t.Errorf("parseAudioBitrate(%q) 应无效", bad)
		}
	}
}

func TestPlayableAndFastCopy(t *testing.T) {
	playable := []probeInfo{
		{Container: "MP4", VideoCodec: "h264", PixFmt: "yuv420p", HasAudio: true, AudioCodec: "aac"},
		{Container: "MP4", VideoCodec: "h264", PixFmt: "yuv420p", HasAudio: false},
		{Container: "WEBM", VideoCodec: "vp9", HasAudio: true, AudioCodec: "opus"},
	}
	for i, p := range playable {
		if !isBrowserPlayable(&p) {
			t.Errorf("playable[%d] 应可在浏览器播放", i)
		}
	}
	notPlayable := []probeInfo{
		{Container: "MKV", VideoCodec: "h264", PixFmt: "yuv420p", HasAudio: true, AudioCodec: "aac"},
		{Container: "MP4", VideoCodec: "hevc", PixFmt: "yuv420p", HasAudio: true, AudioCodec: "aac"},
		{Container: "MP4", VideoCodec: "h264", PixFmt: "yuv420p", HasAudio: true, AudioCodec: "ac3"},
		{Container: "MP4", VideoCodec: "h264", PixFmt: "yuv420p10le", HasAudio: false},
		{Container: "AVI", VideoCodec: "h264", PixFmt: "yuv420p", HasAudio: false},
	}
	for i, p := range notPlayable {
		if isBrowserPlayable(&p) {
			t.Errorf("notPlayable[%d] 不应被判定为可播放", i)
		}
	}

	if ok, _ := fastCopySupport(&probeInfo{VideoCodec: "h264", HasAudio: true, AudioCodec: "aac"}); !ok {
		t.Error("H.264 + AAC 应支持快速拼接")
	}
	if ok, reason := fastCopySupport(&probeInfo{VideoCodec: "h264", HasAudio: true, AudioCodec: "pcm_s16le"}); ok || reason == "" {
		t.Error("PCM 音频不应支持快速拼接，且需要给出原因")
	}
	if ok, reason := fastCopySupport(&probeInfo{VideoCodec: "wmv3", HasAudio: false}); ok || reason == "" {
		t.Error("WMV3 不应支持快速拼接，且需要给出原因")
	}
}

func TestNormalizeContainerAndRound(t *testing.T) {
	cases := map[string]string{"mp4": "MP4", "m4v": "MP4", "mov": "MOV", "mkv": "MKV", "webm": "WEBM", "ts": "TS"}
	for ext, want := range cases {
		if got := normalizeContainer("whatever", ext); got != want {
			t.Errorf("normalizeContainer(%s) = %q, want %q", ext, got, want)
		}
	}
	if got := normalizeContainer("matroska,webm", ""); got != "MKV" {
		t.Errorf("format 兜底失败: %q", got)
	}
	if roundMillis(1.23456) != 1.235 {
		t.Errorf("roundMillis 结果错误: %v", roundMillis(1.23456))
	}
}

// TestLoadStateRecovery 验证重启恢复：未完成任务标记失败、丢失输出的任务标记失败、历史任务保留。
func TestLoadStateRecovery(t *testing.T) {
	dir := t.TempDir()
	// 一个已完成的输出文件真实存在
	keepDir := filepath.Join(dir, "outputs", "keepjob")
	if err := os.MkdirAll(keepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keepDir, "out.mp4"), []byte("fake-video"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := map[string]any{
		"version": 1,
		"media":   []any{},
		"jobs": []map[string]any{
			{"id": "runjob", "type": "compress", "status": "running", "progress": 42, "speed": "1.0x", "eta": 12},
			{"id": "queuejob", "type": "roughcut", "status": "queued"},
			{"id": "keepjob", "type": "compress", "status": "done", "outputName": "out.mp4", "outputSize": 1},
			{"id": "lostjob", "type": "compress", "status": "done", "outputName": "missing.mp4"},
			{"id": "oldfail", "type": "compress", "status": "failed", "error": "原始错误"},
		},
	}
	raw, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	srv, err := New(Config{DataDir: dir, Version: "test", Runtime: &ffmpegruntime.Runtime{Source: "bundled", Version: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	byID := map[string]*Job{}
	srv.mu.RLock()
	for _, j := range srv.jobs {
		byID[j.ID] = j
	}
	srv.mu.RUnlock()
	if len(byID) != 5 {
		t.Fatalf("应保留 5 个历史任务，实际 %d", len(byID))
	}
	for _, id := range []string{"runjob", "queuejob"} {
		j := byID[id]
		if j.Status != "failed" || j.Stage != "已中断" || !strings.Contains(j.Error, "服务重启") {
			t.Errorf("%s 应被标记为中断失败，实际 status=%s stage=%s err=%s", id, j.Status, j.Stage, j.Error)
		}
		if j.Speed != "" || j.ETA != 0 || j.FinishedAt == nil {
			t.Errorf("%s 中断后应清理速度/ETA 并写入结束时间", id)
		}
	}
	if j := byID["keepjob"]; j.Status != "done" || j.OutputSize != int64(len("fake-video")) {
		t.Errorf("keepjob 应保持完成并按磁盘刷新大小，实际 %+v", j)
	}
	if j := byID["lostjob"]; j.Status != "failed" || !strings.Contains(j.Error, "输出文件") {
		t.Errorf("lostjob 应因输出丢失标记失败，实际 status=%s err=%s", j.Status, j.Error)
	}
	if j := byID["oldfail"]; j.Status != "failed" || j.Error != "原始错误" {
		t.Errorf("历史失败任务不应被改写: %+v", j)
	}

	// 恢复结果应已写回磁盘
	var persisted persistedState
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	for _, j := range persisted.Jobs {
		if j.ID == "runjob" && j.Status != "failed" {
			t.Errorf("恢复结果未持久化: %+v", j)
		}
	}
}

func TestHTTPBasics(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{DataDir: dir, Version: "test", Runtime: &ffmpegruntime.Runtime{Source: "bundled", Version: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	h := srv.Handler()

	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	if rec := get("/api/health"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Errorf("/api/health 异常: %d %s", rec.Code, rec.Body.String())
	}
	rec := get("/api/system")
	if rec.Code != 200 {
		t.Fatalf("/api/system 异常: %d", rec.Code)
	}
	var sys struct {
		Name   string `json:"name"`
		FFmpeg struct {
			Source  string `json:"source"`
			Bundled bool   `json:"bundled"`
		} `json:"ffmpeg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sys); err != nil {
		t.Fatal(err)
	}
	if sys.Name == "" || sys.FFmpeg.Source != "bundled" || !sys.FFmpeg.Bundled {
		t.Errorf("/api/system 返回内容异常: %+v", sys)
	}
	if rec := get("/api/jobs"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"jobs"`) {
		t.Errorf("/api/jobs 异常: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get("/api/media/nope"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "素材不存在") {
		t.Errorf("不存在的素材应返回 404 JSON: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get("/api/unknown"); rec.Code != 404 {
		t.Errorf("未知 API 应返回 404: %d", rec.Code)
	}
	if rec := get("/"); rec.Code != 200 {
		t.Errorf("首页应返回前端页面: %d", rec.Code)
	}

	// 提交非法参数
	bad := httptest.NewRequest(http.MethodPost, "/api/compress", strings.NewReader(`{"mediaId":"x","method":"nope"}`))
	bad.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, bad)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "压缩方式") {
		t.Errorf("非法压缩方式应返回 400: %d %s", rec.Code, rec.Body.String())
	}
	bad = httptest.NewRequest(http.MethodPost, "/api/roughcut/export", strings.NewReader(`{not json`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, bad)
	if rec.Code != 400 {
		t.Errorf("非法 JSON 应返回 400: %d", rec.Code)
	}
	// 确保没有意外排入任务
	srv.mu.RLock()
	n := len(srv.jobs)
	srv.mu.RUnlock()
	if n != 0 {
		t.Errorf("非法请求不应创建任务，实际 %d 个", n)
	}
}
