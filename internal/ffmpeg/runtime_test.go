package ffmpegruntime

import (
	"archive/zip"
	"bytes"
	"testing"
)

// TestWindowsBundleEmbedded 确认内置 FFmpeg 压缩包确实编译进了程序，且包含可执行文件。
func TestWindowsBundleEmbedded(t *testing.T) {
	if len(windowsBundle) == 0 {
		t.Fatal("内置 FFmpeg 压缩包为空")
	}
	zr, err := zip.NewReader(bytes.NewReader(windowsBundle), int64(len(windowsBundle)))
	if err != nil {
		t.Fatalf("内置压缩包不是有效的 zip: %v", err)
	}
	want := map[string]bool{"ffmpeg.exe": false, "ffprobe.exe": false}
	for _, f := range zr.File {
		if _, ok := want[f.Name]; ok {
			want[f.Name] = true
			if f.UncompressedSize64 < 1<<20 {
				t.Errorf("%s 体积异常: %d 字节", f.Name, f.UncompressedSize64)
			}
		}
		if f.Name == "" || f.Name[0] == '/' || bytes.Contains([]byte(f.Name), []byte("..")) {
			t.Errorf("压缩包内存在可疑路径: %q", f.Name)
		}
	}
	for name, found := range want {
		if !found {
			t.Errorf("内置压缩包缺少 %s", name)
		}
	}
}
