package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.simoncor.net/golang/noc/internal/traffic"
)

func testLive(t *testing.T, base string) *Live {
	t.Helper()
	l, err := New(Config{Loki: base, App: "traefik-access", Edge: "vps", Router: "192.0.2.254", Outside: "home",
		Ignore: "192.0.2.85", Hide: "ingest", Names: "2001:db8::/32=crawler"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	l.who.lookup = func(_ context.Context, a string) ([]string, error) {
		if a == "10.0.0.5" {
			return []string{"nas.example.com."}, nil
		}
		return nil, errors.New("no name")
	}
	return l
}

func entry(at time.Time, addr, path string) string {
	return fmt.Sprintf(`%s - - [%s] "GET %s HTTP/2.0" 200 100 "-" "-" 1 "git@file" "http://x" 5ms`, addr,
		at.Format("02/Jan/2006:15:04:05 -0700"), path)
}

func TestQuery(t *testing.T) {
	l := testLive(t, "")
	want := "{app=\"traefik-access\"} != `\"ingest@` !~ `^(192\\.0\\.2\\.85) `"
	if l.query != want {
		t.Errorf("got  %s\nwant %s", l.query, want)
	}
	if _, err := New(Config{App: `x"} or {a="b`}, slog.Default()); err == nil {
		t.Error("took a label that is a query")
	}
}

func names(rows []traffic.Row) string {
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s %d", r.Name, r.N))
	}
	return strings.Join(out, ", ")
}

// The router hides who is behind it; what the edge logged as well came from the internet.
func TestRouter(t *testing.T) {
	l, ctx, now := testLive(t, ""), t.Context(), time.Now()
	send := func(host, addr, path string) {
		r, ok := traffic.Parse(host, entry(now, addr, path))
		if !ok {
			t.Fatal("not read")
		}
		l.take(ctx, r, now)
	}
	send("forge01", "192.0.2.254", "/from-outside")
	send("forge01", "192.0.2.254", "/from-home")
	send("vps", "2001:db8::1", "/from-outside")
	send("forge01", "10.0.0.5", "/")
	send("forge01", "192.0.2.85", "/")
	l.release(ctx, now)
	if got := names(l.days[LAN].Summary().Clients); got != "nas 1" {
		t.Errorf("before the wait: %s", got)
	}
	l.release(ctx, now.Add(hold))
	if got := names(l.days[LAN].Summary().Clients); got != "home 1, internet 1, nas 1" {
		t.Errorf("lan: %s", got)
	}
	if got := names(l.days[Internet].Summary().Clients); got != "crawler 1" {
		t.Errorf("internet: %s", got)
	}
	l.release(ctx, now.Add(time.Minute))
	if len(l.passed) != 0 || len(l.waiting) != 0 {
		t.Error("something stays behind")
	}
}

func TestFill(t *testing.T) {
	old := time.Now().Add(-2 * time.Hour)
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		if asked != 5 {
			fmt.Fprint(w, `{"data":{"result":[]}}`)
			return
		}
		ns := strconv.FormatInt(old.UnixNano(), 10)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"result": []any{
			map[string]any{"stream": map[string]string{"instance": "forge01.example.com"}, "values": [][2]string{
				{ns, entry(old, "192.0.2.254", "/both")}, {ns, entry(old, "192.0.2.254", "/home")}}},
			map[string]any{"stream": map[string]string{"instance": "vps"}, "values": [][2]string{
				{ns, entry(old, "198.51.100.1", "/both")}}},
		}}})
	}))
	defer s.Close()
	l := testLive(t, s.URL)
	l.fill(t.Context(), time.Now())
	if asked != 48 {
		t.Errorf("asked %d times", asked)
	}
	if got := names(l.days[LAN].Summary().Clients); got != "home 1, internet 1" {
		t.Errorf("lan: %s", got)
	}
	if len(l.recent) != 0 {
		t.Error("old requests fly over the map")
	}
}

func TestChecks(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":{"result":[{"metric":{"instance":"https://git.example.com"},"value":[1,"1"]},
			{"metric":{"instance":"https://files.example.com/x"},"value":[1,"0"]},
			{"metric":{"instance":"https://chat.example.com","location":"internal"},"value":[1,"1"]},
			{"metric":{"instance":"https://chat.example.com","location":"external"},"value":[1,"0"]},
			{"metric":{"instance":"https://ci.example.com","location":"internal"},"value":[1,"1"]},
			{"metric":{"instance":"https://photos.example.com","location":"external"},"value":[1,"1"]},
			{"metric":{"instance":"https://photos.example.com","location":"internal"},"value":[1,"0"]},
			{"metric":{"instance":"192.0.2.1:53","location":"internal"},"value":[1,"1"]}]}}`)
	}))
	defer s.Close()
	up, err := checks(t.Context(), s.Client(), s.URL)
	want := map[string]bool{"git": true, "files": false, "chat": false, "ci": true, "photos": true}
	if err != nil || !maps.Equal(up, want) {
		t.Errorf("got %v %v", up, err)
	}
}

func TestThin(t *testing.T) {
	if n := len(thin(make([]Hit, 500))); n != mostHits {
		t.Errorf("%d", n)
	}
}

func TestWatch(t *testing.T) {
	l := testLive(t, "")
	first, _, stop, err := l.Watch("a")
	if err != nil || !strings.Contains(string(first), `"internet":{`) {
		t.Fatalf("%s %v", first, err)
	}
	stop()
	if len(l.watchers) != 0 {
		t.Error("still watching")
	}
}

// One client cannot take all places, and when all are taken whoever has the most gives one up.
func TestWatchIsShared(t *testing.T) {
	l := testLive(t, "")
	var news []<-chan []byte
	open := func(client string) error {
		_, n, _, err := l.Watch(client)
		if err == nil {
			news = append(news, n)
		}
		return err
	}
	for range mostEach {
		if err := open("greedy"); err != nil {
			t.Fatal(err)
		}
	}
	if err := open("greedy"); !errors.Is(err, ErrTooMany) {
		t.Errorf("one too many: %v", err)
	}
	for i := range mostOpen - mostEach {
		if err := open(strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := open("late"); err != nil {
		t.Fatalf("no place for a new page: %v", err)
	}
	if _, on := <-news[0]; on {
		t.Error("the oldest page of the greedy one is still open")
	}
	if len(l.watchers) != mostOpen {
		t.Errorf("%d pages", len(l.watchers))
	}
	select {
	case <-news[mostEach]:
		t.Error("someone else lost their page")
	default:
	}
}

func TestDemo(t *testing.T) {
	l, err := NewDemo(slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	l.fill(t.Context(), time.Now())
	internet, lan := l.days[Internet].Summary(), l.days[LAN].Summary()
	if internet.Total < 10000 || lan.Total < 10000 || len(internet.Spots) < 15 || len(internet.Services) != len(demoServices) {
		t.Errorf("internet %d, lan %d, %d places, %d services", internet.Total, lan.Total, len(internet.Spots), len(internet.Services))
	}
	if got := names(lan.Clients); !strings.Contains(got, "internet") || !strings.Contains(got, "trusted") {
		t.Errorf("lan: %s", got)
	}
}

// Someone with a name of their own needs no owner.
func TestOwner(t *testing.T) {
	l := testLive(t, "")
	l.who.owner = func(netip.Addr) string { return "Example Telecom" }
	for _, addr := range []string{"198.51.100.7", "2001:db8::1"} {
		r, ok := traffic.Parse("vps", entry(time.Now(), addr, "/"))
		if !ok {
			t.Fatal("not read")
		}
		l.show(t.Context(), r, "", true)
	}
	got := l.days[Internet].Summary().Clients
	if len(got) != 2 || got[0].Name != "198.51.100.7" || got[0].Owner != "Example Telecom" || got[1].Owner != "" {
		t.Errorf("got %+v", got)
	}
}

// One address keeps its address beside its name, a network has only a name.
func TestVisitor(t *testing.T) {
	names, err := parseNames("198.51.100.7=home,2001:db8::/32=crawler")
	if err != nil {
		t.Fatal(err)
	}
	w := &who{names: names, number: func(netip.Addr) uint { return 64496 }}
	for addr, want := range map[string][2]string{
		"198.51.100.7": {"198.51.100.7 (home)", "198.51.100.7"},
		"198.51.100.8": {"198.51.100.8", "198.51.100.8"},
		"2001:db8::1":  {"crawler", "AS64496/2001:db8::/32"},
	} {
		if name, page := w.visitor(netip.MustParseAddr(addr)); name != want[0] || page != want[1] {
			t.Errorf("%s: %q %q", addr, name, page)
		}
	}
	w.number = nothing
	if _, page := w.visitor(netip.MustParseAddr("2001:db8::1")); page != "2001:db8::1" {
		t.Errorf("without a number: %q", page)
	}
}
