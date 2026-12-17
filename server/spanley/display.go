package spanley

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"app/models"
)

// DisplayStringLimit caps each string inside a payload sent to the session page. Traces can run to hundreds of
// megabytes, mostly tool output; the page loads every event with previews and fetches a full payload on demand.
const DisplayStringLimit = 8 << 10

// ClipMarker starts the suffix appended to clipped strings, so the UI can recognise them and offer the full text.
const ClipMarker = "\n\n[spanley: clipped "

// claudeBookkeepingTypes mirrors the Claude transcript builder's dropped line types: they never carry
// conversation content, so their payloads are left out of the page and only fetched when inspected.
var claudeBookkeepingTypes = map[string]bool{
	"agent-name": true, "ai-title": true, "api-request": true, "api-request-blob": true, "api-request-route": true,
	"api-request-shape": true, "atis-latch": true, "cost-state": true, "custom-title": true, "data-flow-records": true,
	"derived-from": true, "file-history-snapshot": true, "last-prompt": true, "mode": true, "permission-mode": true,
	"queue-operation": true, "session-owner": true, "summary": true, "tool_use_summary": true, "tools-used": true,
}

// codexMirroredItems are item_completed event types that only duplicate response items the transcript already shows.
var codexTranscriptItems = map[string]bool{
	"UserMessage": true, "AgentMessage": true, "Reasoning": true, "ContextCompaction": true,
}

// DisplayPayload shapes a stored payload for the session page. omitted reports a bookkeeping payload that was
// left out entirely; clipped reports that at least one long string was shortened.
func DisplayPayload(agentType string, raw json.RawMessage) (payload json.RawMessage, omitted, clipped bool) {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return raw, false, false
	}
	if isBookkeeping(agentType, v) {
		return nil, true, false
	}
	v, clipped = clipStrings(v)
	if !clipped {
		return raw, false, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw, false, false
	}
	return out, false, true
}

func isBookkeeping(agentType string, v any) bool {
	obj, _ := v.(map[string]any)
	if obj == nil {
		return false
	}
	typ, _ := obj["type"].(string)
	switch agentType {
	case models.AgentClaudeCode, models.AgentClaudeCowork:
		if claudeBookkeepingTypes[typ] {
			return true
		}
		if typ == "attachment" {
			att, _ := obj["attachment"].(map[string]any)
			return att != nil && att["type"] == "hook_success"
		}
	case models.AgentCodex:
		if typ != "event_msg" {
			return false
		}
		pl, _ := obj["payload"].(map[string]any)
		if pl == nil || pl["type"] != "item_completed" {
			return false
		}
		item, _ := pl["item"].(map[string]any)
		itemType, _ := item["type"].(string)
		return item != nil && !codexTranscriptItems[itemType]
	}
	return false
}

func clipStrings(v any) (any, bool) {
	switch t := v.(type) {
	case string:
		if len(t) <= DisplayStringLimit {
			return t, false
		}
		cut := DisplayStringLimit
		for cut > 0 && !utf8.RuneStart(t[cut]) {
			cut--
		}
		return t[:cut] + fmt.Sprintf("%s%d of %d bytes]", ClipMarker, cut, len(t)), true
	case []any:
		changed := false
		for i := range t {
			var c bool
			t[i], c = clipStrings(t[i])
			changed = changed || c
		}
		return t, changed
	case map[string]any:
		changed := false
		for k := range t {
			var c bool
			t[k], c = clipStrings(t[k])
			changed = changed || c
		}
		return t, changed
	}
	return v, false
}
