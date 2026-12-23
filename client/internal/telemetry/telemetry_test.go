package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

const rawID = "11111111-2222-3333-4444-555555555555"

type endpointStub struct {
	*httptest.Server
	status int
	bodies []map[string]map[string]string
}

func stub(t *testing.T) *endpointStub {
	s := &endpointStub{status: http.StatusOK}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("X-API-Token") != "key" {
			t.Errorf("bad request: %v, token %q", err, r.Header.Get("X-API-Token"))
		}
		s.bodies = append(s.bodies, body)
		w.WriteHeader(s.status)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestPingHasOnlyTheOSAndAHashedMachineID(t *testing.T) {
	s := stub(t)
	newPinger(s.URL, "key", rawID, t.TempDir()).Tick(context.Background(), time.Now())

	want := []map[string]map[string]string{{"payload": {"event": "daemon.alive", "os": runtime.GOOS, "machine_id": anonymize(rawID)}}}
	if !reflect.DeepEqual(s.bodies, want) {
		t.Fatalf("sent %v, want %v", s.bodies, want)
	}
	if id := anonymize(rawID); len(id) != 32 || strings.Contains(rawID, id[:8]) || id != anonymize(strings.ToUpper(rawID)+"\n") {
		t.Fatalf("machine ID %q is not a stable hash", id)
	}
}

func TestPingsEveryThreeHoursAcrossRestarts(t *testing.T) {
	s, dir, start := stub(t), t.TempDir(), time.Now()
	p := newPinger(s.URL, "key", rawID, dir)
	for at := time.Duration(0); at < 6*time.Hour; at += 30 * time.Second {
		if at%time.Hour == 0 {
			p = newPinger(s.URL, "key", rawID, dir)
		}
		p.Tick(context.Background(), start.Add(at))
	}
	if len(s.bodies) != 2 {
		t.Fatalf("%d pings in 6 hours, want 2", len(s.bodies))
	}
}

func TestFailedPingIsRetriedLaterNotOnEveryTick(t *testing.T) {
	s, start := stub(t), time.Now()
	s.status = http.StatusInternalServerError
	p := newPinger(s.URL, "key", rawID, t.TempDir())
	for at := time.Duration(0); at < 10*time.Minute; at += 30 * time.Second {
		p.Tick(context.Background(), start.Add(at))
	}
	if len(s.bodies) != 1 {
		t.Fatalf("%d attempts in 10 minutes, want 1", len(s.bodies))
	}
	s.status = http.StatusOK
	p.Tick(context.Background(), start.Add(10*time.Minute))
	p.Tick(context.Background(), start.Add(20*time.Minute))
	if len(s.bodies) != 2 {
		t.Fatalf("%d attempts, want one successful retry", len(s.bodies))
	}
}

func TestUnwritableDataDirDoesNotCauseExtraPings(t *testing.T) {
	s, start := stub(t), time.Now()
	p := newPinger(s.URL, "key", rawID, filepath.Join(t.TempDir(), "missing"))
	for at := time.Duration(0); at < 3*time.Hour; at += time.Minute {
		p.Tick(context.Background(), start.Add(at))
	}
	if len(s.bodies) != 1 {
		t.Fatalf("%d pings in 3 hours, want 1", len(s.bodies))
	}
}

func TestDisabled(t *testing.T) {
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("SPANLEY_TELEMETRY", "")
	if p, err := New(t.TempDir()); p != nil || err != nil {
		t.Fatalf("source build: New() = %v, %v; want nothing", p, err)
	}
	(*Pinger)(nil).Tick(context.Background(), time.Now())

	Key = "key"
	t.Cleanup(func() { Key = "" })
	for _, tc := range []struct {
		dnt, setting string
		off          bool
	}{{"", "", false}, {"0", "true", false}, {"1", "", true}, {"true", "", true}, {"", "false", true}, {"", "0", true}, {"", "OFF", true}} {
		t.Setenv("DO_NOT_TRACK", tc.dnt)
		t.Setenv("SPANLEY_TELEMETRY", tc.setting)
		if optedOut() != tc.off {
			t.Errorf("DO_NOT_TRACK=%q SPANLEY_TELEMETRY=%q: opted out = %v, want %v", tc.dnt, tc.setting, !tc.off, tc.off)
		}
		if p, _ := New(t.TempDir()); tc.off && p != nil {
			t.Errorf("DO_NOT_TRACK=%q SPANLEY_TELEMETRY=%q: still sends", tc.dnt, tc.setting)
		}
	}
}
