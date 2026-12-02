package futar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const secret = "secret-key-123"

// fakeAPI serves handler for every request and records the last query.
func fakeAPI(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*Client, *http.Request) {
	t.Helper()
	last := &http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*last = *r
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(secret, Options{BaseURL: srv.URL, RequestsPerSecond: 1000}), last
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestErrorsNeverLeakTheKey(t *testing.T) {
	c, _ := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"code": 400, "status": "MISSING_MODE", "text": "Mode missing for " + secret,
			"data": map[string]any{"entry": map[string]any{"requestParameters": map[string]any{"key": secret}}}})
	})
	_, err := c.SearchStops(context.Background(), "x", 5)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "MISSING_MODE") {
		t.Errorf("API error: %v", err)
	}

	// A transport failure: url.Error's message would carry the URL with the key.
	dead := New(secret, Options{BaseURL: "http://127.0.0.1:1", RequestsPerSecond: 1000})
	_, err = dead.SearchStops(context.Background(), "y", 5)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "Could not reach") {
		t.Errorf("transport error: %v", err)
	}
}

func TestStatusErrors(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusUnauthorized:    "refused the key (401)",
		http.StatusForbidden:       "refused the key (403)",
		http.StatusTooManyRequests: "rate limit",
		http.StatusBadGateway:      "HTTP 502 without JSON",
	} {
		c, _ := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		_, err := c.Alerts(context.Background(), "en", "", false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestDeparturesSendsStartAsTimeSeconds(t *testing.T) {
	c, last := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"code": 200, "data": map[string]any{"entry": map[string]any{"stopTimes": []any{}}}})
	})
	start := time.Date(2026, 11, 9, 5, 0, 0, 0, Budapest)
	if _, _, err := c.Departures(context.Background(), "BKK_X", start, 60, 10); err != nil {
		t.Fatal(err)
	}
	q := last.URL.Query()
	if q.Get("time") != strconv.FormatInt(start.Unix(), 10) || q.Has("startTime") {
		t.Errorf("query: %v", q)
	}
	if q.Get("key") != secret || q.Get("version") != "4" || q.Get("includeReferences") != "true" {
		t.Errorf("common parameters: %v", q)
	}
	if last.URL.Path != "/arrivals-and-departures-for-stop.json" {
		t.Errorf("path: %s", last.URL.Path)
	}
}

func TestSearchIsCachedAndResolveTakesIDs(t *testing.T) {
	var calls atomic.Int32
	c, _ := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeJSON(w, map[string]any{"code": 200, "data": map[string]any{
			"entry":      map[string]any{"stopIds": []string{"BKK_1", "BKK_2"}},
			"references": map[string]any{"stops": map[string]any{"BKK_1": map[string]any{"name": "Keleti"}, "BKK_2": map[string]any{"name": "Keleti pu."}}},
		}})
	})
	ctx := context.Background()
	if got, _ := c.SearchStops(ctx, "Keleti", 1); len(got) != 1 {
		t.Errorf("limit: %+v", got)
	}
	if got, _ := c.SearchStops(ctx, " keleti ", 10); len(got) != 2 {
		t.Errorf("cached search: %+v", got)
	}
	if s, err := c.ResolveStop(ctx, "BKK_F00961"); err != nil || s.ID != "BKK_F00961" {
		t.Errorf("id: %+v %v", s, err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("API calls: %d", n)
	}
}

func TestTrainConnectionsReadsBoardsConcurrently(t *testing.T) {
	day := time.Date(2026, 11, 9, 12, 0, 0, 0, Budapest)
	t0 := time.Date(2026, 11, 9, 9, 0, 0, 0, Budapest).Unix()
	var inFlight, peak, calls atomic.Int32
	c, _ := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		q := r.URL.Query()
		start, _ := strconv.ParseInt(q.Get("time"), 10, 64)
		var stopTimes []map[string]any
		// One train: leaves "A" at 09:00, reaches "B" at 11:30.
		if q.Get("stopId") == "A" && q.Get("onlyDepartures") == "true" && start <= t0 && t0 < start+4*3600 {
			stopTimes = append(stopTimes, map[string]any{"tripId": "ic1", "serviceDate": "20261109", "stopId": "A", "departureTime": t0})
		}
		if q.Get("stopId") == "B" && q.Get("onlyDepartures") == "false" && start <= t0+9000 && t0+9000 < start+4*3600 {
			stopTimes = append(stopTimes, map[string]any{"tripId": "ic1", "serviceDate": "20261109", "stopId": "B", "arrivalTime": t0 + 9000})
		}
		writeJSON(w, map[string]any{"code": 200, "data": map[string]any{
			"entry": map[string]any{"stopTimes": stopTimes},
			"references": map[string]any{
				"trips":  map[string]any{"ic1": map[string]any{"routeId": "r", "tripHeadsign": "Budapest-Keleti"}},
				"routes": map[string]any{"r": map[string]any{"shortName": "IC", "type": "RAIL"}},
				"stops":  map[string]any{"A": map[string]any{"name": "Miskolc-Tiszai"}, "B": map[string]any{"name": "Budapest-Keleti"}},
			},
		}})
	})
	got, err := c.TrainConnections(context.Background(), []Stop{{ID: "A", Name: "Miskolc-Tiszai"}},
		[]Stop{{ID: "B", Name: "Budapest-Keleti"}}, day, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Depart != "09:00" || got[0].Arrive != "11:30" || got[0].Minutes != 150 || got[0].Train != "IC" {
		t.Errorf("connections: %+v", got)
	}
	// A whole day: 6 departure windows and 9 arrival windows (to noon the next day).
	if n := calls.Load(); n != 15 {
		t.Errorf("board requests: %d", n)
	}
	if p := peak.Load(); p < 2 || p > boardConcurrency {
		t.Errorf("peak concurrency: %d", p)
	}

	if _, err := c.TrainConnections(context.Background(), nil, nil, day, "7:3x"); err == nil {
		t.Error("bad from_time accepted")
	}
}

func TestStopsNearSendsThePositionAndLimits(t *testing.T) {
	c, last := fakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"code": 200, "data": map[string]any{
			"list": []map[string]any{
				{"id": "BKK_1", "name": "A", "lat": 47.5, "lon": 19.05},
				{"id": "BKK_2", "name": "B", "lat": 47.51, "lon": 19.05},
			},
		}})
	})
	stops, err := c.StopsNear(context.Background(), Coord{47.5, 19.05}, 250, 1)
	if err != nil || len(stops) != 1 || stops[0].ID != "BKK_1" {
		t.Fatalf("stops: %+v %v", stops, err)
	}
	q := last.URL.Query()
	if !strings.HasSuffix(last.URL.Path, "/stops-for-location.json") || q.Get("lat") != "47.500000" ||
		q.Get("lon") != "19.050000" || q.Get("radius") != "250" {
		t.Errorf("request: %s", last.URL)
	}
}
