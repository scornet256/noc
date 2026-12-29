package traffic

import (
	"math"
	"slices"
	"sync"
	"time"
)

const (
	hours = 24
	// so that a scan from very many addresses cannot fill the memory
	mostKeys = 20000
	steps    = 64
)

type count struct {
	n, bytes int64
}

type service struct {
	count
	took [steps]uint32
}

type hour struct {
	count
	services  map[string]*service
	clients   map[string]*count
	countries map[string]*count
	places    map[Place]int64
	tooFast   int64
	noAccess  int64
	notFound  int64
	broken    int64
}

func newHour() *hour {
	return &hour{services: map[string]*service{}, clients: map[string]*count{}, countries: map[string]*count{},
		places: map[Place]int64{}}
}

// Place is somewhere on the map, rounded to about ten kilometres.
type Place struct {
	Country  string  `json:"cc"`
	Lat, Lon float32 `json:"-"`
}

// Client is who sent a request, as the wallboard shows it.
type Client struct {
	Name  string
	Owner string // of the address, when it has no name of its own
	Page  string // about the address or its network, on ipinfo.io
	Place
}

// Day keeps the numbers of the last 24 hours, in buckets of an hour.
type Day struct {
	mu     sync.Mutex
	hours  map[int64]*hour
	recent []moment
	who    map[string]about
	now    func() time.Time
}

// about is what does not change about a client.
type about struct {
	country, owner, page string
}

type moment struct {
	at    time.Time
	bytes int64
}

// NewDay is a day without requests.
func NewDay() *Day {
	return &Day{hours: map[int64]*hour{}, who: map[string]about{}, now: time.Now}
}

func add(m map[string]*count, key string, bytes int64) {
	c := m[key]
	if c == nil {
		if len(m) >= mostKeys {
			return
		}
		c = &count{}
		m[key] = c
	}
	c.n++
	c.bytes += bytes
}

// step of a duration on a scale where each step is a quarter longer, so 64 steps reach from 1 ms to 20 minutes
func step(d time.Duration) int {
	ms := float64(d.Milliseconds())
	if ms < 1 {
		return 0
	}
	return min(steps-1, 1+int(math.Log(ms)/math.Log(1.25)))
}

func (s *service) median() int64 {
	var seen int64
	for i, n := range s.took {
		seen += int64(n)
		if n > 0 && seen*2 >= s.n {
			if i == 0 {
				return 0
			}
			return int64(math.Round(math.Pow(1.25, float64(i)-0.5)))
		}
	}
	return 0
}

// Add counts a request.
func (d *Day) Add(r Request, c Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	key := r.Time.Unix() / 3600
	if key <= now.Unix()/3600-hours || r.Time.After(now.Add(time.Hour)) {
		return
	}
	h := d.hours[key]
	if h == nil {
		h = newHour()
		d.hours[key] = h
		for k := range d.hours {
			if k <= now.Unix()/3600-hours {
				delete(d.hours, k)
			}
		}
	}
	h.n++
	h.bytes += r.Bytes
	if r.Service != "" {
		s := h.services[r.Service]
		if s == nil {
			s = &service{}
			h.services[r.Service] = s
		}
		s.n++
		s.bytes += r.Bytes
		s.took[step(r.Took)]++
	}
	add(h.clients, c.Name, r.Bytes)
	if c.Country != "" || c.Owner != "" || c.Page != "" {
		if len(d.who) > 2*mostKeys {
			clear(d.who)
		}
		d.who[c.Name] = about{c.Country, c.Owner, c.Page}
	}
	if c.Country != "" {
		add(h.countries, c.Country, r.Bytes)
		if len(h.places) < mostKeys {
			h.places[c.Place]++
		}
	}
	switch {
	case r.Status == 429:
		h.tooFast++
	case r.Status == 401 || r.Status == 403:
		h.noAccess++
	case r.Status == 404:
		h.notFound++
	case r.Status >= 500:
		h.broken++
	}
	if now.Sub(r.Time) < time.Minute {
		d.recent = append(d.recent, moment{r.Time, r.Bytes})
	}
}

// Row is a line in one of the lists.
type Row struct {
	Name    string  `json:"name"`
	Country string  `json:"cc,omitempty"`
	Owner   string  `json:"by,omitempty"`
	Page    string  `json:"ip,omitempty"`
	N       int64   `json:"n"`
	Bytes   int64   `json:"bytes"`
	Median  int64   `json:"ms,omitempty"`
	Hours   []int64 `json:"hours,omitempty"`
	Up      *bool   `json:"up,omitempty"`
}

// Spot is a place on the map and how many requests came from it in this hour and the one before.
type Spot struct {
	Country string  `json:"cc"`
	Lat     float32 `json:"la"`
	Lon     float32 `json:"lo"`
	N       int64   `json:"n"`
}

// Summary is everything the tiles show.
type Summary struct {
	Minute    int     `json:"minute"`
	Bits      int64   `json:"bits"` // a second, over the last minute
	Total     int64   `json:"total"`
	Bytes     int64   `json:"bytes"`
	Visitors  int     `json:"visitors"`
	Hours     []int64 `json:"hours"`
	First     int64   `json:"first"` // unix time of the first hour
	TooFast   int64   `json:"tooFast"`
	NoAccess  int64   `json:"noAccess"`
	NotFound  int64   `json:"notFound"`
	Broken    int64   `json:"broken"`
	Services  []Row   `json:"services"`
	Clients   []Row   `json:"clients"`
	Countries []Row   `json:"countries"`
	Spots     []Spot  `json:"spots"`
}

func top(m map[string]*count, most int, more func(string) about) []Row {
	rows := make([]Row, 0, len(m))
	for k, c := range m {
		rows = append(rows, Row{Name: k, N: c.n, Bytes: c.bytes})
	}
	rows = sorted(rows, most)
	for i := range rows {
		a := more(rows[i].Name)
		rows[i].Country, rows[i].Owner, rows[i].Page = a.country, a.owner, a.page
	}
	return rows
}

func sorted(rows []Row, most int) []Row {
	slices.SortFunc(rows, func(a, b Row) int {
		if a.N != b.N {
			return int(b.N - a.N)
		}
		if a.Name < b.Name {
			return -1
		}
		return 1
	})
	return rows[:min(most, len(rows))]
}

// Summary counts the last 24 hours together.
func (d *Day) Summary() Summary {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	last := now.Unix() / 3600
	first := last - hours + 1
	s := Summary{Hours: make([]int64, hours), First: first * 3600}
	d.recent = slices.DeleteFunc(d.recent, func(m moment) bool { return now.Sub(m.at) >= time.Minute })
	s.Minute = len(d.recent)
	for _, m := range d.recent {
		s.Bits += m.bytes * 8 / 60
	}
	services, clients, countries, spots := map[string]*service{}, map[string]*count{}, map[string]*count{}, map[Place]int64{}
	perHour := map[string][]int64{}
	sum := func(to, from map[string]*count) {
		for k, c := range from {
			if to[k] == nil {
				to[k] = &count{}
			}
			to[k].n += c.n
			to[k].bytes += c.bytes
		}
	}
	for i := range int64(hours) {
		h := d.hours[first+i]
		if h == nil {
			continue
		}
		s.Hours[i] = h.n
		s.Total += h.n
		s.Bytes += h.bytes
		s.TooFast += h.tooFast
		s.NoAccess += h.noAccess
		s.NotFound += h.notFound
		s.Broken += h.broken
		for k, v := range h.services {
			t := services[k]
			if t == nil {
				t = &service{}
				services[k], perHour[k] = t, make([]int64, hours)
			}
			t.n += v.n
			t.bytes += v.bytes
			perHour[k][i] = v.n
			for j, n := range v.took {
				t.took[j] += n
			}
		}
		sum(clients, h.clients)
		sum(countries, h.countries)
		if first+i >= last-1 {
			for p, n := range h.places {
				spots[p] += n
			}
		}
	}
	s.Visitors = len(clients)
	s.Services = make([]Row, 0, len(services))
	for k, v := range services {
		s.Services = append(s.Services, Row{Name: k, N: v.n, Bytes: v.bytes, Median: v.median(), Hours: perHour[k]})
	}
	s.Services = sorted(s.Services, 40)
	s.Clients = top(clients, 20, func(k string) about { return d.who[k] })
	s.Countries = top(countries, 6, func(k string) about { return about{country: k} })
	s.Spots = make([]Spot, 0, len(spots))
	for p, n := range spots {
		s.Spots = append(s.Spots, Spot{p.Country, p.Lat, p.Lon, n})
	}
	slices.SortFunc(s.Spots, func(a, b Spot) int { return int(b.N - a.N) })
	s.Spots = s.Spots[:min(400, len(s.Spots))]
	return s
}
