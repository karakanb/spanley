package spanley

// EventRef lets readers plan the page without loading potentially large JSONB columns.
type EventRef struct {
	ID       int64
	RawBytes int64
}

// A single oversized event gets its own page so every read makes progress.
const EventPageBytes = 8 << 20
