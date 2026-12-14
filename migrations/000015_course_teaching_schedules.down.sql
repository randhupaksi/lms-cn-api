DROP TABLE course_schedule_override_events;
DROP TABLE course_schedule_overrides;
DROP TABLE school_holidays;
DROP TABLE course_schedule_slots;
DROP TABLE course_schedule_plans;
ALTER TABLE subjects
    DROP KEY idx_subjects_active,
    DROP COLUMN is_active;
