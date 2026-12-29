// Package loki reads log lines from Loki.
package loki

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Limit is the most lines that Loki gives at once.
const Limit = 5000

// Line is a log line, and the machine it is from.
type Line struct {
	At       time.Time
	Instance string
	Text     string
}

// Client asks one Loki.
type Client struct {
	Base string
	HTTP *http.Client
}

// New is a client for the Loki at this address.
func New(base string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type answer struct {
	Data struct {
		Result []struct {
			Stream map[string]string `json:"stream"`
			Values [][2]string       `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// Range gives the lines from start up to, but not including, end. With newest it starts at the end when there are more
// than Limit. The lines are always in order of time.
func (c *Client) Range(ctx context.Context, query string, start, end time.Time, newest bool) ([]Line, error) {
	direction := "forward"
	if newest {
		direction = "backward"
	}
	q := url.Values{"query": {query}, "limit": {strconv.Itoa(Limit)}, "direction": {direction},
		"start": {strconv.FormatInt(start.UnixNano(), 10)}, "end": {strconv.FormatInt(end.UnixNano(), 10)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/loki/api/v1/query_range?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return nil, fmt.Errorf("loki: %s: %s", res.Status, text)
	}
	var a answer
	if err := json.NewDecoder(res.Body).Decode(&a); err != nil {
		return nil, fmt.Errorf("loki: %w", err)
	}
	var lines []Line
	for _, s := range a.Data.Result {
		for _, v := range s.Values {
			ns, err := strconv.ParseInt(v[0], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("loki: %w", err)
			}
			lines = append(lines, Line{At: time.Unix(0, ns), Instance: s.Stream["instance"], Text: v[1]})
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return a.At.Compare(b.At) })
	return lines, nil
}
