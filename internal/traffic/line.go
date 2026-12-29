// Package traffic turns lines of the Traefik access log into numbers about the last day.
package traffic

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Request is one line of the access log.
type Request struct {
	Time    time.Time
	Host    string // the machine that logged it
	Addr    netip.Addr
	Method  string
	Path    string // without the query, that can hold secrets
	Status  int
	Bytes   int64
	Service string // empty when no route matched
	Took    time.Duration
}

var format = regexp.MustCompile(
	`^(\S+) - \S+ \[([^\]]+)\] "(\S+) (\S*)[^"]*" (\d+) (\d+) "[^"]*" "[^"]*" \d+ "([^"]*)" "[^"]*" (\d+)ms`)

// Parse reads a line in the common format of Traefik.
func Parse(host, line string) (Request, bool) {
	m := format.FindStringSubmatch(line)
	if m == nil {
		return Request{}, false
	}
	addr, err := netip.ParseAddr(m[1])
	if err != nil {
		return Request{}, false
	}
	at, err := time.Parse("02/Jan/2006:15:04:05 -0700", m[2])
	if err != nil {
		return Request{}, false
	}
	status, _ := strconv.Atoi(m[5])
	size, _ := strconv.ParseInt(m[6], 10, 64)
	ms, _ := strconv.ParseInt(m[8], 10, 64)
	service, _, _ := strings.Cut(m[7], "@")
	if service == "-" {
		service = ""
	}
	path, _, _ := strings.Cut(m[4], "?")
	host, _, _ = strings.Cut(host, ".")
	return Request{Time: at, Host: host, Addr: addr.Unmap(), Method: m[3], Path: path, Status: status, Bytes: size,
		Service: service, Took: time.Duration(ms) * time.Millisecond}, true
}

// Refused says whether the answer was a no.
func (r Request) Refused() bool { return r.Status >= 400 }

// ShortPath is what the wallboard shows: a refused path as it is, of the others only the start. Paths of a photo or a
// shared file can work as a key.
func (r Request) ShortPath() string {
	most := 80
	if !r.Refused() {
		if parts := strings.SplitN(r.Path, "/", 4); len(parts) == 4 && parts[3] != "" {
			return cut("/"+parts[1]+"/"+parts[2], most) + "/…"
		}
	}
	return cut(r.Path, most)
}

func cut(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "…"
	}
	return s
}
