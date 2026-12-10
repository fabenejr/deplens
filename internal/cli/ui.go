package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/fabenejr/deplens/internal/aiconfig"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
	"github.com/fabenejr/deplens/internal/server"
	"github.com/fabenejr/deplens/internal/vuln"
	"github.com/fabenejr/deplens/internal/webui"
)

// session is what "ui -json" prints once the server is listening (ADR-0025).
type session struct {
	APIVersion int    `json:"apiVersion"`
	Version    string `json:"version"`
	// URL is the loopback origin, without a path.
	URL   string `json:"url"`
	Token string `json:"token"`
}

// uiContext ends when the server should stop; tests replace it.
var uiContext = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "repository root containing the lockfile")
	port := fs.Int("port", 0, "port to listen on (0 picks a free one)")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	noCode := fs.Bool("no-code", false, "skip scanning source files for imports")
	embed := fs.Bool("embed", false, "let the VS Code editor show the UI in a panel; other pages still cannot frame it")
	jsonOut := fs.Bool("json", false, "print the address, session token and API version as one JSON line on stdout, for programs; messages go to stderr")
	provider := fs.String("provider", "", "AI provider for summaries (see deplens auth)")
	modelName := fs.String("model", "", "AI model")
	vulnSource := vulnSourceFlag(fs)
	ecoID := ecosystemFlag(fs)
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	if _, err := vuln.ParseSource(*vulnSource); err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitUsage
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(stderr, "deplens: -port must be between 0 and 65535")
		return exitUsage
	}
	// With -json, stdout carries the session and nothing else.
	info := stdout
	if *jsonOut {
		info = stderr
	}

	eco, ok := selectEcosystem(*dir, *ecoID, stderr)
	if !ok {
		return exitUsage
	}
	root, err := filepath.Abs(*dir)
	if err != nil {
		root = *dir
	}
	// Taken before reading, so a change made while scanning is not missed.
	read := server.LockfileSignature(root, eco.Lockfiles())
	g, ok := loadGraph(eco, *dir, stderr)
	if !ok {
		return exitProblems
	}
	var code *refs.Index
	var files []scanner.FileResult
	if scan := eco.Code(); !*noCode && scan != nil {
		start := time.Now()
		files = scanFiles(scan, root, stderr)
		if files == nil {
			files = []scanner.FileResult{}
		}
		code = scan.Index(g, root, files)
		fmt.Fprintf(info, "scanned %d source file(s) with imports in %s\n", code.Files, time.Since(start).Round(10*time.Millisecond))
	}
	srv, err := server.New(eco, g, code, root, webui.FS())
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	srv.Version = Version
	if *embed {
		srv.AllowEmbedding()
	}
	srv.EnableReload(server.ReloadConfig{
		Load:      func() (*model.Graph, error) { return eco.Load(root) },
		Lockfiles: eco.Lockfiles(),
		Files:     files,
		Read:      read,
	})
	// Plans run in a temporary copy; only the user's click applies one.
	// Explaining reads public registry and GitHub data; the AI provider is
	// called only when the user asks, with the payload they were shown.
	var explainCfg *server.ExplainConfig
	if src := eco.Sources(root, cache.Default(), os.Getenv("GITHUB_TOKEN")); src != nil {
		explainCfg = &server.ExplainConfig{Sources: *src}
	}
	// Without explain there is nothing for a provider to summarize.
	if explainCfg != nil {
		enableAI(srv, server.AIConfig{Provider: *provider, Model: *modelName}, !*noOpen, info)
	}
	srv.EnablePlanning(server.PlanConfig{Files: files, Explain: explainCfg})
	// Checked in the background: the page and the API answer meanwhile.
	if vuln.Supports(eco.Info().ID) {
		src, _ := newVulnSource(context.Background(), *vulnSource, eco.Info().ID, stderr)
		srv.EnableVulnerabilities(server.VulnConfig{Source: src})
		if src != nil {
			fmt.Fprintf(info, "vulnerabilities: checked with %s (package names and versions only)\n", map[string]string{"osv": "OSV.dev", "snyk": "your Snyk CLI"}[src.Name()])
		}
	}

	// Loopback only (ADR-0003).
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	origin := "http://" + ln.Addr().String()
	url := origin + "/#token=" + srv.Token()
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	fmt.Fprintf(info, "deplens is serving %s (%s, %d nodes)\n", root, g.Manager, len(g.Nodes()))
	if !webui.Embedded {
		fmt.Fprintln(info, "note: built without the web UI (see CONTRIBUTING); only a placeholder page is served")
	}
	if *jsonOut {
		// The token appears only here, so a client can log stderr as it is.
		err := json.NewEncoder(stdout).Encode(session{APIVersion: server.APIVersion, Version: Version, URL: origin, Token: srv.Token()})
		if err != nil {
			fmt.Fprintf(stderr, "deplens: %v\n", err)
			return exitProblems
		}
	} else {
		fmt.Fprintf(stdout, "open: %s\npress Ctrl+C to stop\n", url)
	}
	if !*noOpen {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(stderr, "deplens: could not open the browser: %v\n", err)
		}
	}

	ctx, stop := uiContext()
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- httpSrv.Serve(ln) }()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "deplens: %v\n", err)
			return exitProblems
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}
	return exitOK
}

// enableAI turns on the AI settings and says who writes the summaries.
func enableAI(srv *server.Server, cfg server.AIConfig, open bool, stdout io.Writer) {
	store, err := aiconfig.Default()
	if err != nil {
		fmt.Fprintf(stdout, "AI summaries are off: %v\n", err)
		return
	}
	cfg.Store = store
	if open {
		cfg.Open = openBrowser
	}
	switch p, err := srv.EnableAI(cfg); {
	case err != nil:
		fmt.Fprintf(stdout, "AI summaries are off: %v\n", err)
	case p == nil:
		fmt.Fprintln(stdout, "AI summaries are off: turn them on in the AI settings of the page, or with `deplens auth login`")
	default:
		fmt.Fprintf(stdout, "AI summaries: %s (%s), sent only when you ask\n", p.Name(), p.Model())
	}
}

// openBrowser opens url with the platform's default handler. The URL is built
// by deplens itself (loopback address + hex token), never from user input.
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
