// Command noc shows the web traffic of a network live on a wallboard, from the Traefik logs in Loki.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"git.simoncor.net/golang/noc/internal/live"
	"git.simoncor.net/golang/noc/internal/web"
)

// set by goreleaser
var version = "dev"

const usage = `usage: noc [command]

  serve     run the wallboard (default)
  demo      run it with made-up traffic, without Loki
  health    exit 0 when the server on this machine answers
  version   print the version

The settings are in the environment, see the readme.
`

func main() {
	if err := command(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "noc:", err)
		os.Exit(1)
	}
}

func command(args []string) error {
	name := "serve"
	if len(args) > 0 {
		name = args[0]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch name {
	case "serve":
		return serve(ctx, false)
	case "demo":
		return serve(ctx, true)
	case "health":
		return health(ctx)
	case "version":
		fmt.Println(version)
		return nil
	default:
		fmt.Print(usage)
		return nil
	}
}

func env(name, fallback string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return fallback
}

func hub(s string) (lat, lon float64, err error) {
	a, b, _ := strings.Cut(s, ",")
	lat, err = strconv.ParseFloat(strings.TrimSpace(a), 64)
	if err == nil {
		lon, err = strconv.ParseFloat(strings.TrimSpace(b), 64)
	}
	if err != nil {
		return 0, 0, errors.New("NOC_HUB is a latitude and a longitude, such as 52.4,4.9")
	}
	return lat, lon, nil
}

func follow() (*live.Live, error) {
	return live.New(live.Config{
		Loki:    env("NOC_LOKI", "http://localhost:3100"),
		Metrics: env("NOC_METRICS", ""),
		App:     env("NOC_APP", "traefik-access"),
		Edge:    env("NOC_EDGE", "vps"),
		Router:  env("NOC_ROUTER", ""),
		Outside: env("NOC_OUTSIDE", "trusted"),
		Ignore:  env("NOC_IGNORE", ""),
		Hide:    env("NOC_HIDE", ""),
		Names:   env("NOC_NAMES", ""),
		Geo:     env("NOC_GEO", ""),
		Owners:  env("NOC_OWNERS", ""),
		DNS:     env("NOC_DNS", ""),
	}, slog.Default())
}

func serve(ctx context.Context, demo bool) error {
	lat, lon, err := hub(env("NOC_HUB", "52.4,4.9"))
	if err != nil {
		return err
	}
	details := env("NOC_DETAILS", "")
	if details != "" && !strings.HasPrefix(details, "https://") && !strings.HasPrefix(details, "http://") {
		return errors.New("NOC_DETAILS is an address that starts with https:// or http://")
	}
	var l *live.Live
	if demo {
		l, err = live.NewDemo(slog.Default())
	} else {
		l, err = follow()
	}
	if err != nil {
		return err
	}
	handler, err := web.New(l, web.Page{Name: env("NOC_NAME", "noc"), Hub: env("NOC_HUB_NAME", "vps in Amsterdam"),
		Lat: lat, Lon: lon, Demo: demo, Details: details, Version: version})
	if err != nil {
		return err
	}
	// Streams end with this context, so that stopping does not wait for them.
	server := &http.Server{Addr: env("NOC_LISTEN", ":8080"), Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute, BaseContext: func(net.Listener) context.Context { return ctx }}
	var work sync.WaitGroup
	work.Go(func() { l.Run(ctx) })
	work.Go(func() {
		<-ctx.Done()
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(last)
	})
	slog.Info("the wallboard is up", "listen", server.Addr, "version", version)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	work.Wait()
	return nil
}

func health(ctx context.Context) error {
	_, port, err := net.SplitHostPort(env("NOC_LISTEN", ":8080"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/healthz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return nil
}
