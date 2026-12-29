package live

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"time"

	"git.simoncor.net/golang/noc/internal/loki"
	"git.simoncor.net/golang/noc/internal/traffic"
)

const demoRouter = "192.0.2.254"

// demo makes up the lines of a small network, the same ones for the same second. All addresses are from the ranges
// for documentation.
type demo struct {
	places map[netip.Addr]traffic.Place
	far    []string // addresses on the internet, the busiest first
}

type demoService struct {
	name, host string
	paths      []string
	share      int
	bytes, ms  float64
}

var demoServices = []demoService{
	{"git", "forge01", []string{"/simon/design", "/golang/noc/src/branch/main", "/explore/repos"}, 40, 60e3, 60},
	{"chat", "chat01", []string{"/api/v4/users/status/ids", "/api/v4/channels"}, 25, 900, 12},
	{"files", "files01", []string{"/remote.php/dav/files", "/apps/files"}, 8, 400e3, 70},
	{"photos", "photos01", []string{"/api/assets/thumbnail", "/photos"}, 8, 900e3, 40},
	{"music", "media01", []string{"/api/items/cover", "/api/session"}, 6, 2e6, 30},
	{"films", "media01", []string{"/Videos/stream", "/Items"}, 5, 6e6, 25},
	{"vault", "vault01", []string{"/api/sync", "/identity/connect/token"}, 4, 9e3, 15},
	{"pacer", "pacer01", []string{"/runs", "/api/sync"}, 3, 20e3, 8},
	{"home", "ha01", []string{"/api/states", "/lovelace"}, 3, 12e3, 6},
}

var demoScan = []string{"/.env", "/wp-login.php", "/config.json", "/.git/config", "/admin", "/openapi.json", "/backup.zip"}

var demoServers = []struct{ name, addr string }{
	{"backup01", "10.0.10.21"}, {"runner01", "10.0.10.22"}, {"node01", "10.0.10.31"}, {"node02", "10.0.10.32"},
	{"node03", "10.0.10.33"}, {"nas01", "10.0.10.40"},
}

// NewDemo is a wallboard with made-up traffic. It connects to nothing.
func NewDemo(log *slog.Logger) (*Live, error) {
	names := []string{"198.51.100.1=crawler", "198.51.100.2=phone"}
	for _, s := range demoServers {
		names = append(names, s.addr+"="+s.name)
	}
	l, err := New(Config{App: "demo", Edge: "vps", Router: demoRouter, Outside: "trusted",
		Names: strings.Join(names, ",")}, log)
	if err != nil {
		return nil, err
	}
	d := &demo{places: map[netip.Addr]traffic.Place{}}
	for i, p := range []struct {
		country  string
		lat, lon float32
	}{{"US", 40.7, -74}, {"NL", 52.1, 5.1}, {"DE", 50.1, 8.7}, {"NL", 51.9, 4.5},
		{"US", 37.4, -122.1}, {"BE", 50.8, 4.4}, {"FR", 48.9, 2.4}, {"GB", 51.5, -0.1}, {"IN", 19.1, 72.9},
		{"SG", 1.3, 103.8}, {"ES", 40.4, -3.7}, {"SE", 59.3, 18.1}, {"CA", 43.7, -79.4}, {"IT", 45.5, 9.2},
		{"JP", 35.7, 139.7}, {"BR", -23.5, -46.6}, {"AU", -33.9, 151.2}, {"PL", 52.2, 21}, {"FI", 60.2, 24.9},
		{"KR", 37.6, 127}, {"TR", 41, 29}, {"IE", 53.3, -6.3}, {"ZA", -33.9, 18.4}, {"NO", 59.9, 10.8}} {
		a := fmt.Sprintf("198.51.100.%d", i+1)
		if i == 5 { // as long as an address can be, to see that it fits
			a = "2001:db8:1234:5678:9abc:def0:1234:5678"
		}
		d.far = append(d.far, a)
		d.places[netip.MustParseAddr(a)] = traffic.Place{Country: p.country, Lat: p.lat, Lon: p.lon}
	}
	l.logs, l.who.place = d, func(a netip.Addr) traffic.Place { return d.places[a] }
	owners := []string{"Example Telecom", "Sample Cloud", "Placeholder Hosting", "Demo Broadband"}
	l.who.owner = func(a netip.Addr) string { b := a.As16(); return owners[int(b[15])%len(owners)] }
	for _, s := range demoServices[1:] {
		l.up[s.name] = true
	}
	return l, nil
}

// Range is what Loki would answer.
func (d *demo) Range(_ context.Context, _ string, start, end time.Time, _ bool) ([]loki.Line, error) {
	if now := time.Now(); end.After(now) {
		end = now
	}
	var out []loki.Line
	for s := start.Truncate(time.Second); s.Before(end); s = s.Add(time.Second) {
		for _, l := range d.second(s) {
			if !l.At.Before(start) && l.At.Before(end) {
				out = append(out, l)
			}
		}
	}
	return out, nil
}

func (d *demo) second(at time.Time) []loki.Line {
	//nolint:gosec // made-up traffic, no secrets
	r := rand.New(rand.NewPCG(uint64(at.Unix()), 7))
	var out []loki.Line
	log := func(after time.Duration, host, addr, method, path, service string, status int, size, ms float64) {
		out = append(out, loki.Line{At: at.Add(after), Instance: host, Text: fmt.Sprintf(
			`%s - - [%s] "%s %s HTTP/2.0" %d %.0f "-" "-" 1 "%s" "-" %.0fms`,
			addr, at.Format("02/Jan/2006:15:04:05 -0700"), method, path, status, size, service, ms)})
	}
	// Quiet at night, busy in the evening.
	busy := 1 + 0.6*math.Sin((float64(at.Hour())-14)/24*2*math.Pi)
	for range int(busy*1.4 + r.Float64()*1.2) {
		s := pick(r)
		path, status, method := s.paths[r.IntN(len(s.paths))], 200, "GET"
		switch n := r.IntN(100); {
		case n < 2:
			status = 404
		case n < 3:
			status = 403
		case n < 4 && s.name == "git":
			status = 429
		case n < 20:
			method = "POST"
		}
		size, ms := s.bytes*(0.2+r.ExpFloat64()), s.ms*(0.4+r.ExpFloat64())
		if status != 200 {
			size = 150
		}
		after := time.Duration(r.IntN(900)) * time.Millisecond
		switch n := r.IntN(10); {
		case n < 6: // from the internet: the machine behind the edge logs it first
			far := d.far[min(len(d.far)-1, int(r.ExpFloat64()*4))]
			log(after, s.host+".example.com", demoRouter, method, path, s.name+"@file", status, size, ms)
			log(after+20*time.Millisecond, "vps", far, method, path, s.name+"@file", status, size, ms+9)
		case n < 8:
			log(after, s.host+".example.com", demoRouter, method, path+"/", s.name+"@file", status, size, ms)
		default:
			from := demoServers[r.IntN(len(demoServers))]
			log(after, s.host+".example.com", from.addr, method, path, s.name+"@file", status, size, ms)
		}
	}
	// Now and then someone looks for a way in.
	if at.Unix()%75 < 2 {
		from := d.far[int(at.Unix()/75)%len(d.far)]
		for i := range 9 {
			log(time.Duration(i*100)*time.Millisecond, "vps", from, "GET", demoScan[r.IntN(len(demoScan))], "-", 404, 19, 0)
		}
	}
	slices.SortStableFunc(out, func(a, b loki.Line) int { return a.At.Compare(b.At) })
	return out
}

func pick(r *rand.Rand) demoService {
	all := 0
	for _, s := range demoServices {
		all += s.share
	}
	n := r.IntN(all)
	for _, s := range demoServices {
		if n -= s.share; n < 0 {
			return s
		}
	}
	return demoServices[0]
}
