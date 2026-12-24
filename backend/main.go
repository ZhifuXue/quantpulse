package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"quantpulse/internal/server"
	"quantpulse/internal/store"
	"quantpulse/internal/updater"
)

//go:embed all:embedded_web
var embeddedWebFS embed.FS

//go:embed all:embedded_bridges
var embeddedBridgesFS embed.FS

func loadEmbeddedBridges() map[string]server.BridgeFile {
	read := func(path string) string {
		b, err := embeddedBridgesFS.ReadFile(path)
		if err != nil {
			return ""
		}
		return string(b)
	}
	return map[string]server.BridgeFile{
		"mt4_ea": {
			ID:          "mt4_ea",
			Filename:    "QuantPulse_MT4_Bridge.mq4",
			Platform:    "MetaTrader 4 (Windows / macOS)",
			Description: "MT4 官方 EA 桥接脚本：放入 MQL4/Experts 目录并开启自动交易，即可实现双向行情与全托管下单",
			Content:     read("embedded_bridges/QuantPulse_MT4_Bridge.mq4"),
		},
		"mt4_python": {
			ID:          "mt4_python",
			Filename:    "quantpulse_mt4_bridge.py",
			Platform:    "MetaTrader 4 Python Gateway (Win / Mac)",
			Description: "MT4 零依赖本地 HTTP 网关 (127.0.0.1:18674)：自动桥接 QuantPulse_MT4_Bridge.mq4 读写 Common/Files",
			Content:     read("embedded_bridges/quantpulse_mt4_bridge.py"),
		},
		"mt5_ea": {
			ID:          "mt5_ea",
			Filename:    "QuantPulse_MT5_Bridge.mq5",
			Platform:    "MetaTrader 5 (Windows / macOS)",
			Description: "MT5 官方 MQL5 EA 桥接脚本：支持对冲与净额账户，内置魔术码与滑点保护",
			Content:     read("embedded_bridges/QuantPulse_MT5_Bridge.mq5"),
		},
		"mt5_python": {
			ID:          "mt5_python",
			Filename:    "quantpulse_mt5_bridge.py",
			Platform:    "MetaTrader 5 Python Bridge (推荐)",
			Description: "MT5 高速本地 HTTP/JSON 桥接服务：pip install MetaTrader5 后一键运行，毫秒级持仓/下单同步",
			Content:     read("embedded_bridges/quantpulse_mt5_bridge.py"),
		},
		"ths_qmt": {
			ID:          "ths_qmt",
			Filename:    "quantpulse_ths_qmt_bridge.py",
			Platform:    "同花顺独立下单 / 券商 miniQMT (免翻墙实盘)",
			Description: "A股实盘桥接服务：支持迅投 miniQMT (xtquant) 与同花顺独立下单 (xiadan.exe)，本地 127.0.0.1 零外泄",
			Content:     read("embedded_bridges/quantpulse_ths_qmt_bridge.py"),
		},
	}
}

func main() {
	portFlag := flag.Int("port", 0, "Local loopback port (0 = auto choose preferred 18890 or ephemeral)")
	serveOnly := flag.Bool("serve-only", false, "Run local HTTP/WS server without opening native desktop window")
	headlessCheck := flag.Bool("headless-check", false, "Verify embedded assets, engine boot, and exit 0")
	dataDirFlag := flag.String("data-dir", "", "Override user data directory (default ~/.quantpulse)")
	flag.Parse()

	dataDir := *dataDirFlag
	if dataDir == "" {
		dataDir = store.DefaultDataDir()
	}
	if !*headlessCheck {
		_ = os.MkdirAll(dataDir, 0o755)
		logPath := filepath.Join(dataDir, "quantpulse.log")
		if fi, serr := os.Stat(logPath); serr == nil && fi.Size() > 2*1024*1024 {
			_ = os.Truncate(logPath, 0)
		}
		if lf, lerr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); lerr == nil {
			defer lf.Close()
			log.SetOutput(io.MultiWriter(os.Stderr, lf))
		}
	}

	webSub, err := fs.Sub(embeddedWebFS, "embedded_web")
	if err != nil {
		log.Fatalf("embedded_web mount failed: %v", err)
	}

	var httpSrv *http.Server
	var srv *server.Server

	onExit := func() {
		closePlatformNativeWindow()
		if srv != nil {
			srv.StopBackground()
		}
		if httpSrv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = httpSrv.Shutdown(ctx)
			cancel()
		}
	}

	srv, err = server.New(dataDir, webSub, loadEmbeddedBridges(), onExit)
	if err != nil {
		log.Fatalf("QuantPulse core init failed: %v", err)
	}

	if *headlessCheck {
		if _, statErr := fs.Stat(webSub, "index.html"); statErr != nil {
			log.Fatalf("headless-check failed: missing embedded index.html: %v", statErr)
		}
		fmt.Printf("QuantPulse v%s (commit=%s) headless-check OK | strategies=%d | brokers=%d | updateCacheBytes=%d\n",
			updater.Version, updater.BuildCommit,
			len(srv.Store.Snapshot().CustomScripts),
			len(srv.Brokers.ListProfiles()),
			srv.Updater.Status().UpdateCacheBytes,
		)
		return
	}

	// Listen strictly on 127.0.0.1 so local credentials and trading APIs are NEVER exposed to the LAN/WAN.
	ln, err := listenLoopback(*portFlag)
	if err != nil {
		log.Fatalf("failed to bind local loopback port: %v", err)
	}
	localURL := fmt.Sprintf("http://%s", ln.Addr().String())

	httpSrv = &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	srv.StartBackground()

	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	log.Printf("QuantPulse v%s running locally at %s (dataDir=%s)", updater.Version, localURL, dataDir)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		onExit()
		os.Exit(0)
	}()

	if *serveOnly {
		select {}
	}

	// Open native Win32/WebView2 or macOS Cocoa/WKWebView window (blocks until window closes)
	runPlatformNativeWindow(localURL)
	onExit()
}

func listenLoopback(preferredPort int) (net.Listener, error) {
	if preferredPort > 0 {
		return net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferredPort))
	}
	if ln, err := net.Listen("tcp", "127.0.0.1:18890"); err == nil {
		return ln, nil
	}
	return net.Listen("tcp", "127.0.0.1:0")
}
