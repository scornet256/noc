package web

import (
	"bufio"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"git.simoncor.net/golang/noc/internal/live"
)

func TestClient(t *testing.T) {
	for _, c := range []struct{ from, header, want string }{
		{"127.0.0.1:1000", "198.51.100.7", "198.51.100.7"},
		{"192.168.10.254:1000", "203.0.113.1, 198.51.100.7", "198.51.100.7"}, // the first one is made up
		{"127.0.0.1:1000", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"198.51.100.9:1000", "203.0.113.1", "198.51.100.9"}, // not a proxy of ours
		{"127.0.0.1:1000", "", "127.0.0.1"},
		{"127.0.0.1:1000", "nonsense", "127.0.0.1"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/live", nil)
		r.RemoteAddr = c.from
		if c.header != "" {
			r.Header.Set("X-Forwarded-For", c.header)
		}
		if got := client(r); got != c.want {
			t.Errorf("%s %q: got %s, want %s", c.from, c.header, got, c.want)
		}
	}
}

// Someone who opens as many streams as possible does not keep others out.
func TestStreamsAreShared(t *testing.T) {
	l, err := live.NewDemo(slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(l, Page{})
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close) // after the streams
	open := func(from string) int {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.URL+"/live", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("X-Forwarded-For", from)
		res, err := s.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Body.Close() })
		if res.StatusCode == http.StatusOK {
			if _, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil {
				t.Error(err)
			}
		}
		return res.StatusCode
	}
	got := map[int]int{}
	for range 120 {
		got[open("203.0.113.9")]++
	}
	if got[http.StatusOK] != 10 || got[http.StatusTooManyRequests] != 110 {
		t.Errorf("one client: %v", got)
	}
	for i := range 95 {
		if code := open("198.51.100." + strconv.Itoa(i)); code != http.StatusOK {
			t.Fatalf("client %d: %d", i, code)
		}
	}
}
