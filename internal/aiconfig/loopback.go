package aiconfig

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

func random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// awaitCallback listens on a free port of this machine, lets start send the
// browser away with the address to come back to, and returns the query of
// the first request that accept recognizes.
func awaitCallback(ctx context.Context, path string, accept func(url.Values) bool, start func(callback string)) (url.Values, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("opening a local port for the sign-in: %w", err)
	}
	host := l.Addr().String()
	got := make(chan url.Values, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		// The Host check stops a web page from reaching the port by name.
		if r.Host != host || !accept(r.URL.Query()) {
			http.Error(w, "not the sign-in deplens is waiting for", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "You can close this tab and go back to the terminal.\n")
		select {
		case got <- r.URL.Query():
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	defer func() {
		shut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()

	start("http://" + host + path)

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("the sign-in was not completed: %w", ctx.Err())
	case q := <-got:
		return q, nil
	}
}
