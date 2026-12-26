// Team Link lets a small team share one Research Participants kit. It runs
// beside the kit, which does not change. This is a demonstration.
package main

import (
	"context"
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
)

var version = "demo"

func env(name, or string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return or
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Team Link:", err)
		if runtime.GOOS == "windows" {
			time.Sleep(20 * time.Second) // so that the window can be read
		}
		os.Exit(1)
	}
}

func run() error {
	dir := os.Getenv("TEAMLINK_DATA")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(base, "Team Link")
	}
	st, err := openStore(dir)
	if err != nil {
		return err
	}
	kit, err := newKit(env("TEAMLINK_KIT", "http://127.0.0.1:8321"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	own, err := net.Listen("tcp", "127.0.0.1:"+env("TEAMLINK_PORT", "8330"))
	if err != nil {
		return fmt.Errorf("Team Link may already be open: %w", err)
	}
	shown, err := net.Listen("tcp", "127.0.0.1:"+env("TEAMLINK_PAGES_PORT", "8331"))
	if err != nil {
		return err
	}
	u := &UI{st: st, kit: kit, port: env("TEAMLINK_OFFICE_PORT", "8322"), key: newID(), quit: stop,
		host: own.Addr().String(), pages: shown.Addr().String()}
	defer u.stopSharing()
	log.SetFlags(log.Ltime)
	serve := func(l net.Listener, h http.Handler) {
		s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
		go s.Serve(l)
	}
	serve(own, u.handler())
	serve(shown, pages(u.pages, u.route))
	open := "http://" + u.host + "/?key=" + u.key
	fmt.Printf("Team Link (%s) is running. Keep this window open.\n\nIf your browser does not open, go to:\n%s\n\n", version, open)
	if os.Getenv("TEAMLINK_NO_BROWSER") == "" {
		browse(open)
	}
	<-ctx.Done()
	return nil
}

func browse(address string) {
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", address).Start()
	case "darwin":
		exec.Command("open", address).Start()
	default:
		exec.Command("xdg-open", address).Start()
	}
}
