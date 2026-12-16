package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIngestReceiptMustCoverEveryEvent(t *testing.T) {
	for _, body := range []string{`{}`, `{"ok":false,"sessions_upserted":1,"events_inserted":2}`, `{"ok":true,"sessions_upserted":1,"events_inserted":1}`, `{"ok":true,"sessions_upserted":0,"events_inserted":2}`, `{"ok":true,"sessions_upserted":1,"events_inserted":3,"events_skipped":-1}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		_, err := NewClient(srv.URL, "").IngestBatch(context.Background(), IngestBatchRequest{Sessions: []IngestSession{{Events: make([]IngestEvent, 2)}}})
		srv.Close()
		if err == nil {
			t.Errorf("accepted incomplete receipt %s", body)
		}
	}
}

func TestOversizedEventUsesDedicatedRoute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ingest/large" || r.Header.Get("Content-Encoding") != "gzip" {
			t.Error("expected compressed large event upload")
		}
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"ok":true,"sessions_upserted":1,"events_skipped":1}`)
	}))
	defer srv.Close()
	raw, _ := json.Marshal(strings.Repeat(">", 3<<20))
	_, err := NewClient(srv.URL, "").IngestBatch(context.Background(), IngestBatchRequest{Sessions: []IngestSession{{Events: []IngestEvent{{RawPayload: raw}}}}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLoginRestrictsBrowserLinksToWebURLs(t *testing.T) {
	for _, link := range []string{"file:///tmp/trace", "custom:action", "https://user@example.invalid", "/relative", "https://example.invalid/device?code=ABC"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(DeviceAuthStartResponse{DeviceCode: "abc", UserCode: "ABC", ExpiresIn: 900, VerificationURIComplete: link})
		}))
		_, err := NewClient(srv.URL, "").StartDeviceAuth(context.Background(), DeviceAuthStartRequest{})
		srv.Close()
		if (err == nil) != strings.HasPrefix(link, "https://example.invalid/") {
			t.Errorf("unexpected login URL result for %q: %v", link, err)
		}
	}
}

func TestEnrollmentRejectsRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirected" {
			t.Error("followed enrollment redirect")
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL, "").Enroll(context.Background(), EnrollRequest{EnrollmentToken: "test"}); err == nil {
		t.Fatal("accepted redirect")
	}
}

func TestTransportRequiresHTTPSOutsideLoopback(t *testing.T) {
	for _, raw := range []string{"http://trace.example.org", "https://user@example.org", "http://localhost.example.org"} {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if safeURL(req.URL) {
			t.Errorf("accepted %s", raw)
		}
	}
}
