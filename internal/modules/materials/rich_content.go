package materials

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"lms-cn-api/pkg/recordid"
)

const maxRichContentBytes = 100 << 10

// validateRichContent accepts only the small Tiptap document vocabulary used by
// the LMS editor. In particular, callers cannot persist arbitrary HTML or
// data/javascript URLs. Image nodes refer to already-authorized material
// attachments by ID; the service verifies those IDs against the material.
func validateRichContent(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || len(raw) > maxRichContentBytes {
		return nil, errors.New("konten materi tidak valid atau terlalu besar")
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil || document["type"] != "doc" {
		return nil, errors.New("format konten materi tidak valid")
	}
	state := richContentState{images: map[string]struct{}{}}
	if err := state.node(document, 0); err != nil {
		return nil, err
	}
	if state.nodes > 1500 || state.textBytes > 50000 {
		return nil, errors.New("konten materi melewati batas ukuran")
	}
	images := make([]string, 0, len(state.images))
	for id := range state.images {
		images = append(images, id)
	}
	return images, nil
}

type richContentState struct {
	nodes     int
	textBytes int
	images    map[string]struct{}
}

func (s *richContentState) node(node map[string]any, depth int) error {
	if depth > 16 {
		return errors.New("struktur konten materi terlalu dalam")
	}
	s.nodes++
	if s.nodes > 1500 {
		return errors.New("konten materi memiliki terlalu banyak elemen")
	}
	typeName, ok := node["type"].(string)
	if !ok {
		return errors.New("elemen konten materi tidak valid")
	}
	allowedNodes := map[string]bool{
		"doc": true, "paragraph": true, "heading": true, "text": true,
		"bulletList": true, "orderedList": true, "listItem": true,
		"blockquote": true, "horizontalRule": true, "materialImage": true,
	}
	if !allowedNodes[typeName] {
		return errors.New("jenis elemen konten materi tidak didukung")
	}
	for key := range node {
		if key != "type" && key != "attrs" && key != "content" && key != "text" && key != "marks" {
			return errors.New("struktur elemen konten materi tidak didukung")
		}
	}
	attrs, _ := node["attrs"].(map[string]any)
	if err := validateNodeAttrs(typeName, attrs, s); err != nil {
		return err
	}
	if typeName == "text" {
		text, ok := node["text"].(string)
		if !ok || strings.TrimSpace(text) == "" {
			return errors.New("teks materi tidak valid")
		}
		s.textBytes += len(text)
		if err := validateMarks(node["marks"]); err != nil {
			return err
		}
	} else if _, ok := node["text"]; ok {
		return errors.New("teks hanya dapat disimpan pada paragraf")
	}
	if rawChildren, exists := node["content"]; exists {
		children, ok := rawChildren.([]any)
		if !ok {
			return errors.New("struktur paragraf materi tidak valid")
		}
		for _, rawChild := range children {
			child, ok := rawChild.(map[string]any)
			if !ok {
				return errors.New("struktur paragraf materi tidak valid")
			}
			if err := s.node(child, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateNodeAttrs(typeName string, attrs map[string]any, state *richContentState) error {
	if len(attrs) == 0 {
		if typeName == "materialImage" {
			return errors.New("gambar materi harus menggunakan lampiran yang diunggah")
		}
		return nil
	}
	allowed := map[string]map[string]bool{
		"paragraph":     {"textAlign": true},
		"heading":       {"level": true, "textAlign": true},
		"orderedList":   {"start": true},
		"materialImage": {"attachmentId": true, "alt": true, "caption": true},
	}
	for key, value := range attrs {
		if !allowed[typeName][key] {
			return errors.New("atribut elemen konten materi tidak didukung")
		}
		switch key {
		case "textAlign":
			if value == nil {
				continue
			}
			alignment, ok := value.(string)
			if !ok || (alignment != "left" && alignment != "center" && alignment != "right" && alignment != "justify") {
				return errors.New("perataan teks materi tidak valid")
			}
		case "level":
			level, ok := value.(float64)
			if !ok || level < 1 || level > 3 || level != float64(int(level)) {
				return errors.New("tingkat judul materi tidak valid")
			}
		case "start":
			start, ok := value.(float64)
			if !ok || start < 1 || start > 10000 || start != float64(int(start)) {
				return errors.New("urutan daftar materi tidak valid")
			}
		case "attachmentId":
			id, ok := value.(string)
			if !ok {
				return errors.New("lampiran gambar materi tidak valid")
			}
			compact, err := recordid.Normalize(id)
			if err != nil {
				return errors.New("lampiran gambar materi tidak valid")
			}
			state.images[compact] = struct{}{}
		case "alt", "caption":
			text, ok := value.(string)
			if !ok || len(text) > 500 {
				return errors.New("keterangan gambar materi tidak valid")
			}
		}
	}
	if typeName == "materialImage" {
		if _, exists := attrs["attachmentId"]; !exists {
			return errors.New("gambar materi harus menggunakan lampiran yang diunggah")
		}
	}
	return nil
}

func compactRichContentAttachmentIDs(raw json.RawMessage) (json.RawMessage, error) {
	var document any
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, err
	}
	if err := normalizeAttachmentIDs(document); err != nil {
		return nil, err
	}
	return json.Marshal(document)
}

func normalizeAttachmentIDs(value any) error {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if key == "attachmentId" {
				id, ok := child.(string)
				if !ok {
					return errors.New("lampiran gambar materi tidak valid")
				}
				compact, err := recordid.Normalize(id)
				if err != nil {
					return err
				}
				item[key] = compact
				continue
			}
			if err := normalizeAttachmentIDs(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range item {
			if err := normalizeAttachmentIDs(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateMarks(raw any) error {
	if raw == nil {
		return nil
	}
	marks, ok := raw.([]any)
	if !ok || len(marks) > 5 {
		return errors.New("format pemformatan teks tidak valid")
	}
	for _, rawMark := range marks {
		mark, ok := rawMark.(map[string]any)
		if !ok {
			return errors.New("format pemformatan teks tidak valid")
		}
		name, ok := mark["type"].(string)
		if !ok || (name != "bold" && name != "italic" && name != "strike" && name != "underline" && name != "link") {
			return errors.New("jenis pemformatan teks tidak didukung")
		}
		for key := range mark {
			if key != "type" && key != "attrs" {
				return errors.New("struktur pemformatan teks tidak didukung")
			}
		}
		if name != "link" {
			if _, exists := mark["attrs"]; exists {
				return errors.New("atribut pemformatan teks tidak didukung")
			}
			continue
		}
		attrs, ok := mark["attrs"].(map[string]any)
		if !ok || len(attrs) == 0 {
			return errors.New("tautan materi tidak valid")
		}
		for key := range attrs {
			if key != "href" && key != "target" && key != "rel" && key != "class" {
				return errors.New("atribut tautan materi tidak didukung")
			}
		}
		href, ok := attrs["href"].(string)
		if !ok || len(href) > 2048 || strings.HasPrefix(href, "//") {
			return errors.New("tautan materi tidak valid")
		}
		parsed, err := url.Parse(href)
		if err != nil || (parsed.Scheme != "" && parsed.Scheme != "https" && parsed.Scheme != "http" && parsed.Scheme != "mailto") || parsed.User != nil {
			return errors.New("tautan materi hanya mendukung HTTP, HTTPS, atau email")
		}
	}
	return nil
}
