// Ported from hu-transit-mcp's tests/test_parse.py (https://github.com/kukshaus/hu-transit-mcp),
// Copyright (c) 2026 Sergej Kukshausen, MIT License; see NOTICE.

package futar

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"
)

const routes = `{
	"BKK_5200": {"id": "BKK_5200", "shortName": "M2", "type": "SUBWAY", "agencyId": "BKK_BKK"},
	"BKK_0090": {"id": "BKK_0090", "shortName": "9", "type": "BUS", "agencyId": "BKK_BKK"}
}`

func mustData(t *testing.T, s string) *data {
	t.Helper()
	var d data
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return &d
}

func at(h, m int) time.Time { return time.Date(2026, 11, 9, h, m, 0, 0, Budapest) }

func TestSearchPutsStationsFirstAndListsLines(t *testing.T) {
	d := mustData(t, `{
		"entry": {"stopIds": ["BKK_F00961", "BKK_CS011732", "BKK_MISSING"]},
		"references": {"routes": `+routes+`, "stops": {
			"BKK_F00961": {"name": "Deák Ferenc tér", "type": "SUBWAY", "locationType": 0,
				"lat": 47.49, "lon": 19.05, "routeIds": ["BKK_5200"]},
			"BKK_CS011732": {"name": "Deák Ferenc tér", "locationType": 1, "lat": 47.49,
				"lon": 19.05, "routeIds": ["BKK_5200", "BKK_0090"]}
		}}
	}`)
	stops := parseSearch(d)
	if len(stops) != 2 || stops[0].ID != "BKK_CS011732" || stops[1].ID != "BKK_F00961" {
		t.Fatalf("order: %+v", stops)
	}
	if stops[0].Kind != "station" || stops[1].Kind != "subway" {
		t.Errorf("kinds: %q %q", stops[0].Kind, stops[1].Kind)
	}
	if !reflect.DeepEqual(stops[0].Lines, []string{"9", "M2"}) {
		t.Errorf("lines: %v", stops[0].Lines)
	}
}

func TestDeparturesDelayCancelAndOrder(t *testing.T) {
	base := at(8, 0).Unix()
	d := mustData(t, fmt.Sprintf(`{
		"entry": {"stopTimes": [
			{"tripId": "t2", "stopId": "s", "departureTime": %[1]d, "stopHeadsign": "Örs vezér tere"},
			{"tripId": "t1", "stopId": "s", "departureTime": %[2]d, "predictedDepartureTime": %[3]d,
				"stopHeadsign": "Óbuda", "canceled": false},
			{"tripId": "t1", "stopId": "s", "departureTime": %[4]d, "canceled": true},
			{"tripId": "t1", "stopId": "s"}
		]},
		"references": {
			"trips": {"t1": {"routeId": "BKK_0090", "tripHeadsign": "Óbuda"}, "t2": {"routeId": "BKK_5200"}},
			"routes": `+routes+`,
			"stops": {"s": {"name": "Deák Ferenc tér"}},
			"agencies": {"BKK_BKK": {"name": "BKK"}}
		}
	}`, base+300, base, base+240, base+120))
	rows := parseDepartures(d, at(8, 0))
	var expected []string
	for _, r := range rows {
		expected = append(expected, r.Expected)
	}
	if !reflect.DeepEqual(expected, []string{"08:02", "08:04", "08:05"}) {
		t.Fatalf("expected times: %v", expected)
	}
	cancelled, bus, metro := rows[0], rows[1], rows[2]
	if !cancelled.Cancelled || cancelled.To != "Óbuda" {
		t.Errorf("cancelled: %+v", cancelled)
	}
	if bus.Line != "9" || bus.DelayMin == nil || *bus.DelayMin != 4 || !bus.Realtime || bus.InMin != 4 || bus.Operator != "BKK" {
		t.Errorf("bus: %+v", bus)
	}
	if metro.DelayMin != nil || metro.Realtime || metro.Type != "subway" || metro.Planned != "2026-11-09 08:05" {
		t.Errorf("metro: %+v", metro)
	}
}

func TestPlanMergesWalksAndNamesEnds(t *testing.T) {
	ms := at(8, 0).UnixMilli()
	const m = 60_000
	d := mustData(t, fmt.Sprintf(`{"entry": {"plan": {"itineraries": [{
		"startTime": %[1]d, "endTime": %[2]d, "duration": 1080, "transfers": 0, "walkDistance": 330,
		"legs": [
			{"mode": "WALK", "startTime": %[1]d, "endTime": %[3]d, "duration": 120000, "distance": 60,
				"from": {"name": "Origin"}, "to": {"name": "Deák (Sütő utca)"}},
			{"mode": "WALK", "startTime": %[3]d, "endTime": %[4]d, "duration": 120000, "distance": 40,
				"from": {"name": "Deák (Sütő utca)"}, "to": {"name": "Deák Ferenc tér"}},
			{"mode": "SUBWAY", "routeShortName": "M2", "headsign": "Örs vezér tere",
				"startTime": %[4]d, "endTime": %[5]d, "departureDelay": 120, "realTime": true,
				"from": {"name": "Deák Ferenc tér", "stopIndex": 4}, "to": {"name": "Örs vezér tere", "stopIndex": 10}},
			{"mode": "WALK", "startTime": %[5]d, "endTime": %[2]d,
				"from": {"name": "Örs vezér tere"}, "to": {"name": "Destination"}}
		]
	}]}}}`, ms, ms+18*m, ms+2*m, ms+4*m, ms+15*m))
	plans := parsePlan(d, 3)
	if len(plans) != 1 {
		t.Fatalf("plans: %+v", plans)
	}
	p := plans[0]
	if p.Depart != "08:00" || p.Arrive != "08:18" || p.Minutes != 18 || p.WalkM != 330 {
		t.Errorf("itinerary: %+v", p)
	}
	if len(p.Legs) != 3 {
		t.Fatalf("legs: %+v", p.Legs)
	}
	walk, metro, last := p.Legs[0], p.Legs[1], p.Legs[2]
	want := Leg{Mode: "walk", From: "start", To: "Deák Ferenc tér", Depart: "08:00", Arrive: "08:04",
		Minutes: new(4), Meters: new(100)} // upstream kept only the first walk's metres
	if !reflect.DeepEqual(walk, want) {
		t.Errorf("walk: %+v, want %+v", walk, want)
	}
	if metro.Line != "M2" || *metro.DelayMin != 2 || *metro.Stops != 6 || !*metro.Realtime {
		t.Errorf("metro: %+v", metro)
	}
	if last.To != "destination" || *last.Minutes != 3 { // minutes from the times without a duration
		t.Errorf("last walk: %+v", last)
	}
}

func TestAlertsActiveOnlyLineFilterAndHTML(t *testing.T) {
	d := mustData(t, `{
		"entry": {"alertIds": ["a", "b", "c"], "alertGroups": [
			{"id": "ACTIVE-ALERT", "alertIds": ["a", "b"]}, {"id": "FUTURE-ALERT", "alertIds": ["c"]}]},
		"references": {"routes": `+routes+`, "alerts": {
			"a": {"routeIds": ["BKK_5200"], "start": 1794122277,
				"header": {"translations": {"en": "M2 closed", "hu": "M2 zárva"}},
				"description": {"translations": {"en": "<ul><li>Use <strong>M2</strong> replacement &amp; walk</li></ul>"}}},
			"b": {"routeIds": ["BKK_0090"], "header": {"translations": {"en": "Bus 9 diverted"}}},
			"c": {"routeIds": ["BKK_5200"], "header": {"translations": {"en": "M2 works next week"}}}
		}}
	}`)
	got := parseAlerts(d, "en", "m2", false)
	if len(got) != 1 || got[0].Title != "M2 closed" {
		t.Fatalf("m2 alerts: %+v", got)
	}
	if got[0].Details != "- Use M2 replacement & walk" || got[0].From == "" || got[0].Until != "" {
		t.Errorf("details: %+v", got[0])
	}
	if hu := parseAlerts(d, "hu", "M2", false); hu[0].Title != "M2 zárva" {
		t.Errorf("hu: %+v", hu)
	}
	if n := len(parseAlerts(d, "en", "M2", true)); n != 2 {
		t.Errorf("with future: %d", n)
	}
	if n := len(parseAlerts(d, "en", "", false)); n != 2 {
		t.Errorf("all active: %d", n)
	}
	if got := parseAlerts(d, "en", "diverted", false); len(got) != 1 || got[0].Lines[0] != "9" {
		t.Errorf("header match: %+v", got)
	}
}

func TestParseCoord(t *testing.T) {
	if c, ok := ParseCoord("47.4979, 19.0544"); !ok || c != (Coord{47.4979, 19.0544}) {
		t.Errorf("coord: %v %v", c, ok)
	}
	if _, ok := ParseCoord("Deák Ferenc tér"); ok {
		t.Error("a name parsed as a coordinate")
	}
	if s := (Coord{47.5, 19.05}).String(); s != "47.5,19.05" {
		t.Errorf("String: %q", s)
	}
}

func row(trip string, t int64, station string, predicted int64) boardRow {
	return boardRow{trip: trip + "@20261109", time: t, predicted: predicted, line: "IC",
		headsign: "H", station: station}
}

func TestMatchConnectionsDirectOrderDelayAndDetour(t *testing.T) {
	base := at(8, 0).Unix()
	deps := []boardRow{
		row("fast", base+3600, "Miskolc-Tiszai", base+3600+300),
		row("loop", base, "Miskolc-Tiszai", 0),
		row("other", base, "Miskolc-Tiszai", 0), // never reaches the destination
	}
	arrs := []boardRow{
		row("fast", base+3600+132*60, "Budapest-Keleti", 0),
		row("loop", base+261*60, "Budapest-Nyugati", 0),
		row("fast", base-600, "Budapest-Keleti", 0), // an earlier pass: the wrong direction
	}
	got := matchConnections(deps, arrs)
	if len(got) != 2 {
		t.Fatalf("connections: %+v", got)
	}
	loop, fast := got[0], got[1]
	if fast.Depart != "09:00" || fast.Arrive != "11:12" || fast.Minutes != 132 || *fast.DelayMin != 5 {
		t.Errorf("fast: %+v", fast)
	}
	if fast.ToStation != "Budapest-Keleti" || fast.Detour {
		t.Errorf("fast: %+v", fast)
	}
	if loop.Depart != "08:00" || loop.Minutes != 261 || !loop.Detour || loop.DelayMin != nil {
		t.Errorf("loop: %+v", loop)
	}
}

func TestIsRailStop(t *testing.T) {
	cases := []struct {
		lines []string
		want  bool
	}{
		{[]string{"IC", "IR", "Sz"}, true},
		{[]string{"S10", "G44"}, true},
		{[]string{"92", "92A"}, false},
	}
	for _, c := range cases {
		if got := isRailStop(Stop{Lines: c.lines}); got != c.want {
			t.Errorf("%v: %v", c.lines, got)
		}
	}
}

func TestCacheExpiresAndBounds(t *testing.T) {
	now := at(8, 0)
	c := newTTLCache[string, int](time.Minute, 2)
	c.now = func() time.Time { return now }
	c.put("a", 1)
	if v, ok := c.get("a"); !ok || v != 1 {
		t.Fatal("fresh value missing")
	}
	now = now.Add(time.Minute)
	if _, ok := c.get("a"); ok {
		t.Error("expired value returned")
	}
	c.put("b", 2)
	c.put("c", 3) // full: drops the expired "a"
	if _, ok := c.get("b"); !ok {
		t.Error("live value dropped")
	}
	c.put("d", 4) // full of live values: starts over
	if _, ok := c.get("b"); ok {
		t.Error("cache grew past its size")
	}
}

func TestNearbyMergesPlatformsIntoStationsNearestFirst(t *testing.T) {
	d := mustData(t, `{
		"list": [
			{"id": "BKK_F1", "name": "Kálvin tér", "type": "TRAM", "lat": 47.4895, "lon": 19.0612,
				"routeIds": ["BKK_3470"], "parentStationId": "BKK_CS1"},
			{"id": "BKK_F2", "name": "Kálvin tér", "type": "TRAM", "lat": 47.4896, "lon": 19.0610,
				"routeIds": ["BKK_3490", "BKK_3470"], "parentStationId": "BKK_CS1"},
			{"id": "BKK_F4", "name": "Nowhere", "type": "BUS"},
			{"id": "BKK_F3", "name": "Astoria", "type": "BUS", "lat": 47.4940, "lon": 19.0600,
				"routeIds": ["BKK_0090"]}
		],
		"references": {
			"routes": {
				"BKK_3470": {"shortName": "47", "type": "TRAM"},
				"BKK_3490": {"shortName": "49", "type": "TRAM"},
				"BKK_0090": {"shortName": "9", "type": "BUS"}
			},
			"stops": {"BKK_CS1": {"name": "Kálvin tér", "locationType": 1, "lat": 47.4896, "lon": 19.0611}}
		}
	}`)
	stops := parseNearby(d, Coord{47.4970, 19.0500})
	ids := []string{}
	for _, s := range stops {
		ids = append(ids, s.ID)
	}
	if !reflect.DeepEqual(ids, []string{"BKK_F3", "BKK_CS1", "BKK_F4"}) {
		t.Fatalf("order: %v", ids)
	}
	station := stops[1]
	if station.Kind != "station" || station.Name != "Kálvin tér" || !reflect.DeepEqual(station.Lines, []string{"47", "49"}) {
		t.Errorf("station: %+v", station)
	}
	if stops[0].Distance == nil || station.Distance == nil || *stops[0].Distance >= *station.Distance {
		t.Errorf("distances: %v %v", stops[0].Distance, station.Distance)
	}
	if stops[0].Kind != "bus" || stops[2].Distance != nil {
		t.Errorf("stop without parent or position: %+v %+v", stops[0], stops[2])
	}
	if got := parseNearby(&data{}, Coord{47.5, 19}); len(got) != 0 {
		t.Errorf("empty response: %+v", got)
	}
}

func TestMetres(t *testing.T) {
	lat, lon := 47.009, 19.0
	if got := metres(Coord{47.0, 19.0}, &lat, &lon); got == nil || *got != 1001 {
		t.Errorf("0.009° of latitude: %v", got)
	}
	if got := metres(Coord{47.0, 19.0}, nil, &lon); got != nil {
		t.Errorf("no position: %v", *got)
	}
}
