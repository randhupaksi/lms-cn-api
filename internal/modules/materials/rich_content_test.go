package materials

import (
	"encoding/json"
	"strings"
	"testing"

	"lms-cn-api/pkg/recordid"
)

func TestValidateRichContentAcceptsStructuredLesson(t *testing.T) {
	raw := json.RawMessage(`{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Fotosintesis","marks":[{"type":"bold"}]}]},{"type":"paragraph","attrs":{"textAlign":"center"},"content":[{"type":"text","text":"Materi ringkas"}]},{"type":"materialImage","attrs":{"attachmentId":"12345678-1234-1234-1234-123456789abc","alt":"Diagram daun","caption":"Bagian daun"}}]}`)
	images, err := validateRichContent(raw)
	if err != nil {
		t.Fatalf("validateRichContent() error = %v", err)
	}
	expected, _ := recordid.FromUUID("12345678-1234-1234-1234-123456789abc")
	if len(images) != 1 || images[0] != expected {
		t.Fatalf("image references = %#v", images)
	}
	compacted, err := compactRichContentAttachmentIDs(raw)
	if err != nil || !strings.Contains(string(compacted), expected) {
		t.Fatalf("legacy image reference was not compacted: %s (%v)", compacted, err)
	}
}

func TestValidateRichContentRejectsUnsafeAndUnknownNodes(t *testing.T) {
	cases := []string{
		`{"type":"doc","content":[{"type":"rawHtml","attrs":{"html":"<script>alert(1)</script>"}}]}`,
		`{"type":"doc","content":[{"type":"text","text":"click","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}`,
		`{"type":"doc","content":[{"type":"materialImage","attrs":{"src":"data:image/png;base64,AA"}}]}`,
	}
	for _, input := range cases {
		if _, err := validateRichContent(json.RawMessage(input)); err == nil {
			t.Errorf("validateRichContent(%s) unexpectedly succeeded", input)
		}
	}
}

func TestValidateRichContentEnforcesPayloadLimit(t *testing.T) {
	large := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("x", maxRichContentBytes) + `"}]}]}`
	if _, err := validateRichContent(json.RawMessage(large)); err == nil {
		t.Fatal("oversized content was accepted")
	}
}
