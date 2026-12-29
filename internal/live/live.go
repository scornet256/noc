// Package live follows the access logs in Loki and tells everyone who watches what happens.
package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"

	"git.simoncor.net/golang/noc/internal/loki"
	"git.simoncor.net/golang/noc/internal/traffic"
)

// Config is what differs between networks.
type Config struct {
	Loki    string // address of Loki
	Metrics string // address of VictoriaMetrics or Prometheus, for the checks; may be empty
	App     string // the app label of the access logs
	Edge    string // the instance label of the machine that faces the internet
	Router  string // address that hides everything outside the server network; may be empty
	Outside string // name of what is behind the router, besides the edge
	Ignore  string // addresses that only check whether things work
	Hide    string // services that nobody has to see
	Names   string // address=name
	Geo     string // file with places of addresses; may be empty
	Owners  string // file with owners of addresses; may be empty
	DNS     string // server for the names of machines; empty: that of the system
}

// The two halves of the wallboard.
const (
	Internet = "internet"
	LAN      = "lan"
)

// EdgeName is what requests that came through the edge are called on the inside.
const EdgeName = "internet"

// Hit is one request on its way over the wallboard.
type Hit struct {
	View    string  `json:"v"`
	At      int64   `json:"at"`
	Client  string  `json:"who"`
	Owner   string  `json:"by,omitempty"`
	Page    string  `json:"ip,omitempty"` // about the visitor, on ipinfo.io
	Country string  `json:"cc,omitempty"`
	Lat     float32 `json:"la,omitempty"`
	Lon     float32 `json:"lo,omitempty"`
	Service string  `json:"s"`
	Host    string  `json:"h"`
	Method  string  `json:"m"`
	Path    string  `json:"p"`
	Status  int     `json:"c"`
	Bytes   int64   `json:"b"`
	Took    int64   `json:"ms"`
}

// Message is what the page gets.
type Message struct {
	Internet *traffic.Summary `json:"internet,omitempty"`
	LAN      *traffic.Summary `json:"lan,omitempty"`
	Hits     []Hit            `json:"hits,omitempty"`
	Behind   bool             `json:"behind,omitempty"` // no answer from Loki
	Filling  bool             `json:"filling,omitempty"`
}

const (
	every    = time.Second
	mostHits = 40 // in one message; the rest only counts
	hold     = 4 * time.Second
	mostOpen = 100 // pages at the same time
	mostEach = 10  // of one client
	keep     = 15 * time.Second
)

// logs is where the lines come from.
type logs interface {
	Range(ctx context.Context, query string, start, end time.Time, newest bool) ([]loki.Line, error)
}

// Live is the wallboard, without the page.
type Live struct {
	cfg    Config
	logs   logs
	who    *who
	ignore []netip.Prefix
	router netip.Addr
	query  string
	days   map[string]*traffic.Day
	log    *slog.Logger

	mu       sync.Mutex
	watchers []*watcher // the oldest first
	hits     []Hit
	recent   []Hit
	refused  map[string][]Hit // the newest first
	up       map[string]bool
	behind   bool
	filling  bool

	counting sync.Mutex // before mu
	counted  time.Time
	last     Message

	// Only used by the loop that follows Loki.
	passed  map[string][]time.Time // requests that the edge sent on
	waiting []waiting
}

type watcher struct {
	news   chan []byte
	client string
}

type waiting struct {
	r     traffic.Request
	until time.Time
}

var word = regexp.MustCompile(`^[\w.-]+$`)

// New makes the wallboard; Run starts it.
func New(cfg Config, log *slog.Logger) (*Live, error) {
	names, err := parseNames(cfg.Names)
	if err != nil {
		return nil, fmt.Errorf("names: %w", err)
	}
	ignore, err := parseNets(cfg.Ignore)
	if err != nil {
		return nil, fmt.Errorf("ignore: %w", err)
	}
	l := &Live{cfg: cfg, logs: loki.New(cfg.Loki), ignore: ignore, log: log,
		who:  &who{names: names, place: nowhere, owner: nobody, number: nothing, lookup: resolver(cfg.DNS), hosts: map[netip.Addr]host{}},
		days: map[string]*traffic.Day{Internet: traffic.NewDay(), LAN: traffic.NewDay()}, up: map[string]bool{}, refused: map[string][]Hit{}, passed: map[string][]time.Time{}}
	if cfg.Router != "" {
		if l.router, err = netip.ParseAddr(cfg.Router); err != nil {
			return nil, fmt.Errorf("router: %w", err)
		}
	}
	if cfg.Geo != "" {
		if l.who.geo, err = maxminddb.Open(cfg.Geo); err != nil {
			return nil, fmt.Errorf("places: %w", err)
		}
		l.who.place = l.who.find
	}
	if cfg.Owners != "" {
		if l.who.owners, err = maxminddb.Open(cfg.Owners); err != nil {
			return nil, fmt.Errorf("owners: %w", err)
		}
		l.who.owner, l.who.number = l.who.findOwner, l.who.findNumber
	}
	if l.query, err = query(cfg.App, cfg.Hide, ignore); err != nil {
		return nil, err
	}
	return l, nil
}

// query lets Loki leave out what nobody sees, as that is most of it.
func query(app, hide string, ignore []netip.Prefix) (string, error) {
	if !word.MatchString(app) {
		return "", fmt.Errorf("app %q is not a label", app)
	}
	var q strings.Builder
	q.WriteString(`{app="` + app + `"}`)
	for s := range strings.SplitSeq(hide, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		if !word.MatchString(s) {
			return "", fmt.Errorf("service %q is not a name", s)
		}
		q.WriteString(" != `\"" + s + "@`")
	}
	var single []string
	for _, n := range ignore {
		if n.IsSingleIP() {
			single = append(single, regexp.QuoteMeta(n.Addr().String()))
		}
	}
	if len(single) > 0 {
		q.WriteString(" !~ `^(" + strings.Join(single, "|") + ") `")
	}
	return q.String(), nil
}

func (l *Live) ignored(a netip.Addr) bool {
	for _, n := range l.ignore {
		if n.Contains(a) {
			return true
		}
	}
	return false
}

// Run follows Loki until the context ends.
func (l *Live) Run(ctx context.Context) {
	start := time.Now()
	var work sync.WaitGroup
	work.Go(func() { l.fill(ctx, start) })
	work.Go(func() { l.check(ctx) })
	work.Go(func() { l.tell(ctx) })
	l.follow(ctx, start)
	work.Wait()
}

func (l *Live) follow(ctx context.Context, from time.Time) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		// After a long silence, go on from now: it is a wallboard, not the bookkeeping.
		if time.Since(from) > 2*time.Minute {
			from = time.Now().Add(-10 * time.Second)
		}
		lines, err := l.logs.Range(ctx, l.query, from, time.Now().Add(5*time.Second), false)
		l.state(err)
		if err == nil && len(lines) > 0 {
			from = lines[len(lines)-1].At.Add(1)
		}
		now := time.Now()
		for _, line := range lines {
			if r, ok := traffic.Parse(line.Instance, line.Text); ok {
				l.take(ctx, r, now)
			}
		}
		l.release(ctx, now)
	}
}

func (l *Live) state(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil && !l.behind {
		l.log.Warn("no answer from Loki", "error", err)
	} else if err == nil && l.behind {
		l.log.Info("Loki answers again")
	}
	l.behind = err != nil
}

func key(r traffic.Request) string { return r.Method + " " + r.Path }

// take counts a request and sends it to the page. Requests from the router wait a moment: the edge logs a request
// later than the machine behind it, and only then it is clear which ones came from the internet.
func (l *Live) take(ctx context.Context, r traffic.Request, now time.Time) {
	switch {
	case r.Host == l.cfg.Edge:
		if l.router.IsValid() {
			l.passed[key(r)] = append(l.passed[key(r)], now)
		}
		l.show(ctx, r, "", true)
	case r.Addr == l.router:
		l.waiting = append(l.waiting, waiting{r, now.Add(hold)})
	default:
		l.show(ctx, r, "", true)
	}
}

func (l *Live) release(ctx context.Context, now time.Time) {
	i := 0
	for ; i < len(l.waiting) && !now.Before(l.waiting[i].until); i++ {
		r := l.waiting[i].r
		name := l.cfg.Outside
		if at := l.passed[key(r)]; len(at) > 0 {
			name = EdgeName
			l.passed[key(r)] = at[1:]
		}
		l.show(ctx, r, name, true)
	}
	l.waiting = append([]waiting(nil), l.waiting[i:]...)
	for k, at := range l.passed {
		for len(at) > 0 && now.Sub(at[0]) > keep {
			at = at[1:]
		}
		if len(at) == 0 {
			delete(l.passed, k)
		} else {
			l.passed[k] = at
		}
	}
}

func (l *Live) show(ctx context.Context, r traffic.Request, name string, fly bool) {
	if l.ignored(r.Addr) {
		return
	}
	view, c := Internet, traffic.Client{Name: name}
	if r.Host == l.cfg.Edge {
		if c.Name, c.Page = l.who.visitor(r.Addr); c.Name == r.Addr.String() {
			c.Owner = l.who.owner(r.Addr)
		}
		c.Place = l.who.place(r.Addr)
	} else {
		view = LAN
		if c.Name == "" {
			c.Name = l.inside(ctx, r)
		}
		if c.Name == r.Addr.String() && !r.Addr.IsPrivate() {
			c.Page = c.Name
		}
	}
	l.days[view].Add(r, c)
	if !fly && !r.Refused() {
		return
	}
	h := Hit{View: view, At: r.Time.Unix(), Client: c.Name, Owner: c.Owner, Page: c.Page, Country: c.Country, Lat: c.Lat, Lon: c.Lon,
		Service: r.Service, Host: r.Host, Method: r.Method, Path: r.ShortPath(), Status: r.Status, Bytes: r.Bytes,
		Took: r.Took.Milliseconds()}
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.Refused() {
		l.refuse(h)
	}
	if !fly {
		return
	}
	l.recent = append(l.recent, h)
	if len(l.recent) > 60 {
		l.recent = append([]Hit(nil), l.recent[len(l.recent)-40:]...)
	}
	l.hits = append(l.hits, h)
}

// refuse keeps the last refusals, one for each visitor, service and answer. Old ones arrive after new ones when the
// last day is read.
func (l *Live) refuse(h Hit) {
	list := l.refused[h.View]
	i := slices.IndexFunc(list, func(o Hit) bool { return o.Client == h.Client && o.Service == h.Service && o.Status == h.Status })
	if i >= 0 {
		if list[i].At >= h.At {
			return
		}
		list = slices.Delete(list, i, i+1)
	}
	at := slices.IndexFunc(list, func(o Hit) bool { return o.At <= h.At })
	if at < 0 {
		at = len(list)
	}
	list = slices.Insert(list, at, h)
	l.refused[h.View] = list[:min(len(list), 20)]
}

// Containers reach a service on their own machine with an address of Docker.
var docker = netip.MustParsePrefix("172.16.0.0/12")

func (l *Live) inside(ctx context.Context, r traffic.Request) string {
	if name := l.who.given(r.Addr); name != "" {
		return name
	}
	if r.Addr.IsLoopback() || docker.Contains(r.Addr) {
		return r.Host
	}
	if r.Addr.IsPrivate() {
		return l.who.host(ctx, r.Addr)
	}
	return r.Addr.String()
}

// fill reads the last day, the newest first, so that the tiles are useful at once.
func (l *Live) fill(ctx context.Context, end time.Time) {
	l.setFilling(true)
	defer l.setFilling(false)
	stop, tries := end.Add(-24*time.Hour), 0
	for end.After(stop) && ctx.Err() == nil {
		start := end.Add(-30 * time.Minute)
		lines, err := l.logs.Range(ctx, l.query, start, end, true)
		if err != nil {
			if tries++; tries > 5 {
				l.log.Warn("the last day is not complete", "error", err)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		tries = 0
		l.count(ctx, lines)
		end = start
		if len(lines) >= loki.Limit {
			end = lines[0].At
		}
	}
}

// count is take for old lines, which are all there already.
func (l *Live) count(ctx context.Context, lines []loki.Line) {
	passed := map[string]int{}
	all := make([]traffic.Request, 0, len(lines))
	for _, line := range lines {
		r, ok := traffic.Parse(line.Instance, line.Text)
		if !ok {
			continue
		}
		if r.Host == l.cfg.Edge {
			passed[key(r)]++
		}
		all = append(all, r)
	}
	for _, r := range all {
		name := ""
		if r.Host != l.cfg.Edge && r.Addr == l.router {
			name = l.cfg.Outside
			if passed[key(r)] > 0 {
				passed[key(r)]--
				name = EdgeName
			}
		}
		l.show(ctx, r, name, false)
	}
}

func (l *Live) setFilling(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.filling = on
}

// check asks which services work, seen from outside where that is checked, and else from inside.
func (l *Live) check(ctx context.Context) {
	if l.cfg.Metrics == "" {
		return
	}
	client := &http.Client{Timeout: 10 * time.Second}
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		up, err := checks(ctx, client, l.cfg.Metrics)
		if err != nil && ctx.Err() == nil {
			l.log.Warn("no checks", "error", err)
		}
		l.mu.Lock()
		l.up = up
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func checks(ctx context.Context, client *http.Client, base string) (map[string]bool, error) {
	q := url.Values{"query": {"probe_success"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/query?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var a struct {
		Data struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Value  [2]any            `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&a); err != nil {
		return nil, fmt.Errorf("checks: %s: %w", res.Status, err)
	}
	outside, up := map[string]bool{}, map[string]bool{}
	for _, r := range a.Data.Result {
		u, err := url.Parse(r.Metric["instance"])
		if err != nil || u.Host == "" {
			continue
		}
		// The routes on the edge are named after the first part of the address.
		name, _, _ := strings.Cut(u.Hostname(), ".")
		to := up
		if r.Metric["location"] == "external" {
			to = outside
		}
		was, seen := to[name]
		to[name] = r.Value[1] == "1" && (!seen || was)
	}
	// Some services refuse everyone from outside, so for those the check from inside counts.
	maps.Copy(up, outside)
	return up, nil
}

// tell sends the news to everyone who watches: requests every second, the numbers every two.
func (l *Live) tell(ctx context.Context) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		l.mu.Lock()
		quiet := len(l.watchers) == 0
		hits := l.hits
		l.hits = nil
		l.mu.Unlock()
		if quiet {
			continue
		}
		m := Message{}
		if n%2 == 0 {
			m = l.numbers()
		}
		m.Hits = thin(hits)
		if m.Internet == nil && len(m.Hits) == 0 {
			continue
		}
		data, err := json.Marshal(m)
		if err != nil {
			l.log.Error("cannot write a message", "error", err)
			continue
		}
		l.mu.Lock()
		for _, w := range l.watchers {
			select {
			case w.news <- data:
			default: // too slow: it misses one
			}
		}
		l.mu.Unlock()
	}
}

// thin leaves out requests when there are too many to draw, evenly.
func thin(hits []Hit) []Hit {
	if len(hits) <= mostHits {
		return hits
	}
	out := make([]Hit, 0, mostHits)
	for i := range mostHits {
		out = append(out, hits[i*len(hits)/mostHits])
	}
	return out
}

// numbers are at most a second old, so that many new pages at once do not each count everything again.
func (l *Live) numbers() Message {
	l.counting.Lock()
	defer l.counting.Unlock()
	if time.Since(l.counted) < time.Second {
		return l.last
	}
	internet, lan := l.days[Internet].Summary(), l.days[LAN].Summary()
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, s := range internet.Services {
		if up, ok := l.up[s.Name]; ok {
			internet.Services[i].Up = &up
		}
	}
	l.last, l.counted = Message{Internet: &internet, LAN: &lan, Behind: l.behind, Filling: l.filling}, time.Now()
	return l.last
}

// ErrTooMany is for a client that has too many pages open already.
var ErrTooMany = errors.New("too many pages are open")

// Watch gives the news from now on, starting with everything a new page needs. Call stop afterwards. The news ends when
// the place is needed for someone else.
func (l *Live) Watch(client string) (first []byte, news <-chan []byte, stop func(), err error) {
	w := &watcher{make(chan []byte, 8), client}
	if err := l.enter(w); err != nil {
		return nil, nil, nil, err
	}
	m := l.numbers()
	l.mu.Lock()
	first, err = json.Marshal(struct {
		Message
		Recent  []Hit            `json:"recent"`
		Refused map[string][]Hit `json:"refused"`
	}{m, l.recent, l.refused})
	l.mu.Unlock()
	if err != nil {
		l.leave(w)
		return nil, nil, nil, err
	}
	return first, w.news, func() { l.leave(w) }, nil
}

// enter finds a place. When all are taken, whoever has the most pages open loses the oldest one.
func (l *Live) enter(w *watcher) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	open := map[string]int{}
	for _, o := range l.watchers {
		open[o.client]++
	}
	if open[w.client] >= mostEach {
		return ErrTooMany
	}
	if len(l.watchers) >= mostOpen {
		out := l.watchers[0]
		for _, o := range l.watchers {
			if open[o.client] > open[out.client] {
				out = o
			}
		}
		l.watchers = slices.DeleteFunc(l.watchers, func(o *watcher) bool { return o == out })
		close(out.news)
	}
	l.watchers = append(l.watchers, w)
	return nil
}

func (l *Live) leave(w *watcher) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.watchers = slices.DeleteFunc(l.watchers, func(o *watcher) bool { return o == w })
}
