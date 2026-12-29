package live

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"

	"git.simoncor.net/golang/noc/internal/traffic"
)

type named struct {
	net  netip.Prefix
	name string
}

// ParseNet reads an address or a network.
func ParseNet(s string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	return netip.ParsePrefix(s)
}

func parseNames(list string) ([]named, error) {
	var out []named
	for part := range strings.SplitSeq(list, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		where, name, ok := strings.Cut(part, "=")
		if !ok {
			return nil, fmt.Errorf("%q is not address=name", part)
		}
		n, err := ParseNet(where)
		if err != nil {
			return nil, err
		}
		out = append(out, named{n, name})
	}
	return out, nil
}

func parseNets(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for part := range strings.SplitSeq(list, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		n, err := ParseNet(part)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// who knows the names and places of addresses.
type who struct {
	names  []named
	geo    *maxminddb.Reader
	place  func(netip.Addr) traffic.Place
	owners *maxminddb.Reader // may be nil
	owner  func(netip.Addr) string
	number func(netip.Addr) uint // of the network that an address belongs to, or 0
	lookup func(context.Context, string) ([]string, error)

	mu    sync.Mutex
	hosts map[netip.Addr]host
}

type host struct {
	name  string
	until time.Time
}

func (w *who) given(a netip.Addr) string {
	for _, n := range w.names {
		if n.net.Contains(a) {
			return n.name
		}
	}
	return ""
}

// visitor is how someone on the internet is called, and what ipinfo.io calls the page about that address or network.
func (w *who) visitor(a netip.Addr) (name, page string) {
	for _, n := range w.names {
		switch {
		case !n.net.Contains(a):
			continue
		case n.net.IsSingleIP():
			return a.String() + " (" + n.name + ")", a.String()
		}
		if nr := w.number(a); nr > 0 {
			return n.name, fmt.Sprintf("AS%d/%s", nr, n.net)
		}
		return n.name, a.String()
	}
	return a.String(), a.String()
}

func nobody(netip.Addr) string { return "" }

func nothing(netip.Addr) uint { return 0 }

func (w *who) findNumber(a netip.Addr) uint {
	var r struct {
		Number uint `maxminddb:"autonomous_system_number"`
	}
	if err := w.owners.Lookup(a).Decode(&r); err != nil {
		return 0
	}
	return r.Number
}

// findOwner is the company that an address belongs to, such as a provider or a hoster.
func (w *who) findOwner(a netip.Addr) string {
	var r struct {
		Name string `maxminddb:"autonomous_system_organization"`
	}
	if err := w.owners.Lookup(a).Decode(&r); err != nil {
		return ""
	}
	return r.Name
}

func nowhere(netip.Addr) traffic.Place { return traffic.Place{} }

func (w *who) find(a netip.Addr) traffic.Place {
	var r struct {
		Country struct {
			Code string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
		Location struct {
			Lat float64 `maxminddb:"latitude"`
			Lon float64 `maxminddb:"longitude"`
		} `maxminddb:"location"`
	}
	if err := w.geo.Lookup(a).Decode(&r); err != nil || len(r.Country.Code) != 2 || r.Country.Code == "ZZ" {
		return traffic.Place{}
	}
	round := func(f float64) float32 { return float32(int(f*10+sign(f)*0.5)) / 10 }
	return traffic.Place{Country: r.Country.Code, Lat: round(r.Location.Lat), Lon: round(r.Location.Lon)}
}

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}

// host is the name that the network has for a machine, or its address.
func (w *who) host(ctx context.Context, a netip.Addr) string {
	w.mu.Lock()
	h, ok := w.hosts[a]
	w.mu.Unlock()
	if ok && time.Now().Before(h.until) {
		return h.name
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	h = host{a.String(), time.Now().Add(10 * time.Minute)}
	if found, err := w.lookup(ctx, a.String()); err == nil && len(found) > 0 {
		h.name, _, _ = strings.Cut(found[0], ".")
		h.until = time.Now().Add(6 * time.Hour)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.hosts) > 5000 {
		clear(w.hosts)
	}
	w.hosts[a] = h
	return h.name
}

func resolver(server string) func(context.Context, string) ([]string, error) {
	if server == "" {
		return net.DefaultResolver.LookupAddr
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, server)
	}}
	return r.LookupAddr
}
