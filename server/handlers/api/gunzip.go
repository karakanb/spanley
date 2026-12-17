package apihandler

import (
	"compress/gzip"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/models"
	"app/spanley"
)

// Defer JSON parsing to the typed streaming decoder after authentication and
// rate limiting. The router otherwise buffers JSON and builds a second tree.
func RawIngestBody(r *web.Request, next web.Next) *web.Response {
	r.Header.Set("Content-Type", "application/octet-stream")
	return next(r)
}

var errBatchLimit = errors.New("ingest budget exceeded")

func decodeIngest(r *web.Request, req *spanley.IngestBatchRequest, large bool) *web.Response {
	limit := int64(spanley.MaxIngestBodyBytes)
	sessions, events := 250, 250
	if large {
		limit = spanley.MaxLargeBodyBytes
		sessions, events = 1, 1
	}
	var body io.Reader = http.MaxBytesReader(nil, r.Body, limit)
	switch strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))) {
	case "gzip":
		gz, err := gzip.NewReader(body)
		if err != nil {
			return web.Abort(http.StatusBadRequest)
		}
		defer gz.Close()
		body = gz
	case "", "identity":
	default:
		return web.Abort(http.StatusUnsupportedMediaType)
	}
	bounded := &io.LimitedReader{R: body, N: limit + 1}
	// Limit element counts while reading, before growing either slice.
	type session spanley.IngestSessionInput
	type event spanley.IngestEventInput
	opts := json.WithUnmarshalers(json.JoinUnmarshalers(
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, v *spanley.IngestSessionInput) error {
			sessions--
			if sessions < 0 {
				return errBatchLimit
			}
			return json.UnmarshalDecode(d, (*session)(v))
		}),
		json.UnmarshalFromFunc(func(d *jsontext.Decoder, v *spanley.IngestEventInput) error {
			events--
			if events < 0 {
				return errBatchLimit
			}
			return json.UnmarshalDecode(d, (*event)(v))
		}),
	))
	err := json.UnmarshalRead(bounded, req, opts)
	var tooLarge *http.MaxBytesError
	if bounded.N == 0 || errors.Is(err, errBatchLimit) || errors.As(err, &tooLarge) {
		return web.Abort(http.StatusRequestEntityTooLarge)
	}
	if err != nil || len(req.Sessions) == 0 {
		return web.Abort(http.StatusBadRequest)
	}
	for _, s := range req.Sessions {
		if !models.IsValidAgentType(s.AgentType) || strings.TrimSpace(s.ExternalSessionID) == "" || strings.ContainsRune(s.ExternalSessionID, 0) || len(s.Events) == 0 {
			return web.Abort(http.StatusUnprocessableEntity)
		}
		keys := make(map[string]bool, len(s.Events))
		for _, e := range s.Events {
			key := strings.TrimSpace(e.EventKey)
			if key == "" || keys[key] || strings.ContainsRune(key, 0) {
				return web.Abort(http.StatusUnprocessableEntity)
			}
			keys[key] = true
		}
	}
	return nil
}
