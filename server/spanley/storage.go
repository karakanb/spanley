package spanley

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/storage"

	"app/models"
)

// TraceStore abstracts raw trace payload persistence across PostgreSQL JSONB and S3-compatible object storage.
type TraceStore struct {
	S3DiskName         string
	S3Configured       bool
	AllowLocalFallback bool
}

func NewTraceStore(s3DiskName string, s3Configured bool) *TraceStore {
	if s3DiskName == "" {
		s3DiskName = "s3"
	}
	return &TraceStore{
		S3DiskName:   s3DiskName,
		S3Configured: s3Configured, AllowLocalFallback: true,
	}
}

// LoadPayload transparently resolves an event's raw JSON whether stored in PostgreSQL or object storage.
func (s *TraceStore) LoadPayload(ctx context.Context, event *models.TraceEvent) (json.RawMessage, error) {
	if event.RawPayload != nil && len(event.RawPayload.V) > 0 {
		return event.RawPayload.V, nil
	}
	if event.StorageKey != nil && *event.StorageKey != "" {
		diskName := s.S3DiskName
		if !s.S3Configured {
			diskName = "local"
		}
		bytes, err := storage.Use(diskName).Get(ctx, *event.StorageKey)
		if err != nil {
			// Try fallback disk if storage configuration changed mid-flight.
			if diskName != "local" {
				if fallback, fbErr := storage.Use("local").Get(ctx, *event.StorageKey); fbErr == nil {
					return json.RawMessage(fallback), nil
				}
			}
			return nil, err
		}
		return json.RawMessage(bytes), nil
	}
	return nil, errors.New("event has neither a stored payload nor a storage key")
}

// QueueOrganizationOffload marks all inline PostgreSQL trace payloads for an organization
// in bounded chunks so background workers can offload them without long table locks.
func (s *TraceStore) QueueOrganizationOffload(ctx context.Context, orgID int64) (int64, error) {
	const chunkSize = 10000
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		res, err := db.Exec(ctx, `
			update trace_events
			set offload_pending = true
			where id in (
				select id from trace_events
				where organization_id = ?
				  and storage_driver = 'database'
				  and raw_payload is not null
				  and not offload_pending
				order by id
				limit ?
			)
		`, orgID, chunkSize)
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += n
		if n < chunkSize {
			if total > 0 {
				_, _ = db.Exec(ctx, "analyze trace_events")
			}
			return total, nil
		}
	}
}

// PendingOffloadCount reports how many trace events for an organization are queued for offload.
func (s *TraceStore) PendingOffloadCount(ctx context.Context, orgID int64) (int64, error) {
	row, err := db.SelectOne[struct{ Count int64 }](ctx,
		"select count(*)::bigint as count from trace_events where organization_id=? and offload_pending and raw_payload is not null",
		orgID,
	)
	if err != nil {
		return 0, err
	}
	return row.Count, nil
}

// MigrateOrganizationEventsToS3 handles one administrator-requested page synchronously.
func (s *TraceStore) MigrateOrganizationEventsToS3(ctx context.Context, org *models.Organization) (int, error) {
	return s.offload(ctx, org.ID, 500)
}

// DrainUploads processes durable work independently of request lifetimes.
// An organization ID of zero selects only rows explicitly staged by ingest.
func (s *TraceStore) DrainUploads(ctx context.Context) (int, error) {
	return s.offload(ctx, 0, 5000)
}

func (s *TraceStore) offload(ctx context.Context, orgID int64, limit int) (int, error) {
	var after int64
	moved := 0
	for moved < limit {
		where := "offload_pending"
		args := []any{after}
		if orgID != 0 {
			where = "organization_id=? and storage_driver='database' and raw_payload is not null"
			args = append(args, orgID)
		}
		args = append(args, min(128, limit-moved))
		ids, err := db.Select[struct{ ID, RawBytes int64 }](ctx, "select id,raw_bytes from trace_events where id>? and "+where+" order by id limit ?", args...)
		if err != nil || len(ids) == 0 {
			return moved, err
		}
		var bytes int64
		page := make([]int64, 0, len(ids))
		for _, row := range ids {
			if len(page) > 0 && bytes+row.RawBytes > 16<<20 {
				break
			}
			bytes += row.RawBytes
			after = row.ID
			page = append(page, row.ID)
		}
		rows, err := db.Select[upload](ctx, "select id,organization_id,trace_session_id,payload_digest,raw_payload::text as payload from trace_events where raw_payload is not null and id in ("+placeholders(len(page))+")", int64Args(page)...)
		if err != nil {
			return moved, err
		}
		if len(rows) == 0 {
			continue
		}
		n, err := s.uploadPage(ctx, rows, orgID == 0)
		if err != nil {
			return moved, err
		}
		moved += n
	}
	return moved, nil
}

type upload struct {
	ID, OrganizationID, TraceSessionID int64
	PayloadDigest, Payload, Key        string
}

// A failed or interrupted upload leaves the inline copy intact. Pre-register
// each new key for cleanup, cancelling cleanup only in the commit publishing it.
func (s *TraceStore) uploadPage(ctx context.Context, rows []upload, pendingOnly bool) (int, error) {
	disk := s.S3DiskName
	if !s.S3Configured {
		if !s.AllowLocalFallback {
			return 0, errors.New("S3 bucket is not configured, retaining inline payloads")
		}
		disk = "local"
	}
	batch, err := GenerateHex(16)
	if err != nil {
		return 0, err
	}
	values := make([]string, len(rows))
	args := make([]any, len(rows))
	sessions := make([]int64, len(rows))
	for i := range rows {
		row := &rows[i]
		row.Key = fmt.Sprintf("traces/org-%d/session-%d/%d-%s.json", row.OrganizationID, row.TraceSessionID, row.ID, batch)
		values[i] = "(?,now()+interval '1 hour')"
		args[i] = row.Key
		sessions[i] = row.TraceSessionID
	}
	if _, err := db.Exec(ctx, "insert into trace_object_cleanup(storage_key,retry_at) values "+strings.Join(values, ","), args...); err != nil {
		return 0, err
	}
	uploads, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	errs := make([]error, len(rows))
	for i := range rows {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			errs[i] = storage.Use(disk).Put(uploads, rows[i].Key, []byte(rows[i].Payload))
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return 0, fmt.Errorf("offload trace page: %w", err)
	}
	slices.Sort(sessions)
	sessions = slices.Compact(sessions)
	moved := 0
	err = db.Transaction(ctx, func(tx context.Context) error {
		if _, err := db.Exec(tx, "select id from trace_sessions where id in ("+placeholders(len(sessions))+") order by id for update", int64Args(sessions)...); err != nil {
			return err
		}
		// Publish the entire page in one query. Lock the staged cleanup keys first so
		// PostgreSQL never runs a correlated EXISTS (... FOR UPDATE) subplan per row.
		values := make([]string, len(rows))
		keyPlaceholders := make([]string, len(rows))
		args := make([]any, 0, 4*len(rows)+1)
		for i, row := range rows {
			keyPlaceholders[i] = "?"
			args = append(args, row.Key)
		}
		for i, row := range rows {
			values[i] = "(?::bigint,?::text,?::text)"
			args = append(args, row.ID, row.PayloadDigest, row.Key)
		}
		args = append(args, pendingOnly)
		res, err := db.Exec(tx, `with locked as (
     select storage_key from trace_object_cleanup
     where storage_key in (`+strings.Join(keyPlaceholders, ",")+`) and retry_at > now()
     for update
 ),
 published as (
     update trace_events e set storage_driver='s3', storage_key=v.key, raw_payload=null, offload_pending=false
     from (values `+strings.Join(values, ",")+`) as v(id,digest,key)
     join locked l on l.storage_key=v.key
     where e.id=v.id and e.payload_digest=v.digest and e.raw_payload is not null
       and (e.offload_pending or not ?::boolean)
     returning e.storage_key
 )
 delete from trace_object_cleanup c using published p where c.storage_key=p.storage_key`, args...)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		moved = int(count)
		if moved == 0 {
			return nil
		}
		return RebuildRollups(tx, sessions)
	})
	if err != nil {
		return 0, err
	}
	return moved, nil
}

// CleanObjects removes objects whose database references were dropped. The
// trigger also covers cascades and replacements of previously offloaded events.
func (s *TraceStore) CleanObjects(ctx context.Context, limit int) error {
	keys, err := db.Select[string](ctx, "select storage_key from trace_object_cleanup where retry_at<=now() order by retry_at limit ?", limit)
	if err != nil {
		return err
	}
	var failures []error
	for _, key := range keys {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if s.S3Configured {
			err = storage.Use(s.S3DiskName).Delete(ctx, key)
		} else if !s.AllowLocalFallback {
			return errors.New("S3 cleanup deferred until the bucket is configured")
		}
		if err == nil {
			err = storage.Use("local").Delete(ctx, key)
		}
		if err != nil {
			failures = append(failures, err)
			_, err = db.Exec(ctx, "update trace_object_cleanup set retry_at=now()+interval '5 minutes' where storage_key=?", key)
		} else {
			_, err = db.Exec(ctx, "delete from trace_object_cleanup where storage_key=?", key)
		}
		if err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

// ExpireSessions applies each workspace's inactivity window to whole sessions.
func ExpireSessions(ctx context.Context, now time.Time) (int64, error) {
	result, err := db.Exec(ctx, `with expired as (
 select s.id from trace_sessions s join organizations o on s.organization_id=o.id
 where o.retention_days>=7 and s.last_activity_at < ?::timestamp - make_interval(days=>o.retention_days)
 order by s.last_activity_at limit 100 for update of s skip locked
 ) delete from trace_sessions where id in (select id from expired)`, now.UTC())
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
