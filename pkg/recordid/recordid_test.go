package recordid

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCompactIDIsShortStableAndReversible(t *testing.T) {
	legacy := "00000000-0000-4000-8000-000000000363"
	compact, err := FromUUID(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(compact) != EncodedLength || strings.Contains(compact, "-") || compact != strings.ToLower(compact) {
		t.Fatalf("unexpected compact representation %q", compact)
	}
	got, err := Expand(compact)
	if err != nil {
		t.Fatal(err)
	}
	if got != legacy {
		t.Fatalf("round trip mismatch: got %q want %q", got, legacy)
	}
	if normalized, err := Normalize(legacy); err != nil || normalized != compact {
		t.Fatalf("legacy normalization = %q, %v; want %q", normalized, err, compact)
	}
	if normalized, err := Normalize(compact); err != nil || normalized != compact {
		t.Fatalf("compact normalization = %q, %v; want %q", normalized, err, compact)
	}
}

func TestCompactIDPreservesAllUUIDBits(t *testing.T) {
	seen := make(map[string]string)
	for range 2000 {
		legacy := uuid.NewString()
		compact, err := FromUUID(legacy)
		if err != nil {
			t.Fatal(err)
		}
		if previous, exists := seen[compact]; exists && previous != legacy {
			t.Fatalf("collision: %s and %s became %s", previous, legacy, compact)
		}
		seen[compact] = legacy
		got, err := Expand(compact)
		if err != nil || got != legacy {
			t.Fatalf("round trip for %s = %s, %v", legacy, got, err)
		}
	}
}

func TestNormalizeRejectsOpaqueValues(t *testing.T) {
	for _, value := range []string{"", "course-123", strings.Repeat("a", EncodedLength), "00000000-0000-4000-8000-00000000036Z"} {
		if _, err := Normalize(value); err == nil {
			t.Errorf("Normalize(%q) unexpectedly succeeded", value)
		}
	}
}
