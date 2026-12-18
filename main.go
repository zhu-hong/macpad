package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-vgo/robotgo"
	"github.com/mdp/qrterminal/v3"
	"golang.org/x/term"
)

func main() {
	listenAddr := flag.String("addr", "0.0.0.0:8080", "HTTP 监听地址")
	noPrompt := flag.Bool("no-prompt", false, "不主动弹出 macOS 辅助控制授权提示")
	flag.Parse()

	token, err := newAccessToken()
	if err != nil {
		fatal("无法生成访问令牌：%v", err)
	}

	// CheckAccess(true) asks macOS to show the Accessibility prompt. The
	// permission belongs to this program, or to Terminal while developing with
	// "go run". The server re-checks on every connection, so granting it while
	// MacPad is already running takes effect on the next phone connection.
	permitted := robotgo.CheckAccess(!*noPrompt)

	app := newAppServer(
		token,
		newRobotGoInjector(),
		webAssets(),
		func() bool { return robotgo.CheckAccess(false) },
	)
	app.displayGate = newDisplaySleepGate()
	listener, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		fatal("无法监听 %s：%v", *listenAddr, err)
	}
	defer listener.Close()

	tcpAddr := listener.Addr().(*net.TCPAddr)
	host, _, err := net.SplitHostPort(*listenAddr)
	if err != nil {
		host = tcpAddr.IP.String()
	}
	var lanIPs []string
	if wildcardHost(host) {
		lanIPs = lanIPv4s()
	}
	urls := pageURLs(host, tcpAddr.Port, token, lanIPs)

	server := &http.Server{
		Handler:           app.handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	printStartup(host, permitted, urls, lanIPs, term.IsTerminal(int(os.Stdout.Fd())))

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-signals.Done():
		fmt.Println("\n正在停止 MacPad…")
		app.shutdown()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			app.shutdown()
			fatal("服务异常退出：%v", err)
		}
	}
}

func printStartup(host string, permitted bool, urls, lanIPs []string, stdoutIsTerminal bool) {
	fmt.Println()
	fmt.Println("MacPad 已启动")
	if permitted {
		fmt.Println("✓ 辅助控制权限：已获得")
	} else {
		fmt.Println("! 辅助控制权限：尚未获得")
		fmt.Println("  请到 Mac 的 系统设置 → 隐私与安全性 → 设备控制和数据访问")
		fmt.Println("  （旧版 macOS 叫“辅助功能”）中允许本程序或终端。")
		fmt.Println("  授权完成后，重新打开手机页面即可，不需要重启 MacPad。")
	}
	fmt.Println()
	if len(urls) == 0 {
		fmt.Println("没有可显示的访问地址。")
		return
	}

	if stdoutIsTerminal && !isLoopbackHost(host) && !(wildcardHost(host) && len(lanIPs) == 0) {
		fmt.Println("用手机相机扫描下面的二维码（手机和 Mac 要连接同一个局域网）：")
		fmt.Println()
		qrterminal.GenerateWithConfig(urls[0], qrterminal.Config{
			Level:     qrterminal.L,
			Writer:    os.Stdout,
			BlackChar: qrterminal.BLACK,
			WhiteChar: qrterminal.WHITE,
			QuietZone: 4,
		})
		fmt.Println()
		fmt.Printf("访问地址：%s\n", urls[0])
		for _, u := range urls[1:] {
			fmt.Printf("其他地址：%s\n", u)
		}
	} else {
		fmt.Printf("手机访问：%s\n", urls[0])
		for _, u := range urls[1:] {
			fmt.Printf("其他地址：%s\n", u)
		}
	}

	if wildcardHost(host) && len(lanIPs) == 0 {
		fmt.Println("没有找到局域网 IPv4 地址。请确认 Mac 已连接 Wi-Fi 或网线，再重新启动。")
	}
	if isLoopbackHost(host) {
		fmt.Println("当前只监听本机回环地址，手机无法访问。可用 -addr 0.0.0.0:8080 允许局域网连接。")
	}
	fmt.Println("每次启动都会生成新的访问令牌。按 Ctrl+C 停止。")
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "MacPad："+format+"\n", args...)
	os.Exit(1)
}
