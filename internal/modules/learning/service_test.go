package learning

import (
	"testing"
	"time"
)

func TestValidateAnnouncementRequiresFutureScheduleAndKnownPriority(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	request := AnnouncementWriteRequest{CourseID: "course-id", Title: "Diskusi kelas", Body: "Siapkan catatan bacaan.", Priority: "normal"}
	if err := validateAnnouncement(request, now); err != nil {
		t.Fatalf("valid announcement rejected: %v", err)
	}
	past := now.Add(-time.Minute)
	request.ScheduledAt = &past
	if err := validateAnnouncement(request, now); err == nil {
		t.Fatal("past scheduled announcement must be rejected")
	}
	request.ScheduledAt = nil
	request.Priority = "urgent"
	if err := validateAnnouncement(request, now); err == nil {
		t.Fatal("unknown priority must be rejected")
	}
}
