package traffic

import (
	"net/netip"
	"strconv"
	"testing"
	"time"
)

const line = `2001:db8::5 - - [29/Dec/2026:16:39:03 +0000] "GET /a/b/c.py?token=secret HTTP/2.0" 200 190522 "-" "-" 19 "git@file" "https://192.0.2.57:443" 364ms`

func TestParse(t *testing.T) {
	r, ok := Parse("web01.example.com", line)
	if !ok {
		t.Fatal("not read")
	}
	want := Request{Time: r.Time, Host: "web01", Addr: netip.MustParseAddr("2001:db8::5"), Method: "GET", Path: "/a/b/c.py",
		Status: 200, Bytes: 190522, Service: "git", Took: 364 * time.Millisecond}
	if r != want || r.Time.Unix() != 1798562343 {
		t.Errorf("got %+v", r)
	}
	for _, bad := range []string{"", "level=info msg=hello", "x - - [29/Dec/2026:16:39:03 +0000] \"GET / HTTP/2.0\" 200 1 \"-\" \"-\" 1 \"a\" \"b\" 1ms"} {
		if _, ok := Parse("web01", bad); ok {
			t.Errorf("read %q", bad)
		}
	}
}

func TestParseWithoutRoute(t *testing.T) {
	r, ok := Parse("vps", `192.0.2.1 - - [29/Dec/2026:16:39:03 +0000] "GET /.env HTTP/1.1" 404 19 "-" "-" 7 "-" "-" 0ms`)
	if !ok || r.Service != "" || r.ShortPath() != "/.env" {
		t.Errorf("got %+v %v", r, ok)
	}
}

func TestShortPath(t *testing.T) {
	for _, c := range []struct {
		path   string
		status int
		want   string
	}{
		{"/", 200, "/"},
		{"/s/key", 200, "/s/key"},
		{"/share/photo/key", 200, "/share/photo/…"},
		{"/a/b/.env", 404, "/a/b/.env"},
	} {
		if got := (Request{Path: c.path, Status: c.status}).ShortPath(); got != c.want {
			t.Errorf("%s: got %s, want %s", c.path, got, c.want)
		}
	}
}

func TestDay(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 30, 0, 0, time.UTC)
	d := NewDay()
	d.now = func() time.Time { return now }
	nl := Client{Name: "home", Place: Place{"NL", 52.4, 4.9}}
	send := func(ago time.Duration, status int, c Client) {
		d.Add(Request{Time: now.Add(-ago), Service: "git", Status: status, Bytes: 100, Took: 20 * time.Millisecond}, c)
	}
	send(10*time.Second, 200, nl)
	send(20*time.Second, 429, nl)
	send(5*time.Hour, 404, Client{Name: "192.0.2.1"})
	send(30*time.Hour, 200, nl) // too old

	s := d.Summary()
	if s.Total != 3 || s.Bytes != 300 || s.Visitors != 2 || s.Minute != 2 || s.TooFast != 1 || s.NotFound != 1 {
		t.Errorf("got %+v", s)
	}
	if s.Hours[23] != 2 || s.Hours[18] != 1 || s.First != now.Add(-23*time.Hour).Truncate(time.Hour).Unix() {
		t.Errorf("hours %v from %d", s.Hours, s.First)
	}
	if len(s.Services) != 1 || s.Services[0].Median < 16 || s.Services[0].Median > 25 {
		t.Errorf("services %+v", s.Services)
	}
	if len(s.Spots) != 1 || s.Spots[0].N != 2 || s.Clients[0].Name != "home" || s.Clients[0].Country != "NL" {
		t.Errorf("spots %+v clients %+v", s.Spots, s.Clients)
	}

	now = now.Add(24 * time.Hour)
	if s := d.Summary(); s.Total != 0 || s.Minute != 0 {
		t.Errorf("a day later: %+v", s)
	}
}

func TestDayStaysSmall(t *testing.T) {
	d := NewDay()
	for i := range mostKeys + 100 {
		d.Add(Request{Time: time.Now()}, Client{Name: strconv.Itoa(i)})
	}
	if s := d.Summary(); s.Total != mostKeys+100 || s.Visitors > 2*mostKeys {
		t.Errorf("total %d visitors %d", s.Total, s.Visitors)
	}
}
