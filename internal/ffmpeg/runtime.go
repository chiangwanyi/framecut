// Package ffmpegruntime 负责内置 FFmpeg 的解压、定位与版本探测。
//
// Windows 版本会把精简版 FFmpeg 压缩包直接编译进可执行文件，首次运行时
// 自动解压到用户缓存目录，因此目标机器不需要预装 FFmpeg 或配置 PATH。
package ffmpegruntime

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// BundleVersion 同时用作缓存目录名，升级内置包时请同步修改。
const BundleVersion = "9.0.2-full"

//go:embed bin/windows-amd64/ffmpeg-bundle.zip
var windowsBundle []byte

// Runtime 描述一套可用的 FFmpeg 运行时。
type Runtime struct {
	Dir     string `json:"-"`
	FFmpeg  string `json:"-"`
	FFprobe string `json:"-"`
	Version string `json:"version"`
	Source  string `json:"source"` // bundled | env | local | path
}

var (
	resolveMu   sync.Mutex
	cached      *Runtime
	cachedError error
)

// Resolve 按优先级定位 FFmpeg：显式环境变量 > 内置压缩包 > 可执行文件同级目录 > PATH。
func Resolve(fallbackDir string) (*Runtime, error) {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	if cached != nil {
		return cached, nil
	}
	if cachedError != nil {
		return nil, cachedError
	}
	rt, err := resolve(fallbackDir)
	if err != nil {
		cachedError = err
		return nil, err
	}
	cached = rt
	return rt, nil
}

// ResetCache 仅用于测试。
func ResetCache() {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	cached = nil
	cachedError = nil
}

func resolve(fallbackDir string) (*Runtime, error) {
	// 1. 显式指定（便于高级用户替换为自己编译的 FFmpeg）。
	if dir := strings.TrimSpace(os.Getenv("FRAMECUT_FFMPEG_DIR")); dir != "" {
		if rt, err := fromDir(dir, "env"); err == nil {
			return rt, nil
		} else {
			return nil, fmt.Errorf("FRAMECUT_FFMPEG_DIR 无效: %w", err)
		}
	}

	// 2. 内置包：Windows amd64 直接解压随程序编译进来的压缩包。
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" && len(windowsBundle) > 0 {
		dir, err := extractWindowsBundle(fallbackDir)
		if err != nil {
			return nil, fmt.Errorf("解压内置 FFmpeg 失败: %w", err)
		}
		if rt, err := fromDir(dir, "bundled"); err == nil {
			return rt, nil
		}
	}

	// 3. 可执行文件同级的 ffmpeg / bin 目录（便于非 Windows 平台或离线部署）。
	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		for _, dir := range []string{filepath.Join(base, "ffmpeg"), filepath.Join(base, "bin"), base} {
			if rt, err := fromDir(dir, "local"); err == nil {
				return rt, nil
			}
		}
	}

	// 4. 最后才回退到系统 PATH（内置包损坏或非 Windows 平台时的兜底）。
	if rt, err := fromDir("", "path"); err == nil {
		return rt, nil
	}
	return nil, errors.New("未找到可用的 FFmpeg：内置运行时解压失败，且系统 PATH 中也没有 ffmpeg/ffprobe")
}

func fromDir(dir, source string) (*Runtime, error) {
	exe := ".exe"
	if runtime.GOOS != "windows" {
		exe = ""
	}
	var ffmpeg, ffprobe string
	if dir == "" {
		p, err := exec.LookPath("ffmpeg" + exe)
		if err != nil {
			return nil, errors.New("PATH 中没有 ffmpeg")
		}
		q, err := exec.LookPath("ffprobe" + exe)
		if err != nil {
			return nil, errors.New("PATH 中没有 ffprobe")
		}
		ffmpeg, ffprobe = p, q
		dir = filepath.Dir(p)
	} else {
		ffmpeg = filepath.Join(dir, "ffmpeg"+exe)
		ffprobe = filepath.Join(dir, "ffprobe"+exe)
		if !isUsableFile(ffmpeg) {
			return nil, fmt.Errorf("%s 不可用", ffmpeg)
		}
		if !isUsableFile(ffprobe) {
			return nil, fmt.Errorf("%s 不可用", ffprobe)
		}
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	version, err := probeVersion(ffmpeg)
	if err != nil {
		return nil, err
	}
	return &Runtime{Dir: dir, FFmpeg: ffmpeg, FFprobe: ffprobe, Version: version, Source: source}, nil
}

func isUsableFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Size() > 1024
}

func probeVersion(ffmpeg string) (string, error) {
	cmd := exec.Command(ffmpeg, "-hide_banner", "-version")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("无法执行 FFmpeg: %w", err)
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	line = strings.TrimPrefix(line, "ffmpeg version ")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "unknown", nil
	}
	return fields[0], nil
}

// extractWindowsBundle 把内嵌 zip 解压到缓存目录；已存在且大小一致时直接复用。
func extractWindowsBundle(fallbackDir string) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(windowsBundle), int64(len(windowsBundle)))
	if err != nil {
		return "", err
	}

	candidates := make([]string, 0, 3)
	if custom := strings.TrimSpace(os.Getenv("FRAMECUT_CACHE_DIR")); custom != "" {
		candidates = append(candidates, filepath.Join(custom, "ffmpeg-"+BundleVersion))
	}
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		candidates = append(candidates, filepath.Join(cache, "FrameCut", "runtime", "ffmpeg-"+BundleVersion))
	}
	if fallbackDir != "" {
		candidates = append(candidates, filepath.Join(fallbackDir, "runtime", "ffmpeg-"+BundleVersion))
	}

	var lastErr error
	for _, target := range candidates {
		if bundleReady(zr, target) {
			return target, nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			lastErr = err
			continue
		}
		tmp, err := os.MkdirTemp(filepath.Dir(target), "extract-*")
		if err != nil {
			lastErr = err
			continue
		}
		// 清理可能残留的半成品目录，再原子重命名。
		_ = os.RemoveAll(target)
		if err := unzipInto(zr, tmp); err != nil {
			_ = os.RemoveAll(tmp)
			lastErr = err
			continue
		}
		if err := os.Rename(tmp, target); err != nil {
			// 另一个进程可能刚好完成解压。
			_ = os.RemoveAll(tmp)
			if bundleReady(zr, target) {
				return target, nil
			}
			lastErr = err
			continue
		}
		return target, nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可写的缓存目录")
	}
	return "", lastErr
}

func bundleReady(zr *zip.Reader, dir string) bool {
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Name)))
		if err != nil || st.IsDir() || st.Size() != int64(f.UncompressedSize64) {
			return false
		}
	}
	return true
}

func unzipInto(zr *zip.Reader, dir string) error {
	for _, f := range zr.File {
		clean := filepath.Clean(filepath.FromSlash(f.Name))
		if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			continue
		}
		dest := filepath.Join(dir, clean)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
