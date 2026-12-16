package collectors

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

// usageKey identifies one model response by its token counts, which Antigravity records identically in the
// transcript and in the conversation database.
type usageKey struct{ input, output, cacheRead int64 }

// antigravityModels returns the model behind each response of a conversation. Transcripts often leave the model
// out, but the conversation database (<root>/conversations/<id>.db) keeps a generation record for every response.
func antigravityModels(ctx context.Context, transcriptPath string) map[usageKey][]string {
	// <root>/brain/<id>/.system_generated/logs/transcript.jsonl
	convDir := filepath.Dir(filepath.Dir(filepath.Dir(transcriptPath)))
	root := filepath.Dir(filepath.Dir(convDir))
	dbPath := filepath.Join(root, "conversations", filepath.Base(convDir)+".db")
	if _, err := os.Stat(dbPath); err != nil {
		return nil
	}

	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", dbPath))
	if err != nil {
		return nil
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT data FROM gen_metadata ORDER BY idx`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	models := map[usageKey][]string{}
	for rows.Next() {
		var data []byte
		if rows.Scan(&data) != nil {
			continue
		}
		if key, model, ok := parseGeneration(data); ok {
			models[key] = append(models[key], model)
		}
	}
	return models
}

// parseGeneration reads a generation record (protobuf): field 1 holds the generation, whose field 4 is its usage
// (2 input, 3 output including thinking, 5 cache read) and field 19 the model id.
func parseGeneration(data []byte) (usageKey, string, bool) {
	gen, ok := protoBytes(data, 1)
	if !ok {
		return usageKey{}, "", false
	}
	model, _ := protoBytes(gen, 19)
	usage, _ := protoBytes(gen, 4)
	key := usageKey{protoVarint(usage, 2), protoVarint(usage, 3), protoVarint(usage, 5)}
	return key, string(model), len(model) > 0 && key != usageKey{}
}

// protoField walks a protobuf message and calls fn for each top-level field until fn returns false.
func protoField(b []byte, fn func(num int, wire int, varint uint64, bytes []byte) bool) {
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 {
			return
		}
		b = b[n:]
		num, wire := int(tag>>3), int(tag&7)
		var v uint64
		var payload []byte
		switch wire {
		case 0:
			v, n = binary.Uvarint(b)
			if n <= 0 {
				return
			}
			b = b[n:]
		case 1:
			if len(b) < 8 {
				return
			}
			b = b[8:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || uint64(len(b)-n) < l {
				return
			}
			payload, b = b[n:n+int(l)], b[n+int(l):]
		case 5:
			if len(b) < 4 {
				return
			}
			b = b[4:]
		default:
			return
		}
		if !fn(num, wire, v, payload) {
			return
		}
	}
}

func protoBytes(b []byte, field int) ([]byte, bool) {
	var out []byte
	found := false
	protoField(b, func(num, wire int, _ uint64, payload []byte) bool {
		if num == field && wire == 2 {
			out, found = payload, true
			return false
		}
		return true
	})
	return out, found
}

func protoVarint(b []byte, field int) int64 {
	var out int64
	protoField(b, func(num, wire int, v uint64, _ []byte) bool {
		if num == field && wire == 0 {
			out = int64(v)
			return false
		}
		return true
	})
	return out
}
