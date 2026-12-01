// Ported from hu-transit-mcp's client.py (https://github.com/kukshaus/hu-transit-mcp),
// Copyright (c) 2026 Sergej Kukshausen, MIT License; see NOTICE.

package futar

import (
	"cmp"
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

var railLineRE = regexp.MustCompile(`^(IC|IR|Sz|EC|EN|Ex|rjx|RJX|RJ|NJ|IP|R|S\d*|G\d+|Z\d+)$`)

// cityStations maps a city to its rail terminals: a city name alone finds street names
// ("Budapesti út").
var cityStations = map[string][]string{
	"budapest": {"Budapest-Keleti", "Budapest-Nyugati", "Budapest-Déli", "Kelenföld"},
}

const (
	boardWindow = 240 // minutes per board request
	boardLimit  = 200 // rows per board request: the API rejects more
	// arrivalTail is how far past midnight arrivals are read, for long and night trains.
	arrivalTail = 720
	// boardConcurrency bounds the board requests of one call in flight at a time.
	boardConcurrency = 4
)

func isRailStop(s Stop) bool { return slices.ContainsFunc(s.Lines, railLineRE.MatchString) }

// RailStations returns the rail stops for a station or city name; a city may map to several
// terminals.
func (c *Client) RailStations(ctx context.Context, query string) ([]Stop, error) {
	names, ok := cityStations[strings.ToLower(strings.TrimSpace(query))]
	if !ok {
		names = []string{query}
	}
	out := []Stop{}
	for _, name := range names {
		found, err := c.SearchStops(ctx, name, 8)
		if err != nil {
			return nil, err
		}
		rail := slices.DeleteFunc(slices.Clone(found), func(s Stop) bool { return !isRailStop(s) })
		if i := slices.IndexFunc(rail, func(s Stop) bool { return strings.EqualFold(s.Name, name) }); i >= 0 {
			out = append(out, rail[i])
		} else if len(rail) > 0 {
			out = append(out, rail[0])
		}
	}
	if len(out) == 0 {
		return nil, errorf("No railway station found for '%s'. Try e.g. 'Miskolc-Tiszai' or 'Budapest-Keleti'.", query)
	}
	return out, nil
}

// boardRow is a rail stop time on one station's board.
type boardRow struct {
	trip      string // trip and service day
	time      int64  // planned, Unix seconds
	predicted int64  // 0 without a live prediction
	line      string
	headsign  string
	station   string
	cancelled bool
}

func boardRows(d *data, departures bool) []boardRow {
	var e struct {
		StopTimes []stopTime `json:"stopTimes"`
	}
	d.entry(&e)
	refs := d.References
	rows := []boardRow{}
	for _, st := range e.StopTimes {
		trip := refs.Trips[st.TripID]
		route := refs.Routes[trip.RouteID]
		if route.Type != "RAIL" {
			continue
		}
		planned, predicted := st.ArrivalTime, st.PredictedArrivalTime
		if departures {
			planned, predicted = st.DepartureTime, st.PredictedDepartureTime
		}
		if planned == 0 {
			continue
		}
		rows = append(rows, boardRow{
			trip:      serviceKey(st),
			time:      planned,
			predicted: predicted,
			line:      route.ShortName,
			headsign:  cmp.Or(st.StopHeadsign, trip.TripHeadsign),
			station:   refs.Stops[st.StopID].Name,
			cancelled: st.Canceled,
		})
	}
	return rows
}

// board reads minutes of a station's rail board from start (Unix seconds), splitting the window
// when a busy station has more rows than one request returns.
func (c *Client) board(ctx context.Context, stop Stop, start int64, minutes int, departures bool) ([]boardRow, error) {
	d, err := c.get(ctx, "arrivals-and-departures-for-stop.json", url.Values{
		"stopId":         {stop.ID},
		"time":           {strconv.FormatInt(start, 10)},
		"minutesBefore":  {"0"},
		"minutesAfter":   {strconv.Itoa(minutes)},
		"limit":          {strconv.Itoa(boardLimit)},
		"onlyDepartures": {strconv.FormatBool(departures)},
	})
	if err != nil {
		return nil, err
	}
	if d.LimitExceeded && minutes > 30 {
		half := minutes / 2
		first, err := c.board(ctx, stop, start, half, departures)
		if err != nil {
			return nil, err
		}
		second, err := c.board(ctx, stop, start+int64(half)*60, minutes-half, departures)
		if err != nil {
			return nil, err
		}
		return append(first, second...), nil
	}
	rows := boardRows(d, departures)
	for i := range rows {
		if rows[i].station == "" {
			rows[i].station = stop.Name
		}
	}
	return rows, nil
}

// Connection is a direct train between two stations.
type Connection struct {
	Depart      string `json:"depart"`
	Arrive      string `json:"arrive"`
	ArriveDate  string `json:"arrive_date" jsonschema:"YYYY-MM-DD, for trains arriving after midnight"`
	Minutes     int    `json:"minutes"`
	Train       string `json:"train" jsonschema:"train category, e.g. IC, IR, S70"`
	Headsign    string `json:"headsign"`
	FromStation string `json:"from_station"`
	ToStation   string `json:"to_station"`
	DelayMin    *int   `json:"delay_min" jsonschema:"live delay at departure; null without a prediction"`
	Cancelled   bool   `json:"cancelled"`
	Detour      bool   `json:"detour" jsonschema:"more than 1.5x the fastest train's time (the long way round)"`
}

// TrainConnections lists the direct trains from origin to destination stations on day, leaving
// at or after fromTime ("HH:MM", from midnight when empty).
func (c *Client) TrainConnections(ctx context.Context, origin, destination []Stop, day time.Time, fromTime string) ([]Connection, error) {
	day = day.In(Budapest)
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, Budapest)
	if fromTime != "" {
		parsed, err := time.Parse("15:04", fromTime)
		if err != nil {
			return nil, errorf("from_time must look like '07:30', got '%s'", fromTime)
		}
		start = start.Add(time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute)
	}
	t0 := start.Unix()
	endOfDay := time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 0, 0, Budapest).Unix()
	depMinutes := max(1, int((endOfDay-t0)/60)+1)

	type job struct {
		stop       Stop
		start      int64
		minutes    int
		departures bool
	}
	var jobs []job
	for _, s := range origin {
		for off := 0; off < depMinutes; off += boardWindow {
			jobs = append(jobs, job{s, t0 + int64(off)*60, min(boardWindow, depMinutes-off), true})
		}
	}
	for _, s := range destination {
		for off := 0; off < depMinutes+arrivalTail; off += boardWindow {
			jobs = append(jobs, job{s, t0 + int64(off)*60, boardWindow, false})
		}
	}

	results := make([][]boardRow, len(jobs))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(boardConcurrency)
	for i, j := range jobs {
		g.Go(func() error {
			rows, err := c.board(gctx, j.stop, j.start, j.minutes, j.departures)
			results[i] = rows
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	var deps, arrs []boardRow
	for i, j := range jobs {
		if j.departures {
			deps = append(deps, results[i]...)
		} else {
			arrs = append(arrs, results[i]...)
		}
	}
	return matchConnections(deps, arrs), nil
}

// matchConnections pairs each departure with the trip's next arrival at the destination: a
// trip seen on both boards, later at the destination, is a direct train.
func matchConnections(departures, arrivals []boardRow) []Connection {
	arrByTrip := map[string][]boardRow{}
	for _, a := range arrivals {
		arrByTrip[a.trip] = append(arrByTrip[a.trip], a)
	}
	type seenKey struct {
		trip string
		time int64
	}
	seen := map[seenKey]bool{}
	type match struct {
		conn Connection
		t    int64
	}
	var matches []match
	for _, d := range departures {
		for _, a := range arrByTrip[d.trip] {
			k := seenKey{d.trip, d.time}
			if a.time <= d.time || seen[k] {
				continue
			}
			seen[k] = true
			var delay *int
			if d.predicted != 0 {
				delay = new(roundMinutes(time.Duration(d.predicted-d.time) * time.Second))
			}
			arrive := localTime(a.time)
			matches = append(matches, match{Connection{
				Depart:      hm(localTime(d.time)),
				Arrive:      hm(arrive),
				ArriveDate:  arrive.Format("2006-01-02"),
				Minutes:     roundMinutes(time.Duration(a.time-d.time) * time.Second),
				Train:       d.line,
				Headsign:    d.headsign,
				FromStation: d.station,
				ToStation:   a.station,
				DelayMin:    delay,
				Cancelled:   d.cancelled || a.cancelled,
			}, d.time})
			break
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return cmp.Compare(a.t, b.t) })
	out := make([]Connection, len(matches))
	fastest := 0
	for i, m := range matches {
		out[i] = m.conn
		if i == 0 || m.conn.Minutes < fastest {
			fastest = m.conn.Minutes
		}
	}
	for i := range out { // e.g. the long way round via Debrecen
		out[i].Detour = float64(out[i].Minutes) > float64(fastest)*1.5
	}
	return out
}
