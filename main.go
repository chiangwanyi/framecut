package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	ffmpegruntime "framecut/internal/ffmpeg"
	"framecut/internal/server"
)

var version = "1.0.0"

func main() {
	log.SetFlags(log.Ltime)
	addr := flag.String("addr", "127.0.0.1:8787", "HTTP 监听地址")
	dataDir := flag.String("data", "framecut-data", "素材与导出文件的存放目录")
	openBrowser := flag.Bool("open", false, "启动后自动打开浏览器")
	showVersion := flag.Bool("version", false, "打印版本号后退出")
	flag.Parse()

	if *showVersion {
		fmt.Printf("FrameCut %s\n", version)
		return
	}

	absData, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatalf("数据目录无效: %v", err)
	}
	rt, err := ffmpegruntime.Resolve(absData)
	if err != nil {
		log.Fatalf("FFmpeg 运行时初始化失败: %v", err)
	}
	srv, err := server.New(server.Config{DataDir: absData, Version: version, Runtime: rt})
	if err != nil {
		log.Fatalf("服务初始化失败: %v", err)
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("无法监听 %s: %v（端口可能已被占用，请用 -addr 指定其他端口）", *addr, err)
	}
	url := browserURL(ln.Addr().String())

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	fmt.Println()
	fmt.Println("  帧间 FrameCut · 视频粗剪与压缩工作台")
	fmt.Printf("  ➜ 打开浏览器访问: %s\n", url)
	fmt.Printf("  ➜ 数据目录: %s\n", absData)
	sourceLabel := map[string]string{"bundled": "内置，无需安装", "env": "环境变量指定", "local": "程序同级目录", "path": "系统 PATH"}[rt.Source]
	fmt.Printf("  ➜ FFmpeg %s（%s）\n", rt.Version, sourceLabel)
	fmt.Println("  按 Ctrl+C 停止服务")
	fmt.Println()

	if *openBrowser {
		go func() {
			time.Sleep(350 * time.Millisecond)
			openInBrowser(url)
		}()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		fmt.Println("\n正在停止服务并终止后台任务…")
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		_ = httpSrv.Close()
	}()

	if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP 服务异常退出: %v", err)
	}
	srv.Close()
}

func browserURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "http://" + listenAddr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("无法自动打开浏览器，请手动访问 %s", url)
	}
}
