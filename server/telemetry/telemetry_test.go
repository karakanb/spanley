package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"testing"
	"time"
)

const appKey = "base64:c2VjcmV0LWFwcC1rZXk="

func stub(t *testing.T) (*Client, chan map[string]string) {
	got := make(chan map[string]string, 100)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || r.Header.Get("X-API-Token") != "key" {
			t.Errorf("bad request: %v %v, token %q", err, body, r.Header.Get("X-API-Token"))
		}
		got <- body["payload"]
	}))
	t.Cleanup(s.Close)
	c := NewClient(s.URL, "key", appKey)
	Use(c)
	t.Cleanup(func() { Use(nil) })
	return c, got
}

func receive(t *testing.T, got chan map[string]string) map[string]string {
	t.Helper()
	select {
	case e := <-got:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event arrived")
		return nil
	}
}

func TestEventsCarryOnlyNameServerAndOS(t *testing.T) {
	c, got := stub(t)
	if len(c.serverID) != 32 || c.serverID != NewClient("", "", appKey).serverID || c.serverID == NewClient("", "", "other").serverID {
		t.Fatalf("server ID %q is not a stable per-server hash", c.serverID)
	}
	if err := Alive(context.Background()); err != nil {
		t.Fatal(err)
	}
	Track("session.exported")
	for _, event := range []string{"server.alive", "server.session.exported"} {
		want := map[string]string{"event": event, "server_id": c.serverID, "os": runtime.GOOS}
		if e := receive(t, got); !reflect.DeepEqual(e, want) {
			t.Fatalf("sent %v, want %v", e, want)
		}
	}
}

func TestFrequentActionsAreReportedHourly(t *testing.T) {
	c, got := stub(t)
	for range 50 {
		TrackHourly("traces.ingested")
	}
	receive(t, got)
	c.last.Store("traces.ingested", time.Now().Add(-61*time.Minute))
	TrackHourly("traces.ingested")
	receive(t, got)
	select {
	case e := <-got:
		t.Fatalf("extra event %v", e)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestUnreachableEndpointNeverBlocksOrFails(t *testing.T) {
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer s.Close()
	defer close(release)
	Use(NewClient(s.URL, "key", appKey))
	defer Use(nil)

	start := time.Now()
	for range 1000 {
		Track("session.exported")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("tracking blocked for %s", took)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Alive(ctx); err != nil {
		t.Fatal(err)
	}
}
