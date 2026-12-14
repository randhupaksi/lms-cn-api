package database

import (
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
	"lms-cn-api/internal/modules/schedules"
)

var demoSchoolTimezone = time.FixedZone("Asia/Jakarta", 7*60*60)

func seedDemoSchedules(tx *gorm.DB, dataset *demoDataset, now time.Time) error {
	for index := range dataset.courses {
		course := &dataset.courses[index]
		if len(course.teachers) == 0 {
			continue
		}
		weekday, startsAt, endsAt := demoScheduleSlot(index)
		if weekday == 0 {
			return fmt.Errorf("no synthetic schedule slot is defined for Course %s", course.course.Name)
		}
		plan := schedules.SchedulePlan{
			ID: seedID(30000 + index), CourseID: course.course.ID,
			TeacherID: course.teachers[0].ID, EffectiveFrom: dataset.year.StartsOn,
			EffectiveUntil: &dataset.year.EndsOn, IsActive: true,
			CreatedBy: stringPointer(dataset.admin.ID),
		}
		if err := seedRecord(tx, &plan); err != nil {
			return fmt.Errorf("schedule plan for %s: %w", course.course.Name, err)
		}
		slot := schedules.ScheduleSlot{
			ID: seedID(30100 + index), PlanID: plan.ID,
			Weekday: weekday, StartsAt: startsAt, EndsAt: endsAt,
		}
		if err := seedRecord(tx, &slot); err != nil {
			return fmt.Errorf("schedule slot for %s: %w", course.course.Name, err)
		}
		course.schedulePlan = plan
		course.scheduleSlots = []schedules.ScheduleSlot{slot}
	}

	holidayWeekday := 1
	if len(dataset.courses) > 0 && len(dataset.courses[0].scheduleSlots) > 0 {
		holidayWeekday = dataset.courses[0].scheduleSlots[0].Weekday
	}
	firstHoliday := nextISOWeekday(now, holidayWeekday).AddDate(0, 0, 14)
	holiday := schedules.SchoolHoliday{
		ID: seedID(30200), Name: "Libur sekolah",
		StartsOn: firstHoliday, EndsOn: firstHoliday, IsActive: true,
		CreatedBy: stringPointer(dataset.admin.ID),
	}
	if err := seedRecord(tx, &holiday); err != nil {
		return fmt.Errorf("demo school holiday: %w", err)
	}

	if len(dataset.courses) < 3 || len(dataset.teachers) < 2 {
		return nil
	}
	plans := []struct {
		courseIndex int
		kind        string
		reason      string
	}{
		{courseIndex: 0, kind: "cancelled", reason: "Pertemuan ditiadakan sesuai agenda sekolah."},
		{courseIndex: 1, kind: "rescheduled", reason: "Waktu pertemuan disesuaikan dengan agenda sekolah."},
		{courseIndex: 2, kind: "substitute", reason: "Guru pengampu berhalangan hadir."},
	}
	for index, definition := range plans {
		course := dataset.courses[definition.courseIndex]
		if len(course.scheduleSlots) == 0 {
			continue
		}
		slot := course.scheduleSlots[0]
		originalDate := nextISOWeekday(now, slot.Weekday).AddDate(0, 0, 21)
		var replacementDate *time.Time
		var replacementStartsAt, replacementEndsAt, substitute *string
		switch definition.kind {
		case "rescheduled":
			newDate := originalDate.AddDate(0, 0, 1)
			start, end := "13:00:00", "14:30:00"
			replacementDate, replacementStartsAt, replacementEndsAt = &newDate, &start, &end
		case "substitute":
			teacherID := dataset.teachers[0].ID
			substitute = &teacherID
		}
		override := schedules.ScheduleOverride{
			ID: seedID(30300 + index), SlotID: slot.ID, OriginalDate: originalDate,
			OverrideType: definition.kind, ReplacementDate: replacementDate,
			ReplacementStartsAt: replacementStartsAt, ReplacementEndsAt: replacementEndsAt,
			SubstituteTeacherID: substitute, Reason: definition.reason, Status: "active",
			CreatedBy: stringPointer(dataset.admin.ID),
		}
		if err := seedRecord(tx, &override); err != nil {
			return fmt.Errorf("demo schedule override %s: %w", definition.kind, err)
		}
		afterState, err := json.Marshal(map[string]any{
			"id": override.ID, "slot_id": override.SlotID, "original_date": override.OriginalDate.Format(time.DateOnly),
			"override_type": override.OverrideType, "replacement_date": replacementDate,
			"replacement_starts_at": replacementStartsAt, "replacement_ends_at": replacementEndsAt,
			"substitute_teacher_id": substitute, "status": override.Status,
		})
		if err != nil {
			return fmt.Errorf("encode demo schedule history: %w", err)
		}
		event := schedules.ScheduleOverrideEvent{
			ID: seedID(30400 + index), OverrideID: override.ID,
			ActorID: stringPointer(dataset.admin.ID), Action: "created",
			AfterState: string(afterState),
		}
		if err := seedRecord(tx, &event); err != nil {
			return fmt.Errorf("demo schedule history event: %w", err)
		}
	}
	return nil
}

func demoScheduleSlot(index int) (weekday int, startsAt, endsAt string) {
	slots := []struct {
		weekday int
		start   string
		end     string
	}{
		{1, "07:00:00", "08:30:00"},
		{2, "07:00:00", "08:30:00"},
		{3, "07:00:00", "08:30:00"},
		{4, "07:00:00", "08:30:00"},
		{5, "07:00:00", "08:30:00"},
		{1, "08:30:00", "10:00:00"},
		{2, "08:30:00", "10:00:00"},
		{3, "08:30:00", "10:00:00"},
		{4, "08:30:00", "10:00:00"},
		{1, "10:00:00", "11:30:00"},
		{2, "10:00:00", "11:30:00"},
		{3, "10:00:00", "11:30:00"},
		{4, "10:00:00", "11:30:00"},
		{5, "10:00:00", "11:30:00"},
		{5, "08:30:00", "10:00:00"},
	}
	if index < 0 || index >= len(slots) {
		return 0, "", ""
	}
	slot := slots[index]
	return slot.weekday, slot.start, slot.end
}

func nextISOWeekday(from time.Time, weekday int) time.Time {
	local := from.In(demoSchoolTimezone)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, demoSchoolTimezone)
	current := int(local.Weekday())
	if current == 0 {
		current = 7
	}
	delta := (weekday - current + 7) % 7
	if delta == 0 {
		delta = 7
	}
	return day.AddDate(0, 0, delta)
}
