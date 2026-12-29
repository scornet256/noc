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

// fill gives every hour its own clients, as a scan from very many addresses does.
func fill(d *Day, now time.Time, each int) {
	for h := range hours {
		for i := range each {
			d.Add(Request{Time: now.Add(-time.Duration(h) * time.Hour)}, Client{Name: strconv.Itoa(h) + "/" + strconv.Itoa(i), Owner: "x"})
		}
	}
}

func TestDayStaysSmall(t *testing.T) {
	d, now := NewDay(), time.Now()
	d.now = func() time.Time { return now }
	for range 50 {
		d.Add(Request{Time: now.Add(-3 * time.Hour)}, Client{Name: "regular", Owner: "someone"})
	}
	fill(d, now, mostClients)
	s := d.Summary()
	if s.Total != hours*mostClients+50 || s.Visitors > mostClients || len(d.who) > mostClients+1 {
		t.Errorf("total %d, %d visitors, %d known", s.Total, s.Visitors, len(d.who))
	}
	if c := s.Clients[0]; c.Name != "regular" || c.N != 50 || c.Owner != "someone" {
		t.Errorf("the scan pushed out who matters: %+v", c)
	}
	kept := 0
	for _, h := range d.hours {
		kept += len(h.clients)
	}
	if kept != d.clients || kept > mostClients {
		t.Errorf("%d kept, %d counted", kept, d.clients)
	}
	if b := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			d.Summary()
		}
	}); b.AllocedBytesPerOp() > 8<<20 {
		t.Errorf("a summary takes %d bytes", b.AllocedBytesPerOp())
	}
}

// Clients that come back every hour take a place in each, and still have to leave room for others.
func TestForgetLeavesRoom(t *testing.T) {
	d, now := NewDay(), time.Now()
	d.now = func() time.Time { return now }
	for h := range hours {
		for i := range mostClients / hours {
			for range 2 {
				d.Add(Request{Time: now.Add(-time.Duration(h) * time.Hour)}, Client{Name: strconv.Itoa(i)})
			}
		}
	}
	for i := range 100 {
		d.Add(Request{Time: now}, Client{Name: "new" + strconv.Itoa(i)})
	}
	if d.clients > mostClients/2+100 {
		t.Errorf("%d kept, so it cleans up again and again", d.clients)
	}
}

// The last minute has a fixed size, also when nobody asks for a summary.
func TestLastMinute(t *testing.T) {
	d, now := NewDay(), time.Unix(1798578000, 0)
	d.now = func() time.Time { return now }
	for range 300 {
		now = now.Add(time.Second)
		for range 50 {
			d.Add(Request{Time: now, Bytes: 75}, Client{Name: "a"})
		}
	}
	d.Add(Request{Time: now.Add(5 * time.Second), Bytes: 75}, Client{Name: "a"}) // a clock that is ahead
	if s := d.Summary(); s.Minute != 3001 || s.Bits < 29000 || s.Bits > 31000 {
		t.Errorf("%d in the last minute, %d bits a second", s.Minute, s.Bits)
	}
	now = now.Add(time.Minute)
	if s := d.Summary(); s.Minute != 0 || s.Bits != 0 {
		t.Errorf("a minute later: %d, %d", s.Minute, s.Bits)
	}
}

func TestTop(t *testing.T) {
	m := map[string]count{}
	for i := range 100 {
		m[strconv.Itoa(i)] = count{n: int64(i / 2)}
	}
	rows := top(m, 3, func(string) about { return about{} })
	if len(rows) != 3 || rows[0].Name != "98" || rows[1].Name != "99" || rows[2].Name != "96" {
		t.Errorf("%+v", rows)
	}
}
