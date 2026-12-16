package daemon

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tracey-hq/tracey/client/internal/api"
	"github.com/tracey-hq/tracey/client/internal/collectors"
	"github.com/tracey-hq/tracey/client/internal/config"
)

// fakeServer dedupes by event key like the real one and can fail or pause on demand.
type fakeServer struct {
	mu       sync.Mutex
	keys     map[string]int
	requests int
	failOn   int // fail the n-th request (1-based) with a 500
	paused   bool
	gzipped  int
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	if f.paused {
		w.WriteHeader(http.StatusLocked)
		_, _ = w.Write([]byte(`{"status":"paused"}`))
		return
	}
	if f.requests == f.failOn {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	body := io.Reader(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		f.gzipped++
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		body = gz
	}
	var req api.IngestBatchRequest
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	resp := api.IngestBatchResponse{OK: true, SessionsUpserted: len(req.Sessions)}
	for _, s := range req.Sessions {
		for _, ev := range s.Events {
			k := s.ExternalSessionID + "/" + ev.EventKey
			if f.keys[k] > 0 {
				resp.EventsSkipped++
			} else {
				resp.EventsInserted++
			}
			f.keys[k]++
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func TestFailedUploadLosesNothingAndRetrySendsTheRest(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const files, perFile = 4, 300 // 1200 events → several 250-event batches
	pad := strings.Repeat("y", 200)
	for i := 0; i < files; i++ {
		var b strings.Builder
		for j := 0; j < perFile; j++ {
			fmt.Fprintf(&b, `{"type":"user","sessionId":"s%d","message":{"role":"user","content":"%d %s"}}`+"\n", i, j, pad)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i)), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	fs := &fakeServer{keys: map[string]int{}, failOn: 3}
	srv := httptest.NewServer(fs)
	defer srv.Close()

	statePath := filepath.Join(t.TempDir(), "state.json")
	st, _ := config.LoadState(statePath)
	r := New("test", "", statePath, &config.Config{ServerURL: srv.URL, WatchedAgents: []string{"claude_code"}}, st)
	r.Logger = log.New(io.Discard, "", 0)
	opts := collectors.Options{HomeDir: home}

	if _, err := r.SyncOnce(context.Background(), opts); err == nil {
		t.Fatal("expected the third upload to fail")
	}
	// Nothing past the acknowledged batches may be marked as sent, also after a restart.
	st2, err := config.LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	r.State = st2

	if _, err := r.SyncOnce(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(fs.keys) != files*perFile {
		t.Fatalf("server holds %d distinct events, want %d", len(fs.keys), files*perFile)
	}
	if fs.gzipped == 0 {
		t.Fatal("uploads were not gzipped")
	}

	// A further sync with nothing new sends nothing.
	before := fs.requests
	if _, err := r.SyncOnce(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if fs.requests != before {
		t.Fatalf("idle sync sent %d requests", fs.requests-before)
	}

	// Paused: new events stay unsent, cursors stay put, and they go out after unpausing.
	f, _ := os.OpenFile(filepath.Join(dir, "s0.jsonl"), os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"type":"user","sessionId":"s0","message":{"role":"user","content":"late"}}` + "\n")
	f.Close()
	fs.paused = true
	if _, err := r.SyncOnce(context.Background(), opts); !errors.Is(err, api.ErrPaused) || !r.Config.RemoteConfig.Paused {
		t.Fatalf("err=%v paused=%v, want ErrPaused", err, r.Config.RemoteConfig.Paused)
	}
	fs.paused = false
	if _, err := r.SyncOnce(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(fs.keys) != files*perFile+1 {
		t.Fatalf("event written while paused was lost: %d events", len(fs.keys))
	}
}

func TestBatchesRespectBudgets(t *testing.T) {
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gz, _ := gzip.NewReader(r.Body)
		var req api.IngestBatchRequest
		_ = json.NewDecoder(gz).Decode(&req)
		n := 0
		for _, s := range req.Sessions {
			n += len(s.Events)
		}
		sizes = append(sizes, n)
		_ = json.NewEncoder(w).Encode(api.IngestBatchResponse{OK: true, SessionsUpserted: len(req.Sessions), EventsInserted: n})
	}))
	defer srv.Close()
	st, _ := config.LoadState(filepath.Join(t.TempDir(), "state.json"))
	r := New("test", "", "", &config.Config{ServerURL: srv.URL}, st)
	r.Logger = log.New(io.Discard, "", 0)
	up := &uploader{r: r, ctx: context.Background()}

	evs := make([]api.IngestEvent, 600)
	for i := range evs {
		evs[i] = api.IngestEvent{EventKey: fmt.Sprint(i), RawPayload: json.RawMessage(`{}`)}
	}
	if err := up.add(collectors.Unit{Session: &api.IngestSession{ExternalSessionID: "a", Events: evs}, CursorKey: "k", Cursor: config.FileCursor{ByteOffset: 9}}); err != nil {
		t.Fatal(err)
	}
	if st.Get("k").ByteOffset != 0 {
		t.Fatal("cursor committed before its last events were uploaded")
	}
	if err := up.flush(); err != nil {
		t.Fatal(err)
	}
	if up.total.SessionsUpserted != 1 {
		t.Fatalf("expected one session across %d batches, got %d", len(sizes), up.total.SessionsUpserted)
	}
	if st.Get("k").ByteOffset != 9 {
		t.Fatal("cursor not committed after upload")
	}
	total := 0
	for _, n := range sizes {
		if n > maxBatchEvents {
			t.Fatalf("batch of %d events", n)
		}
		total += n
	}
	if total != 600 {
		t.Fatalf("uploaded %d events, want 600", total)
	}
}
