// Package tools defines the MCP tools over the FUTÁR client: the five tools, names and parameters
// of hu-transit-mcp's server.py (https://github.com/kukshaus/hu-transit-mcp, Copyright (c) 2026
// Sergej Kukshausen, MIT License; see NOTICE), plus nearby_stops, with descriptions that carry
// what claude.ai would otherwise miss (it ignores the server's instructions).
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gergodrazsdik/hu-transit-mcp-remote/internal/futar"
)

// Instructions is the server's instructions field (Claude Code reads it; claude.ai doesn't).
const Instructions = "Live public transport data for Budapest and around from the official BKK FUTÁR API: " +
	"BKK metro, tram, bus, trolleybus and HÉV, MÁV trains nationwide (including long-distance and " +
	"international) and Volánbusz. Stop search by name or near a position, live departures with " +
	"delays, trip planning, day timetables between stations and service alerts. Read-only. Times " +
	"are Budapest local time. " +
	"Stop names are Hungarian (e.g. 'Deák Ferenc tér', 'Keleti pályaudvar', 'Budapest-Nyugati')."

// Guard runs before every tool call; an error refuses the call with its message.
type Guard func(ctx context.Context, req *mcp.CallToolRequest) error

// Register adds the tools to server. guard may be nil.
func Register(server *mcp.Server, client *futar.Client, guard Guard, log *slog.Logger) {
	t := &toolset{client: client, guard: guard, log: log}
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(true)}

	add(t, server, &mcp.Tool{
		Name:  "find_stop",
		Title: "Find a stop",
		Description: "Search stops and stations by name; stations (which group several platforms) come first. " +
			"Names are Hungarian and accents matter ('Deák Ferenc tér', 'Széll Kálmán tér'); a short part " +
			"of the name works ('Deák', 'Keleti'). Use the returned id with departures when a name is ambiguous.",
		Annotations: readOnly,
	}, schema[FindStopIn](limits{"limit": {1, 30, 10}}), t.findStop)

	add(t, server, &mcp.Tool{
		Name:  "nearby_stops",
		Title: "Stops near a position",
		Description: "Stops and stations near a position ('lat,lon', such as the user's current location), " +
			"nearest first, with their lines and straight-line distance in metres. A station groups its " +
			"platforms: use its id with departures for 'the next tram near me', or plan_trip from the " +
			"position for a route.",
		Annotations: readOnly,
	}, schema[NearbyStopsIn](limits{"radius": {50, 1000, 300}, "limit": {1, 30, 10}}), t.nearbyStops)

	add(t, server, &mcp.Tool{
		Name:  "departures",
		Title: "Departure board",
		Description: "Live departure board of a stop or station: line, direction, planned and expected time, " +
			"minutes until departure, delay and cancellations. For 'when is the next tram/bus/metro/train " +
			"from X'. Times are Budapest local time. Stop names are Hungarian; a stop id from find_stop is " +
			"exact.",
		Annotations: readOnly,
	}, schema[DeparturesIn](limits{"minutes": {1, 240, 30}, "limit": {1, 100, 20}}), t.departures)

	add(t, server, &mcp.Tool{
		Name:  "plan_trip",
		Title: "Plan a trip",
		Description: "Plan a public transport trip between two places in and around Budapest, with walking, " +
			"transfers and live delays. Places are stop names (Hungarian) or 'lat,lon'. For journeys between " +
			"cities by train, train_connections lists the whole day's direct trains.",
		Annotations: readOnly,
	}, schema[PlanTripIn](limits{"max_results": {1, 5, 3}}), t.planTrip)

	add(t, server, &mcp.Tool{
		Name:  "train_connections",
		Title: "Direct trains between stations",
		Description: "All direct MÁV trains between two stations for a whole day, like a timetable: for " +
			"'which trains go from A to B tomorrow'. A city name means its stations ('Budapest' = Keleti, " +
			"Nyugati, Déli and Kelenföld). Direct trains only; use plan_trip for routes with a change.",
		Annotations: readOnly,
	}, schema[TrainConnectionsIn](nil), t.trainConnections)

	add(t, server, &mcp.Tool{
		Name:  "service_alerts",
		Title: "Service alerts",
		Description: "Current disruptions, closures and diversions (BKK and MÁV), optionally for one line " +
			"and planned future ones. Check it when a line's departures look wrong or missing.",
		Annotations: readOnly,
	}, withEnum(schema[ServiceAlertsIn](limits{"limit": {1, 100, 30}}), "language", "en", "hu"), t.serviceAlerts)
}

type toolset struct {
	client *futar.Client
	guard  Guard
	log    *slog.Logger
}

// add registers a handler behind the guard, with errors made fit to show: FUTÁR's own
// messages, the guard's refusals and input errors as they are, anything else generic.
func add[In, Out any](t *toolset, server *mcp.Server, tool *mcp.Tool, in *jsonschema.Schema, h func(context.Context, In) (Out, error)) {
	tool.InputSchema = in
	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, input In) (*mcp.CallToolResult, Out, error) {
		start := time.Now()
		var out Out
		var err error
		if t.guard != nil {
			err = t.guard(ctx, req)
		}
		if err == nil {
			out, err = h(ctx, input)
		}
		if t.log != nil {
			t.log.LogAttrs(ctx, slog.LevelInfo, "tool call", slog.String("tool", tool.Name),
				slog.Duration("took", time.Since(start)), slog.Bool("ok", err == nil))
		}
		if err != nil {
			var shown interface{ shown() }
			var futarErr *futar.Error
			if !errors.As(err, &futarErr) && !errors.As(err, &shown) {
				if t.log != nil {
					t.log.Error("tool failed", slog.String("tool", tool.Name), slog.Any("error", err))
				}
				err = &UserError{Msg: "Internal error; try again."}
			}
			return nil, out, err
		}
		return nil, out, nil
	})
}

// UserError is an error whose message is meant for the caller.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }
func (e *UserError) shown()        {}

func userErrorf(format string, args ...any) error { return &UserError{fmt.Sprintf(format, args...)} }

// limits are the minimum, maximum and default of integer inputs, by JSON name.
type limits map[string][3]float64

// schema is the input schema inferred from In, with the ranges and defaults of its integers.
func schema[In any](l limits) *jsonschema.Schema {
	s, err := jsonschema.For[In](nil)
	if err != nil {
		panic(err)
	}
	for name, v := range l {
		p := s.Properties[name]
		if p == nil {
			panic("schema: no property " + name)
		}
		p.Minimum, p.Maximum = new(v[0]), new(v[1])
		p.Default = json.RawMessage(fmt.Sprint(v[2]))
	}
	return s
}

// withEnum restricts a string property to values, the first being its default.
func withEnum(s *jsonschema.Schema, name string, values ...string) *jsonschema.Schema {
	p := s.Properties[name]
	for _, v := range values {
		p.Enum = append(p.Enum, v)
	}
	p.Default = json.RawMessage(`"` + values[0] + `"`)
	return s
}

// orDefault applies a default the schema already states, for callers that skip schema defaults.
func orDefault(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

// FindStopIn is find_stop's input.
type FindStopIn struct {
	Query string `json:"query" jsonschema:"Stop or station name, e.g. 'Deák', 'Keleti', 'Széll Kálmán tér'"`
	Limit int    `json:"limit,omitempty" jsonschema:"Most results to return"`
}

// FindStopOut is find_stop's result.
type FindStopOut struct {
	Count int          `json:"count"`
	Stops []futar.Stop `json:"stops"`
}

func (t *toolset) findStop(ctx context.Context, in FindStopIn) (FindStopOut, error) {
	if strings.TrimSpace(in.Query) == "" {
		return FindStopOut{}, userErrorf("query is empty.")
	}
	stops, err := t.client.SearchStops(ctx, in.Query, min(max(orDefault(in.Limit, 10), 1), 30))
	return FindStopOut{Count: len(stops), Stops: stops}, err
}

// NearbyStopsIn is nearby_stops' input.
type NearbyStopsIn struct {
	Location string `json:"location" jsonschema:"Position as 'lat,lon', e.g. '47.4979,19.0402'"`
	Radius   int    `json:"radius,omitempty" jsonschema:"Search radius in metres"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Most results to return"`
}

// NearbyStopsOut is nearby_stops' result.
type NearbyStopsOut struct {
	Count int          `json:"count"`
	Stops []futar.Stop `json:"stops"`
}

func (t *toolset) nearbyStops(ctx context.Context, in NearbyStopsIn) (NearbyStopsOut, error) {
	at, ok := futar.ParseCoord(in.Location)
	if !ok {
		return NearbyStopsOut{}, userErrorf("location must look like '47.4979,19.0402' (latitude,longitude).")
	}
	stops, err := t.client.StopsNear(ctx, at, min(max(orDefault(in.Radius, 300), 50), 1000),
		min(max(orDefault(in.Limit, 10), 1), 30))
	return NearbyStopsOut{Count: len(stops), Stops: stops}, err
}

// DeparturesIn is departures' input.
type DeparturesIn struct {
	Stop    string `json:"stop" jsonschema:"Stop name (e.g. 'Deák Ferenc tér', 'Budapest-Keleti') or a stop id from find_stop"`
	Start   string `json:"start,omitempty" jsonschema:"Budapest local time, ISO format such as '2026-11-09T07:30'. Default: now"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"How far ahead to look, in minutes"`
	Line    string `json:"line,omitempty" jsonschema:"Only this line, e.g. 'M2', '4', '105', 'S70'"`
	Limit   int    `json:"limit,omitempty" jsonschema:"Most departures to return"`
}

// DeparturesOut is departures' result.
type DeparturesOut struct {
	Stop       string            `json:"stop"`
	StopID     string            `json:"stop_id"`
	Count      int               `json:"count"`
	Delayed    int               `json:"delayed" jsonschema:"departures 3 or more minutes late"`
	Cancelled  int               `json:"cancelled"`
	Departures []futar.Departure `json:"departures"`
}

func (t *toolset) departures(ctx context.Context, in DeparturesIn) (DeparturesOut, error) {
	start, err := parseTime(in.Start, "start")
	if err != nil {
		return DeparturesOut{}, err
	}
	limit := min(max(orDefault(in.Limit, 20), 1), 100)
	stop, err := t.client.ResolveStop(ctx, in.Stop)
	if err != nil {
		return DeparturesOut{}, err
	}
	fetch := limit
	if in.Line != "" {
		fetch = 100 // filtered here, so ask for more
	}
	name, rows, err := t.client.Departures(ctx, stop.ID, start, min(max(orDefault(in.Minutes, 30), 1), 240), fetch)
	if err != nil {
		return DeparturesOut{}, err
	}
	if in.Line != "" {
		kept := rows[:0]
		for _, r := range rows {
			if strings.EqualFold(r.Line, in.Line) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	rows = rows[:min(limit, len(rows))]
	out := DeparturesOut{Stop: name, StopID: stop.ID, Count: len(rows), Departures: rows}
	if out.Stop == "" {
		out.Stop = stop.Name
	}
	for _, r := range rows {
		if r.DelayMin != nil && *r.DelayMin >= 3 {
			out.Delayed++
		}
		if r.Cancelled {
			out.Cancelled++
		}
	}
	return out, nil
}

// PlanTripIn is plan_trip's input.
type PlanTripIn struct {
	Origin      string `json:"origin" jsonschema:"Start: stop name or 'lat,lon'"`
	Destination string `json:"destination" jsonschema:"Destination: stop name or 'lat,lon'"`
	Time        string `json:"time,omitempty" jsonschema:"Budapest local time, ISO format such as '2026-11-09T07:30'. Default: now"`
	ArriveBy    bool   `json:"arrive_by,omitempty" jsonschema:"Treat time as the latest arrival instead of the departure"`
	MaxResults  int    `json:"max_results,omitempty" jsonschema:"Most itineraries to return"`
}

// PlanTripOut is plan_trip's result.
type PlanTripOut struct {
	From    string            `json:"from"`
	To      string            `json:"to"`
	Options []futar.Itinerary `json:"options"`
}

func (t *toolset) planTrip(ctx context.Context, in PlanTripIn) (PlanTripOut, error) {
	when, err := parseTime(in.Time, "time")
	if err != nil {
		return PlanTripOut{}, err
	}
	from, fromName, err := t.place(ctx, in.Origin)
	if err != nil {
		return PlanTripOut{}, err
	}
	to, toName, err := t.place(ctx, in.Destination)
	if err != nil {
		return PlanTripOut{}, err
	}
	options, err := t.client.PlanTrip(ctx, from, to, when, in.ArriveBy, min(max(orDefault(in.MaxResults, 3), 1), 5))
	return PlanTripOut{From: fromName, To: toName, Options: options}, err
}

func (t *toolset) place(ctx context.Context, text string) (futar.Coord, string, error) {
	if c, ok := futar.ParseCoord(text); ok {
		return c, text, nil
	}
	stop, err := t.client.ResolveStop(ctx, text)
	if err != nil {
		return futar.Coord{}, "", err
	}
	if stop.Lat == nil || stop.Lon == nil {
		return futar.Coord{}, "", userErrorf("'%s' has no coordinates. Use a stop name or 'lat,lon'.", text)
	}
	return futar.Coord{Lat: *stop.Lat, Lon: *stop.Lon}, stop.Name, nil
}

// TrainConnectionsIn is train_connections' input.
type TrainConnectionsIn struct {
	Origin         string `json:"origin" jsonschema:"Railway station or city, e.g. 'Miskolc', 'Debrecen', 'Budapest' (= Keleti, Nyugati, Déli, Kelenföld)"`
	Destination    string `json:"destination" jsonschema:"Railway station or city"`
	Date           string `json:"date,omitempty" jsonschema:"Day, ISO format such as '2026-11-09'. Default: today"`
	FromTime       string `json:"from_time,omitempty" jsonschema:"Only trains leaving at or after this time, 'HH:MM'"`
	IncludeDetours bool   `json:"include_detours,omitempty" jsonschema:"Also list direct trains taking more than 1.5x the fastest (the long way round)"`
}

// TrainConnectionsOut is train_connections' result.
type TrainConnectionsOut struct {
	Date          string             `json:"date"`
	From          []string           `json:"from"`
	To            []string           `json:"to"`
	Count         int                `json:"count"`
	FastestMin    *int               `json:"fastest_min"`
	HiddenDetours int                `json:"hidden_detours" jsonschema:"detours left out (include_detours shows them)"`
	Note          string             `json:"note"`
	Connections   []futar.Connection `json:"connections"`
}

var hhmm = regexp.MustCompile(`^([01]?\d|2[0-3]):[0-5]\d$`)

func (t *toolset) trainConnections(ctx context.Context, in TrainConnectionsIn) (TrainConnectionsOut, error) {
	if in.FromTime != "" && !hhmm.MatchString(in.FromTime) {
		return TrainConnectionsOut{}, userErrorf("from_time must look like '07:30', got '%s'", in.FromTime)
	}
	fromTime := in.FromTime
	if len(fromTime) == 4 { // "7:30"
		fromTime = "0" + fromTime
	}
	day := time.Now().In(futar.Budapest)
	if in.Date != "" {
		d, err := time.ParseInLocation(time.DateOnly, in.Date, futar.Budapest)
		if err != nil {
			return TrainConnectionsOut{}, userErrorf("date must look like '2026-11-09', got '%s'", in.Date)
		}
		day = d
	}
	from, err := t.client.RailStations(ctx, in.Origin)
	if err != nil {
		return TrainConnectionsOut{}, err
	}
	to, err := t.client.RailStations(ctx, in.Destination)
	if err != nil {
		return TrainConnectionsOut{}, err
	}
	rows, err := t.client.TrainConnections(ctx, from, to, day, fromTime)
	if err != nil {
		return TrainConnectionsOut{}, err
	}
	out := TrainConnectionsOut{
		Date: day.Format(time.DateOnly),
		Note: "Direct trains only. For journeys with a change, use plan_trip.",
	}
	for _, s := range from {
		out.From = append(out.From, s.Name)
	}
	for _, s := range to {
		out.To = append(out.To, s.Name)
	}
	kept := []futar.Connection{}
	for _, r := range rows {
		if out.FastestMin == nil || r.Minutes < *out.FastestMin {
			out.FastestMin = new(r.Minutes)
		}
		if r.Detour && !in.IncludeDetours {
			out.HiddenDetours++
			continue
		}
		kept = append(kept, r)
	}
	out.Connections, out.Count = kept, len(kept)
	return out, nil
}

// ServiceAlertsIn is service_alerts' input.
type ServiceAlertsIn struct {
	Line          string `json:"line,omitempty" jsonschema:"Only alerts for this line, e.g. 'M3' or '56'"`
	Language      string `json:"language,omitempty" jsonschema:"Alert language: en or hu"`
	IncludeFuture bool   `json:"include_future,omitempty" jsonschema:"Also include planned future disruptions"`
	Limit         int    `json:"limit,omitempty" jsonschema:"Most alerts to return"`
}

// ServiceAlertsOut is service_alerts' result.
type ServiceAlertsOut struct {
	Count  int           `json:"count"`
	Alerts []futar.Alert `json:"alerts"`
}

func (t *toolset) serviceAlerts(ctx context.Context, in ServiceAlertsIn) (ServiceAlertsOut, error) {
	lang := in.Language
	switch lang {
	case "":
		lang = "en"
	case "en", "hu":
	default:
		return ServiceAlertsOut{}, userErrorf("language must be 'en' or 'hu', got '%s'", in.Language)
	}
	alerts, err := t.client.Alerts(ctx, lang, in.Line, in.IncludeFuture)
	if err != nil {
		return ServiceAlertsOut{}, err
	}
	alerts = alerts[:min(min(max(orDefault(in.Limit, 30), 1), 100), len(alerts))]
	return ServiceAlertsOut{Count: len(alerts), Alerts: alerts}, nil
}

// parseTime reads an ISO time, in Budapest time unless it has an offset; zero when empty.
func parseTime(value, name string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.In(futar.Budapest), nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, futar.Budapest); err == nil {
			return t, nil
		}
	}
	return time.Time{}, userErrorf("%s must look like '2026-11-09T07:30', got '%s'", name, value)
}
