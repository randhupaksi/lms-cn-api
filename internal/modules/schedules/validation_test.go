package schedules

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"lms-cn-api/internal/authz"
)

func TestPlanValidationAcceptsMondayAndBackToBackSlots(t *testing.T) {
	draft, err := validatePlanInput(SavePlanRequest{
		CourseID: uuid.NewString(), TeacherID: uuid.NewString(), EffectiveFrom: "2026-12-14",
		Slots: []SlotInput{
			{Weekday: 1, StartsAt: "07:00", EndsAt: "08:30"},
			{Weekday: 1, StartsAt: "08:30", EndsAt: "09:15"},
		},
	})
	if err != nil {
		t.Fatalf("valid adjacent Monday slots were rejected: %v", err)
	}
	if len(draft.Slots) != 2 || draft.Slots[0].StartsAt != "07:00" {
		t.Fatalf("unexpected validated slots: %#v", draft.Slots)
	}
}

func TestPlanValidationRejectsOverlappingSlotAndInvalidClock(t *testing.T) {
	base := SavePlanRequest{CourseID: uuid.NewString(), TeacherID: uuid.NewString(), EffectiveFrom: "2026-12-14"}
	base.Slots = []SlotInput{{Weekday: 1, StartsAt: "07:00", EndsAt: "08:30"}, {Weekday: 1, StartsAt: "08:29", EndsAt: "09:00"}}
	if _, err := validatePlanInput(base); err == nil {
		t.Fatal("overlapping slot was accepted")
	}
	base.Slots = []SlotInput{{Weekday: 1, StartsAt: "25:00", EndsAt: "26:00"}}
	if _, err := validatePlanInput(base); err == nil {
		t.Fatal("invalid clock value was accepted")
	}
}

func TestOneOffInputsValidateCancellationRescheduleAndSubstitute(t *testing.T) {
	slotID := uuid.NewString()
	for _, test := range []struct {
		name    string
		request SaveOverrideRequest
		valid   bool
	}{
		{name: "cancel", request: SaveOverrideRequest{SlotID: slotID, OriginalDate: "2026-12-14", OverrideType: "cancelled", Reason: "School activity"}, valid: true},
		{name: "move", request: SaveOverrideRequest{SlotID: slotID, OriginalDate: "2026-12-14", OverrideType: "rescheduled", ReplacementDate: "2026-12-15", ReplacementStartsAt: "09:00", ReplacementEndsAt: "10:30", Reason: "Teacher training"}, valid: true},
		{name: "substitute", request: SaveOverrideRequest{SlotID: slotID, OriginalDate: "2026-12-14", OverrideType: "substitute", SubstituteTeacherID: uuid.NewString(), Reason: "Teacher on leave"}, valid: true},
		{name: "backwards time", request: SaveOverrideRequest{SlotID: slotID, OriginalDate: "2026-12-14", OverrideType: "rescheduled", ReplacementDate: "2026-12-15", ReplacementStartsAt: "10:30", ReplacementEndsAt: "09:00", Reason: "Invalid time"}, valid: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateOverrideInput(test.request)
			if (err == nil) != test.valid {
				t.Fatalf("valid=%t, error=%v", test.valid, err)
			}
		})
	}
}

func TestDateAndTimeOverlapRules(t *testing.T) {
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, jakartaLocation())
	next := from.AddDate(0, 0, 1)
	if !rangesOverlap(from, nil, next, nil) {
		t.Fatal("open-ended date ranges should overlap")
	}
	if timesOverlap("07:00", "08:30", "08:30", "09:00") {
		t.Fatal("adjacent time ranges should not conflict")
	}
	if !timesOverlap("07:00", "08:30", "08:29", "09:00") {
		t.Fatal("overlapping time ranges should conflict")
	}
	if isoWeekday(from) != 1 {
		t.Fatalf("Monday should map to ISO weekday 1, got %d", isoWeekday(from))
	}
	tuesday := 2
	wednesday := next.AddDate(0, 0, 1)
	if rangesOverlapOnWeekday(from, &from, next, &next, 1) {
		t.Fatal("one-day ranges without a shared Monday occurrence should not conflict")
	}
	if !rangesOverlapOnWeekday(from, nil, next, nil, 1) {
		t.Fatal("open weekly ranges containing a shared Monday should overlap")
	}
	if rangesOverlapOnWeekday(from, &next, wednesday, &wednesday, tuesday) {
		t.Fatal("a Tuesday outside the first range should not conflict")
	}
}

func TestTeacherCannotManageScheduleAndStudentCannotReadTeacherSchedule(t *testing.T) {
	service := NewService(nil, nil)
	for _, role := range []string{"teacher", "student"} {
		actor := authz.Principal{UserID: uuid.NewString(), Role: role}
		if _, err := service.ListCourseOptions(t.Context(), actor); err == nil {
			t.Errorf("role %q unexpectedly read schedule manager course options", role)
		}
		if _, err := service.ListPlans(t.Context(), actor); err == nil {
			t.Errorf("role %q unexpectedly managed schedules", role)
		}
		if _, err := service.ListCourseTeachers(t.Context(), actor, uuid.NewString()); err == nil {
			t.Errorf("role %q unexpectedly read the manager's course teacher list", role)
		}
	}
	student := authz.Principal{UserID: uuid.NewString(), Role: "student"}
	if _, err := service.TeacherOccurrences(t.Context(), student, "2026-12-14", "2026-12-28"); err == nil {
		t.Error("student unexpectedly read a teacher schedule")
	}
}
