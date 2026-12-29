// Package web serves the page and the stream behind it.
package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"git.simoncor.net/golang/noc/internal/live"
)

//go:embed static
var files embed.FS

// Page is what the page has to know before the first message.
type Page struct {
	Name    string  `json:"name"`
	Hub     string  `json:"hub"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Demo    bool    `json:"demo"`
	Details string  `json:"details,omitempty"`
	Version string  `json:"version"`
}

const policy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; " +
	"connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// New is the whole website.
func New(l *live.Live, page Page) (http.Handler, error) {
	static, err := fs.Sub(files, "static")
	if err != nil {
		return nil, err
	}
	about, err := json.Marshal(page)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /about.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(about)
	})
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, r *http.Request) { stream(l, w, r) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		mux.ServeHTTP(w, r)
	}), nil
}

func stream(l *live.Live, w http.ResponseWriter, r *http.Request) {
	first, news, stop, err := l.Watch()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	out := http.NewResponseController(w)
	send := func(data []byte) bool {
		_ = out.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := fmt.Fprintf(w, "data: %s\n\n", data)
		return err == nil && out.Flush() == nil
	}
	if !send(first) {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case data := <-news:
			if !send(data) {
				return
			}
		}
	}
}
