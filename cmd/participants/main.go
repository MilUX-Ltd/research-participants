// Command participants runs the research participant kit: a web server, an MCP
// connector and a few maintenance commands in one program.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // so that time zones work on a bare server or container

	"github.com/milux-ltd/research-participants/internal/core"
	"github.com/milux-ltd/research-participants/internal/lang"
	"github.com/milux-ltd/research-participants/internal/mcpserver"
	updater "github.com/milux-ltd/research-participants/internal/update"
	"github.com/milux-ltd/research-participants/internal/web"
)

// version is set when a release is built.
var version = "dev"

const usage = `Research Participants %s

Usage:
  participants serve          run the kit (the default)
  participants mcp            run the MCP connector over stdin and stdout
  participants backup FILE    write a copy of the database to FILE
  participants verify-audit   check that the audit log is whole
  participants new-password   make a link for an administrator who cannot sign in
  participants health         check that a running server answers
  participants phrases        print a blank file for adding a language
  participants version        print the version

Settings come from the environment. See docs/install.md.
`

// errUpdate means a new version is ready, and the Mac app should swap it in.
var errUpdate = errors.New("closing to install a new version")

// updateExit is the exit code that tells the Mac app so.
const updateExit = 75

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	} else if inWindow() {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, command, os.Args[min(2, len(os.Args)):]); err != nil {
		fmt.Fprintln(os.Stderr, "participants:", err)
		stop()
		if errors.Is(err, errUpdate) {
			os.Exit(updateExit)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, command string, args []string) error {
	switch command {
	case "serve":
		return serve(ctx, func(*core.App, string) {})
	case "health":
		return health()
	case "version", "--version":
		fmt.Println(version)
		return nil
	case "phrases":
		fmt.Println(lang.Blank())
		return nil
	case "help", "-h", "--help":
		fmt.Printf(usage, version)
		return nil
	case "mcp", "backup", "verify-audit", "new-password", "unlock":
	default:
		fmt.Fprintf(os.Stderr, usage, version)
		return fmt.Errorf("there is no command called %q", command)
	}

	app, err := open(false)
	if err != nil {
		return err
	}
	defer app.DB.Close()
	switch command {
	case "mcp":
		return mcpserver.Stdio(ctx, app, version, os.Getenv("PARTICIPANTS_TOKEN"))
	case "unlock": // for the Mac app, once macOS has checked who is there
		path, err := app.UnlockLink(ctx)
		if err != nil {
			return err
		}
		fmt.Println(address(env("PARTICIPANTS_ADDR", "127.0.0.1:8321")) + path)
		return nil
	case "new-password":
		path, err := app.NewPasswordLink(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("Open this to choose a new password. It works once, for 15 minutes, while the kit is running:\n\n  %s%s\n", address(env("PARTICIPANTS_ADDR", "127.0.0.1:8321")), path)
		return nil
	case "backup":
		if len(args) != 1 {
			return errors.New("say where to write the backup, for example: participants backup /backups/participants.db")
		}
		if err := app.Backup(ctx, args[0]); err != nil {
			return err
		}
		fmt.Println("Backup written. It cannot be opened without the key file, which is not in it. Keep a copy of the key somewhere else.")
		return nil
	default:
		n, err := app.VerifyAudit(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("No gaps or changes found in %d entries.\n", n)
		return nil
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// open finds the data folder. Only serve may create one.
func open(create bool) (*core.App, error) {
	dir := os.Getenv("PARTICIPANTS_DATA")
	if dir == "" {
		base, err := settingsDir()
		if err != nil {
			return nil, fmt.Errorf("set PARTICIPANTS_DATA to the folder for the kit's data: %w", err)
		}
		dir = filepath.Join(base, "Research Participants")
	}
	if !create {
		if _, err := os.Stat(filepath.Join(dir, "participants.db")); err != nil {
			return nil, fmt.Errorf("there is no kit data in %s; set PARTICIPANTS_DATA to the right folder", dir)
		}
	}
	app, err := core.Open(dir, os.Getenv("PARTICIPANTS_KEY_FILE"))
	if err != nil {
		return nil, err
	}
	if app.Zone, err = time.LoadLocation(env("PARTICIPANTS_TIME_ZONE", "Europe/London")); err != nil {
		app.DB.Close()
		return nil, fmt.Errorf("PARTICIPANTS_TIME_ZONE: %w", err)
	}
	if create {
		log.Printf("data folder: %s", dir)
	}
	return app, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// address is where people open the kit.
func address(listening string) string {
	return strings.TrimSuffix(env("PARTICIPANTS_URL", "http://"+listening), "/")
}

// serve runs the kit until something stops it. It calls started once people can
// open it, with the setup code if this is a first run that needs one.
func serve(ctx context.Context, started func(app *core.App, setupCode string)) error {
	addr := env("PARTICIPANTS_ADDR", "127.0.0.1:8321")
	listen, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listen.Close()
	app, err := open(true)
	if err != nil {
		return err
	}
	defer app.DB.Close()

	app.URL = address(listen.Addr().String())
	u, err := url.Parse(app.URL)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" || u.Path != "" {
		return errors.New("PARTICIPANTS_URL must look like https://research.example.org, with no path")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	app.Networked = !loopback(host) || !loopback(u.Hostname())
	if app.Networked && u.Scheme != "https" && !loopback(u.Hostname()) {
		log.Print("WARNING: PARTICIPANTS_URL is not https, so sign-ins and personal data can be read on the network. Put the kit behind a TLS proxy.")
	}
	if h := os.Getenv("PARTICIPANTS_SMTP_HOST"); h != "" {
		m := core.SMTP{Host: h, Port: env("PARTICIPANTS_SMTP_PORT", "587"), User: os.Getenv("PARTICIPANTS_SMTP_USER"),
			Password: os.Getenv("PARTICIPANTS_SMTP_PASSWORD"), From: os.Getenv("PARTICIPANTS_SMTP_FROM")}
		if m.From == "" {
			return errors.New("set PARTICIPANTS_SMTP_FROM to the address messages come from")
		}
		app.Mailer = m
	}

	if issuer := os.Getenv("PARTICIPANTS_OIDC_ISSUER"); issuer != "" {
		x, err := url.Parse(issuer)
		if err != nil || x.Scheme != "https" && !(x.Scheme == "http" && loopback(x.Hostname())) {
			return errors.New("PARTICIPANTS_OIDC_ISSUER must be an https address")
		}
		app.SSO = &core.SSO{Issuer: issuer, ClientID: os.Getenv("PARTICIPANTS_OIDC_CLIENT_ID"), ClientSecret: os.Getenv("PARTICIPANTS_OIDC_CLIENT_SECRET"),
			Name: env("PARTICIPANTS_OIDC_NAME", "single sign-on"), TrustEmail: os.Getenv("PARTICIPANTS_OIDC_TRUST_EMAIL") == "1"}
		if app.SSO.ClientID == "" {
			return errors.New("set PARTICIPANTS_OIDC_CLIENT_ID to the name the provider knows this kit by")
		}
	}

	update := make(chan struct{})
	app.Updater, err = updater.New(os.Getenv("PARTICIPANTS_APP_PATH"), os.Getenv("PARTICIPANTS_UPDATE_DIR"), version, func() { close(update) })
	if err != nil {
		return err
	}

	s := &web.Server{App: app, Version: version, TrustProxy: os.Getenv("PARTICIPANTS_TRUST_PROXY") == "1", MacApp: os.Getenv("PARTICIPANTS_APP_PATH") != "",
		MCP: mcpserver.HTTP(app, version, web.Local)}
	needs, err := app.NeedsSetup(ctx)
	if err != nil {
		return err
	}
	if needs && app.Networked {
		s.SetupCode = core.NewToken()[:12]
		log.Printf("first run: open %s/setup and enter the setup code %s", app.URL, s.SetupCode)
	}
	handler, err := s.Handler()
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listen) }()
	log.Printf("Research Participants %s is running at %s", version, app.URL)
	started(app, s.SetupCode)
	working, stopWork := context.WithCancel(ctx)
	idle := make(chan struct{})
	go func() { app.RunReminders(working); close(idle) }()
	go app.RunUpdates(working)
	// Let an email that is being sent finish, so that it is recorded as sent.
	defer func() {
		stopWork()
		select {
		case <-idle:
		case <-time.After(10 * time.Second):
		}
	}()
	parent := make(chan struct{})
	if os.Getenv("PARTICIPANTS_STOP_WITH_PARENT") == "1" {
		// The Mac app holds the other end of stdin, which closes when the app ends.
		go func() { io.Copy(io.Discard, os.Stdin); close(parent) }()
	}
	var why error
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	case <-parent:
	case <-update:
		why = errUpdate
	}
	stopping, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return errors.Join(why, srv.Shutdown(stopping))
}

// health is for container and service checks, where there may be no curl.
func health() error {
	_, port, err := net.SplitHostPort(env("PARTICIPANTS_ADDR", "127.0.0.1:8321"))
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 5 * time.Second}
	r, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %s", r.Status)
	}
	return nil
}

func init() {
	if version != "dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && strings.HasPrefix(info.Main.Version, "v") && !strings.HasPrefix(info.Main.Version, "v0.0.0-") {
		version = strings.TrimPrefix(info.Main.Version, "v")
	}
}
