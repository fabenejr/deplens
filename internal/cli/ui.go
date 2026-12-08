package cli

import (
	"context"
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
	"github.com/fabenejr/deplens/internal/webui"
)

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "repository root containing the lockfile")
	port := fs.Int("port", 0, "port to listen on (0 picks a free one)")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	noCode := fs.Bool("no-code", false, "skip scanning source files for imports")
	provider := fs.String("provider", "", "AI provider for summaries (see deplens auth)")
	modelName := fs.String("model", "", "AI model")
	ecoID := ecosystemFlag(fs)
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(stderr, "deplens: -port must be between 0 and 65535")
		return exitUsage
	}

	eco, ok := selectEcosystem(*dir, *ecoID, stderr)
	if !ok {
		return exitUsage
	}
	g, ok := loadGraph(eco, *dir, stderr)
	if !ok {
		return exitProblems
	}
	root, err := filepath.Abs(*dir)
	if err != nil {
		root = *dir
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
		fmt.Fprintf(stdout, "scanned %d source file(s) with imports in %s\n", code.Files, time.Since(start).Round(10*time.Millisecond))
	}
	srv, err := server.New(eco, g, code, root, webui.FS())
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	// Plans run in a temporary copy; only the user's click applies one.
	// Explaining reads public registry and GitHub data; the AI provider is
	// called only when the user asks, with the payload they were shown.
	var explainCfg *server.ExplainConfig
	if src := eco.Sources(root, cache.Default(), os.Getenv("GITHUB_TOKEN")); src != nil {
		explainCfg = &server.ExplainConfig{Sources: *src}
	}
	// Without explain there is nothing for a provider to summarize.
	if explainCfg != nil {
		enableAI(srv, server.AIConfig{Provider: *provider, Model: *modelName}, !*noOpen, stdout)
	}
	srv.EnablePlanning(server.PlanConfig{
		Files:   files,
		Load:    func() (*model.Graph, error) { return eco.Load(root) },
		Explain: explainCfg,
	})

	// Loopback only (ADR-0003).
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	url := fmt.Sprintf("http://%s/#token=%s", ln.Addr().String(), srv.Token())
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	fmt.Fprintf(stdout, "deplens is serving %s (%s, %d nodes)\n", root, g.Manager, len(g.Nodes()))
	if !webui.Embedded {
		fmt.Fprintln(stdout, "note: built without the web UI (see CONTRIBUTING); only a placeholder page is served")
	}
	fmt.Fprintf(stdout, "open: %s\npress Ctrl+C to stop\n", url)
	if !*noOpen {
		if err := openBrowser(url); err != nil {
			fmt.Fprintf(stderr, "deplens: could not open the browser (%v); open the URL above\n", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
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
