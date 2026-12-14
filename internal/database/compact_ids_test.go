package database

import (
	"encoding/json"
	"testing"

	"lms-cn-api/pkg/recordid"
)

func TestRewriteJSONIDsChangesRecordReferencesOnly(t *testing.T) {
	legacyRecordID := "00000000-0000-4000-8000-000000000363"
	legacySessionID := "00000000-0000-4000-8000-000000000999"
	compact, err := recordid.FromUUID(legacyRecordID)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"attempt_id":"` + legacyRecordID + `","session_id":"` + legacySessionID + `","participant_ids":["` + legacyRecordID + `"],"note":"` + legacyRecordID + `"}`)
	rewritten, changed, err := rewriteJSONIDs(raw, map[string]string{legacyRecordID: compact})
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("record references were not updated")
	}
	var result map[string]any
	if err := json.Unmarshal(rewritten, &result); err != nil {
		t.Fatal(err)
	}
	if result["attempt_id"] != compact || result["session_id"] != legacySessionID || result["note"] != legacyRecordID {
		t.Fatalf("unexpected JSON rewrite: %s", rewritten)
	}
	participants, ok := result["participant_ids"].([]any)
	if !ok || len(participants) != 1 || participants[0] != compact {
		t.Fatalf("record ID array was not rewritten: %s", rewritten)
	}
}
