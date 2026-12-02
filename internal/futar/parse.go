// Ported from hu-transit-mcp's client.py (https://github.com/kukshaus/hu-transit-mcp),
// Copyright (c) 2026 Sergej Kukshausen, MIT License; see NOTICE.

package futar

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// data is the "data" part of a response: the endpoint's entry, and the objects it refers to.
type data struct {
	Entry         json.RawMessage `json:"entry"`
	List          json.RawMessage `json:"list"`
	References    references      `json:"references"`
	LimitExceeded bool            `json:"limitExceeded"`
}

type references struct {
	Stops    map[string]stopRef   `json:"stops"`
	Routes   map[string]routeRef  `json:"routes"`
	Trips    map[string]tripRef   `json:"trips"`
	Agencies map[string]agencyRef `json:"agencies"`
	Alerts   map[string]alertRef  `json:"alerts"`
}

type stopRef struct {
	Name         string   `json:"name"`
	Lat          *float64 `json:"lat"`
	Lon          *float64 `json:"lon"`
	LocationType int      `json:"locationType"`
	Type         string   `json:"type"`
	RouteIDs     []string `json:"routeIds"`
	PlatformCode string   `json:"platformCode"`
}

type routeRef struct {
	ShortName string `json:"shortName"`
	LongName  string `json:"longName"`
	Type      string `json:"type"`
	AgencyID  string `json:"agencyId"`
}

type tripRef struct {
	RouteID              string `json:"routeId"`
	TripHeadsign         string `json:"tripHeadsign"`
	WheelchairAccessible any    `json:"wheelchairAccessible"`
}

type agencyRef struct {
	Name string `json:"name"`
}

type translated struct {
	Translations    map[string]string `json:"translations"`
	SomeTranslation string            `json:"someTranslation"`
}

func (t *translated) in(lang string) string {
	if t == nil {
		return ""
	}
	if s := t.Translations[lang]; s != "" {
		return s
	}
	return t.SomeTranslation
}

type alertRef struct {
	RouteIDs    []string    `json:"routeIds"`
	Start       int64       `json:"start"`
	End         int64       `json:"end"`
	Header      *translated `json:"header"`
	Description *translated `json:"description"`
	URL         *translated `json:"url"`
}

type stopTime struct {
	StopID                 string `json:"stopId"`
	TripID                 string `json:"tripId"`
	ServiceDate            any    `json:"serviceDate"`
	DepartureTime          int64  `json:"departureTime"`
	ArrivalTime            int64  `json:"arrivalTime"`
	PredictedDepartureTime int64  `json:"predictedDepartureTime"`
	PredictedArrivalTime   int64  `json:"predictedArrivalTime"`
	StopHeadsign           string `json:"stopHeadsign"`
	Canceled               bool   `json:"canceled"`
}

func (d *data) entry(v any) {
	if len(d.Entry) > 0 {
		_ = json.Unmarshal(d.Entry, v) // a malformed entry reads as an empty one
	}
}

// localTime turns Unix seconds into Budapest time; zero stays zero.
func localTime(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).In(Budapest)
}

func localTimeMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).In(Budapest)
}

func hm(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("15:04")
}

func roundMinutes(d time.Duration) int { return int(math.Round(d.Minutes())) }

var (
	tagRE = regexp.MustCompile(`<[^>]+>`)
	liRE  = regexp.MustCompile(`<li>`)
)

func stripHTML(s string) string {
	s = liRE.ReplaceAllString(s, "\n- ")
	s = tagRE.ReplaceAllString(s, "")
	return strings.TrimSpace(html.UnescapeString(s))
}

// lineNames returns the short names of routes, shortest first.
func lineNames(routeIDs []string, routes map[string]routeRef) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range routeIDs {
		if name := routes[id].ShortName; name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	})
	return out
}

// Coord is a latitude and longitude.
type Coord struct{ Lat, Lon float64 }

func (c Coord) String() string {
	return strconv.FormatFloat(c.Lat, 'f', -1, 64) + "," + strconv.FormatFloat(c.Lon, 'f', -1, 64)
}

var coordRE = regexp.MustCompile(`^\s*(-?\d{1,2}\.\d+)\s*,\s*(-?\d{1,3}\.\d+)\s*$`)

// ParseCoord reads "lat,lon"; ok is false for anything else, such as a stop name.
func ParseCoord(s string) (c Coord, ok bool) {
	m := coordRE.FindStringSubmatch(s)
	if m == nil {
		return Coord{}, false
	}
	lat, err1 := strconv.ParseFloat(m[1], 64)
	lon, err2 := strconv.ParseFloat(m[2], 64)
	return Coord{lat, lon}, err1 == nil && err2 == nil
}

// Stop is a stop or a station (which groups several platforms).
type Stop struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kind  string   `json:"kind" jsonschema:"station, or the stop's mode such as bus, tram, subway, rail"`
	Lines []string `json:"lines"`
	Lat   *float64 `json:"lat,omitempty"`
	Lon   *float64 `json:"lon,omitempty"`
	// Distance is set by nearby_stops only.
	Distance *int `json:"distance_m,omitempty" jsonschema:"straight-line distance from the position, in metres"`
}

func (s Stop) isStation() bool { return s.Kind == "station" }

// stopKind is "station" for a station, else the stop's mode in lower case ("stop" if unknown).
func stopKind(s stopRef) string {
	switch {
	case s.LocationType == 1:
		return "station"
	case s.Type == "":
		return "stop"
	default:
		return strings.ToLower(s.Type)
	}
}

// parseSearch reads a search.json response: stops in relevance order, stations first.
func parseSearch(d *data) []Stop {
	var e struct {
		StopIDs []string `json:"stopIds"`
	}
	d.entry(&e)
	out := []Stop{}
	for _, id := range e.StopIDs {
		s, ok := d.References.Stops[id]
		if !ok {
			continue
		}
		out = append(out, Stop{
			ID: id, Name: s.Name, Kind: stopKind(s), Lat: s.Lat, Lon: s.Lon,
			Lines: lineNames(s.RouteIDs, d.References.Routes),
		})
	}
	// Stable: keeps the relevance order within each group.
	slices.SortStableFunc(out, func(a, b Stop) int {
		switch {
		case a.isStation() == b.isStation():
			return 0
		case a.isStation():
			return -1
		default:
			return 1
		}
	})
	return out
}

// Departure is one row of a departure board.
type Departure struct {
	Line       string `json:"line"`
	Type       string `json:"type" jsonschema:"bus, tram, subway, rail, trolleybus, ferry..."`
	Operator   string `json:"operator,omitempty"`
	To         string `json:"to" jsonschema:"headsign"`
	Planned    string `json:"planned" jsonschema:"scheduled time, YYYY-MM-DD HH:MM"`
	Expected   string `json:"expected" jsonschema:"live prediction, or the scheduled time without one (HH:MM)"`
	InMin      int    `json:"in_min" jsonschema:"minutes from the board's start until the expected departure"`
	DelayMin   *int   `json:"delay_min" jsonschema:"null without a live prediction"`
	Realtime   bool   `json:"realtime"`
	Cancelled  bool   `json:"cancelled"`
	Stop       string `json:"stop,omitempty"`
	Platform   string `json:"platform,omitempty"`
	Wheelchair any    `json:"wheelchair,omitempty"`
	expected   time.Time
}

func parseDepartures(d *data, now time.Time) []Departure {
	var e struct {
		StopTimes []stopTime `json:"stopTimes"`
	}
	d.entry(&e)
	refs := d.References
	rows := []Departure{}
	for _, st := range e.StopTimes {
		trip := refs.Trips[st.TripID]
		route := refs.Routes[trip.RouteID]
		planned := localTime(cmp.Or(st.DepartureTime, st.ArrivalTime))
		if planned.IsZero() {
			continue
		}
		predicted := localTime(cmp.Or(st.PredictedDepartureTime, st.PredictedArrivalTime))
		expected := planned
		var delay *int
		if !predicted.IsZero() {
			expected = predicted
			delay = new(roundMinutes(predicted.Sub(planned)))
		}
		stop := refs.Stops[st.StopID]
		rows = append(rows, Departure{
			Line:       cmp.Or(route.ShortName, route.LongName),
			Type:       strings.ToLower(route.Type),
			Operator:   refs.Agencies[route.AgencyID].Name,
			To:         cmp.Or(st.StopHeadsign, trip.TripHeadsign),
			Planned:    planned.Format("2006-01-02 15:04"),
			Expected:   hm(expected),
			InMin:      max(0, roundMinutes(expected.Sub(now))),
			DelayMin:   delay,
			Realtime:   !predicted.IsZero(),
			Cancelled:  st.Canceled,
			Stop:       stop.Name,
			Platform:   stop.PlatformCode,
			Wheelchair: trip.WheelchairAccessible,
			expected:   expected,
		})
	}
	slices.SortStableFunc(rows, func(a, b Departure) int { return a.expected.Compare(b.expected) })
	return rows
}

// Itinerary is one way to make a trip.
type Itinerary struct {
	Depart    string `json:"depart"`
	Arrive    string `json:"arrive"`
	Minutes   int    `json:"minutes"`
	Transfers int    `json:"transfers"`
	WalkM     int    `json:"walk_m" jsonschema:"metres on foot"`
	Legs      []Leg  `json:"legs"`
}

// Leg is a walk or a ride. Walks have minutes and metres; rides have the line and its delay.
type Leg struct {
	Mode     string `json:"mode" jsonschema:"walk, bus, tram, subway, rail..."`
	Line     string `json:"line,omitempty"`
	Headsign string `json:"headsign,omitempty"`
	From     string `json:"from"`
	To       string `json:"to"`
	Depart   string `json:"depart"`
	Arrive   string `json:"arrive"`
	Minutes  *int   `json:"minutes,omitempty"`
	Meters   *int   `json:"meters,omitempty"`
	DelayMin *int   `json:"delay_min,omitempty"`
	Realtime *bool  `json:"realtime,omitempty"`
	Stops    *int   `json:"stops,omitempty" jsonschema:"stops ridden"`
}

type planPlace struct {
	Name      string `json:"name"`
	StopIndex int    `json:"stopIndex"`
}

type planLeg struct {
	Mode           string    `json:"mode"`
	StartTime      int64     `json:"startTime"`
	EndTime        int64     `json:"endTime"`
	Duration       float64   `json:"duration"`
	Distance       float64   `json:"distance"`
	From           planPlace `json:"from"`
	To             planPlace `json:"to"`
	RouteShortName string    `json:"routeShortName"`
	Route          string    `json:"route"`
	Headsign       string    `json:"headsign"`
	DepartureDelay float64   `json:"departureDelay"`
	RealTime       bool      `json:"realTime"`
}

func parsePlan(d *data, maxResults int) []Itinerary {
	var e struct {
		Plan struct {
			Itineraries []struct {
				StartTime    int64     `json:"startTime"`
				EndTime      int64     `json:"endTime"`
				Duration     float64   `json:"duration"`
				Transfers    int       `json:"transfers"`
				WalkDistance float64   `json:"walkDistance"`
				Legs         []planLeg `json:"legs"`
			} `json:"itineraries"`
		} `json:"plan"`
	}
	d.entry(&e)
	its := e.Plan.Itineraries
	out := []Itinerary{}
	for _, it := range its[:min(maxResults, len(its))] {
		legs := []Leg{}
		for _, leg := range it.Legs {
			start, end := localTimeMillis(leg.StartTime), localTimeMillis(leg.EndTime)
			if leg.Mode == "WALK" {
				ms := leg.Duration // milliseconds in FUTÁR's plans
				if ms == 0 {
					ms = float64(end.Sub(start).Milliseconds())
				}
				minutes := int(math.Round(ms / 60000))
				meters := int(math.Round(leg.Distance))
				if n := len(legs); n > 0 && legs[n-1].Mode == "walk" { // merge consecutive walks
					last := &legs[n-1]
					last.To = leg.To.Name
					last.Arrive = hm(end)
					*last.Minutes += minutes
					*last.Meters += meters
					continue
				}
				legs = append(legs, Leg{
					Mode: "walk", From: leg.From.Name, To: leg.To.Name,
					Depart: hm(start), Arrive: hm(end), Minutes: &minutes, Meters: &meters,
				})
				continue
			}
			var stops *int
			if n := leg.To.StopIndex - leg.From.StopIndex; n != 0 {
				stops = &n
			}
			legs = append(legs, Leg{
				Mode:     strings.ToLower(leg.Mode),
				Line:     cmp.Or(leg.RouteShortName, leg.Route),
				Headsign: leg.Headsign,
				From:     leg.From.Name,
				To:       leg.To.Name,
				Depart:   hm(start),
				Arrive:   hm(end),
				DelayMin: new(int(math.Round(leg.DepartureDelay / 60))),
				Realtime: new(leg.RealTime),
				Stops:    stops,
			})
		}
		for i := range legs { // the planner names the walking ends "Origin" and "Destination"
			if i == 0 && legs[i].From == "Origin" {
				legs[i].From = "start"
			}
			if legs[i].To == "Destination" {
				legs[i].To = "destination"
			}
		}
		out = append(out, Itinerary{
			Depart:    hm(localTimeMillis(it.StartTime)),
			Arrive:    hm(localTimeMillis(it.EndTime)),
			Minutes:   int(math.Round(it.Duration / 60)),
			Transfers: it.Transfers,
			WalkM:     int(math.Round(it.WalkDistance)),
			Legs:      legs,
		})
	}
	return out
}

// Alert is a disruption, closure or diversion.
type Alert struct {
	Title   string   `json:"title"`
	Details string   `json:"details"`
	Lines   []string `json:"lines"`
	From    string   `json:"from,omitempty" jsonschema:"YYYY-MM-DD HH:MM"`
	Until   string   `json:"until,omitempty" jsonschema:"YYYY-MM-DD HH:MM"`
	URL     string   `json:"url,omitempty"`
}

func parseAlerts(d *data, lang, line string, includeFuture bool) []Alert {
	var e struct {
		AlertIDs    []string `json:"alertIds"`
		AlertGroups []struct {
			ID       string   `json:"id"`
			AlertIDs []string `json:"alertIds"`
		} `json:"alertGroups"`
	}
	d.entry(&e)
	ids := e.AlertIDs
	if len(e.AlertGroups) > 0 {
		active := map[string]bool{}
		for _, g := range e.AlertGroups {
			if g.ID == "ACTIVE-ALERT" || (includeFuture && g.ID == "FUTURE-ALERT") {
				for _, id := range g.AlertIDs {
					active[id] = true
				}
			}
		}
		ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !active[id] })
	}
	line = strings.ToLower(line)
	out := []Alert{}
	for _, id := range ids {
		a, ok := d.References.Alerts[id]
		if !ok {
			continue
		}
		lines := lineNames(a.RouteIDs, d.References.Routes)
		slices.Sort(lines)
		header := a.Header.in(lang)
		if line != "" && !slices.ContainsFunc(lines, func(l string) bool { return strings.ToLower(l) == line }) &&
			!strings.Contains(strings.ToLower(header), line) {
			continue
		}
		out = append(out, Alert{
			Title:   header,
			Details: stripHTML(a.Description.in(lang)),
			Lines:   lines,
			From:    dateTime(a.Start),
			Until:   dateTime(a.End),
			URL:     a.URL.in(lang),
		})
	}
	return out
}

func dateTime(sec int64) string {
	if sec == 0 {
		return ""
	}
	return localTime(sec).Format("2006-01-02 15:04")
}

// serviceKey identifies one run of a trip: the trip and its service day.
func serviceKey(st stopTime) string { return st.TripID + "@" + fmt.Sprint(st.ServiceDate) }

// parseNearby reads a stops-for-location.json response around at: nearest first, with the
// platforms of one station merged into the station (its id gives departures from all of them).
func parseNearby(d *data, at Coord) []Stop {
	var list []struct {
		ID string `json:"id"`
		stopRef
		ParentStationID string `json:"parentStationId"`
	}
	if len(d.List) > 0 {
		_ = json.Unmarshal(d.List, &list) // a malformed list reads as no stops
	}
	out := []Stop{}
	routeIDs := [][]string{}
	index := map[string]int{}
	for _, s := range list {
		stop := Stop{ID: s.ID, Name: s.Name, Kind: stopKind(s.stopRef), Lat: s.Lat, Lon: s.Lon,
			Distance: metres(at, s.Lat, s.Lon)}
		if s.ParentStationID != "" {
			stop.ID, stop.Kind = s.ParentStationID, "station"
			if p, ok := d.References.Stops[s.ParentStationID]; ok && p.Name != "" {
				stop.Name = p.Name
				if p.Lat != nil && p.Lon != nil {
					stop.Lat, stop.Lon = p.Lat, p.Lon
				}
			}
		}
		if stop.ID == "" {
			continue
		}
		if i, ok := index[stop.ID]; ok { // another platform of a station already listed
			routeIDs[i] = append(routeIDs[i], s.RouteIDs...)
			if stop.Distance != nil && (out[i].Distance == nil || *stop.Distance < *out[i].Distance) {
				out[i].Distance = stop.Distance
			}
			continue
		}
		index[stop.ID] = len(out)
		out = append(out, stop)
		routeIDs = append(routeIDs, s.RouteIDs)
	}
	for i := range out {
		out[i].Lines = lineNames(routeIDs[i], d.References.Routes)
	}
	// Stable: keeps the API's order for equal distances; unknown distances last.
	slices.SortStableFunc(out, func(a, b Stop) int {
		switch {
		case a.Distance == nil || b.Distance == nil:
			return cmp.Compare(boolInt(a.Distance == nil), boolInt(b.Distance == nil))
		default:
			return cmp.Compare(*a.Distance, *b.Distance)
		}
	})
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// metres is the great-circle distance from at to (lat, lon), rounded; nil without a position.
func metres(at Coord, lat, lon *float64) *int {
	if lat == nil || lon == nil {
		return nil
	}
	const earth = 6371000.0 // mean radius, metres
	rad := math.Pi / 180
	dLat, dLon := (*lat-at.Lat)*rad, (*lon-at.Lon)*rad
	h := math.Pow(math.Sin(dLat/2), 2) + math.Cos(at.Lat*rad)*math.Cos(*lat*rad)*math.Pow(math.Sin(dLon/2), 2)
	return new(int(math.Round(2 * earth * math.Asin(math.Sqrt(h)))))
}
