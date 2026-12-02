// Package futar is a small client for the official BKK FUTÁR API (Budapest public transport):
// BKK metro, tram, bus, trolleybus and HÉV, MÁV trains and Volánbusz. Docs and free keys:
// https://opendata.bkk.hu
//
// Ported from hu-transit-mcp's client.py (https://github.com/kukshaus/hu-transit-mcp),
// Copyright (c) 2026 Sergej Kukshausen, MIT License; see NOTICE.
package futar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Budapest without the image's zoneinfo

	"golang.org/x/time/rate"
)

// DefaultBaseURL is the FUTÁR API's address.
const DefaultBaseURL = "https://futar.bkk.hu/api/query/v1/ws/otp/api/where"

const (
	appVersion = "hu-transit-mcp-remote"
	// maxBody caps a response; the largest real ones (a busy station's board) are a few MB.
	maxBody = 32 << 20
)

// Budapest is the time zone of every time the API and the tools use.
var Budapest = mustLoadLocation("Europe/Budapest")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Error is an error to show the caller. Its message never contains the request URL or the
// response body: the API echoes the key back in both.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func errorf(format string, args ...any) *Error { return &Error{fmt.Sprintf(format, args...)} }

// Options configure a Client.
type Options struct {
	// BaseURL overrides DefaultBaseURL (tests).
	BaseURL string
	// HTTPClient overrides the default client with a 20-second timeout.
	HTTPClient *http.Client
	// RequestsPerSecond caps the requests to the API across all callers (default 10), so one
	// tool call (a day of trains is dozens of requests) can't trip the key's rate limit.
	RequestsPerSecond float64
}

// Client calls the FUTÁR API with one key.
type Client struct {
	baseURL  string
	key      string
	http     *http.Client
	limiter  *rate.Limiter
	searches *ttlCache[string, []Stop]
	alerts   *ttlCache[string, *data]
}

// New returns a client for the key.
func New(key string, opts Options) *Client {
	c := &Client{
		baseURL:  strings.TrimRight(opts.BaseURL, "/"),
		key:      key,
		http:     opts.HTTPClient,
		searches: newTTLCache[string, []Stop](10*time.Minute, 512),
		alerts:   newTTLCache[string, *data](time.Minute, 4),
	}
	if c.baseURL == "" {
		c.baseURL = DefaultBaseURL
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 20 * time.Second}
	}
	rps := opts.RequestsPerSecond
	if rps <= 0 {
		rps = 10
	}
	c.limiter = rate.NewLimiter(rate.Limit(rps), int(max(1, rps)))
	return c
}

// response is the API's envelope.
type response struct {
	Code   int    `json:"code"`
	Status string `json:"status"`
	Text   string `json:"text"`
	Data   data   `json:"data"`
}

func (c *Client) get(ctx context.Context, endpoint string, params url.Values) (*data, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, errorf("The request was cancelled before it reached the BKK FUTÁR API.")
	}
	params.Set("key", c.key)
	params.Set("version", "4")
	params.Set("appVersion", appVersion)
	params.Set("includeReferences", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/"+endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, errorf("Could not build the BKK FUTÁR request.")
	}
	resp, err := c.http.Do(req)
	if err != nil { // *url.Error's message includes the URL, and with it the key
		return nil, errorf("Could not reach the BKK FUTÁR API (%s).", failureKind(err))
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errorf("BKK API refused the key (%d). Check BKK_API_KEY.", resp.StatusCode)
	case http.StatusTooManyRequests:
		return nil, errorf("BKK API rate limit reached. Try again shortly.")
	}
	var body response
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&body); err != nil {
		return nil, errorf("BKK API returned HTTP %d without JSON.", resp.StatusCode)
	}
	if body.Code != http.StatusOK {
		msg := fmt.Sprintf("BKK API error: %s - %s", body.Status, body.Text)
		return nil, &Error{strings.ReplaceAll(msg, c.key, "***")}
	}
	return &body.Data, nil
}

// failureKind names a transport failure without the URL.
func failureKind(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	default:
		return "connection failed"
	}
}

// StopsNear returns the stops and stations within radius metres of at, nearest first, at most
// limit. Platforms of one station come back as the station. Not cached: positions rarely repeat.
func (c *Client) StopsNear(ctx context.Context, at Coord, radius, limit int) ([]Stop, error) {
	d, err := c.get(ctx, "stops-for-location.json", url.Values{
		"lat":    {strconv.FormatFloat(at.Lat, 'f', 6, 64)},
		"lon":    {strconv.FormatFloat(at.Lon, 'f', 6, 64)},
		"radius": {strconv.Itoa(radius)},
	})
	if err != nil {
		return nil, err
	}
	stops := parseNearby(d, at)
	return stops[:min(limit, len(stops))], nil
}

// SearchStops returns stops and stations matching query, stations first.
func (c *Client) SearchStops(ctx context.Context, query string, limit int) ([]Stop, error) {
	key := strings.ToLower(strings.TrimSpace(query))
	stops, ok := c.searches.get(key)
	if !ok {
		d, err := c.get(ctx, "search.json", url.Values{"query": {query}})
		if err != nil {
			return nil, err
		}
		stops = parseSearch(d)
		c.searches.put(key, stops)
	}
	return stops[:min(limit, len(stops))], nil
}

// ResolveStop turns a stop name or id into a stop: an id as it is, a name through the search.
func (c *Client) ResolveStop(ctx context.Context, query string) (Stop, error) {
	query = strings.TrimSpace(query)
	for _, prefix := range []string{"BKK_", "STOP_", "volan_"} {
		if strings.HasPrefix(query, prefix) {
			return Stop{ID: query, Name: query, Lines: []string{}}, nil
		}
	}
	found, err := c.SearchStops(ctx, query, 1)
	if err != nil {
		return Stop{}, err
	}
	if len(found) == 0 {
		return Stop{}, errorf("No stop found for '%s'. Try a shorter name, e.g. 'Deák' or 'Keleti'.", query)
	}
	return found[0], nil
}

// Departures returns the board of a stop from start (now when zero) for minutes ahead, and the
// stop's name from the API (empty if it gave none).
func (c *Client) Departures(ctx context.Context, stopID string, start time.Time, minutes, limit int) (string, []Departure, error) {
	params := url.Values{
		"stopId":         {stopID},
		"minutesBefore":  {"0"},
		"minutesAfter":   {strconv.Itoa(minutes)},
		"limit":          {strconv.Itoa(limit)},
		"onlyDepartures": {"true"},
	}
	now := start
	if start.IsZero() {
		now = time.Now()
	} else { // FUTÁR silently ignores "startTime"; the board's start is "time" in Unix seconds
		params.Set("time", strconv.FormatInt(start.Unix(), 10))
	}
	d, err := c.get(ctx, "arrivals-and-departures-for-stop.json", params)
	if err != nil {
		return "", nil, err
	}
	return d.References.Stops[stopID].Name, parseDepartures(d, now.In(Budapest)), nil
}

// PlanTrip plans up to maxResults itineraries between two coordinates, leaving at when (or
// arriving by it), now when zero.
func (c *Client) PlanTrip(ctx context.Context, from, to Coord, when time.Time, arriveBy bool, maxResults int) ([]Itinerary, error) {
	params := url.Values{
		"fromPlace": {from.String()},
		"toPlace":   {to.String()},
		"mode":      {"TRANSIT,WALK"},
		"arriveBy":  {strconv.FormatBool(arriveBy)},
	}
	if !when.IsZero() {
		local := when.In(Budapest)
		params.Set("date", local.Format("2006-01-02"))
		params.Set("time", local.Format("15:04"))
	}
	d, err := c.get(ctx, "plan-trip.json", params)
	if err != nil {
		return nil, err
	}
	return parsePlan(d, maxResults), nil
}

// Alerts returns the current disruptions (and planned ones with includeFuture) in lang, only
// those of line when it isn't empty.
func (c *Client) Alerts(ctx context.Context, lang, line string, includeFuture bool) ([]Alert, error) {
	d, ok := c.alerts.get("")
	if !ok {
		var err error
		if d, err = c.get(ctx, "alert-search.json", url.Values{"query": {""}}); err != nil {
			return nil, err
		}
		c.alerts.put("", d)
	}
	return parseAlerts(d, lang, line, includeFuture), nil
}
