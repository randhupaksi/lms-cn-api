ALTER TABLE subjects
    ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT TRUE AFTER name,
    ADD KEY idx_subjects_active (is_active);

CREATE TABLE course_schedule_plans (
    id CHAR(36) NOT NULL,
    course_id CHAR(36) NOT NULL,
    teacher_id CHAR(36) NOT NULL,
    effective_from DATE NOT NULL,
    effective_until DATE NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_schedule_plans_course_teacher (course_id, teacher_id, is_active),
    KEY idx_schedule_plans_effective (is_active, effective_from, effective_until),
    KEY idx_schedule_plans_teacher (teacher_id, is_active),
    CONSTRAINT fk_schedule_plans_course FOREIGN KEY (course_id) REFERENCES courses (id) ON DELETE RESTRICT,
    CONSTRAINT fk_schedule_plans_teacher FOREIGN KEY (teacher_id) REFERENCES users (id) ON DELETE RESTRICT,
    CONSTRAINT fk_schedule_plans_creator FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT chk_schedule_plan_dates CHECK (effective_until IS NULL OR effective_until >= effective_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE course_schedule_slots (
    id CHAR(36) NOT NULL,
    plan_id CHAR(36) NOT NULL,
    weekday TINYINT NOT NULL COMMENT 'ISO weekday: Monday=1 through Sunday=7',
    starts_at TIME NOT NULL,
    ends_at TIME NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_schedule_slots_plan_day (plan_id, weekday),
    CONSTRAINT fk_schedule_slots_plan FOREIGN KEY (plan_id) REFERENCES course_schedule_plans (id) ON DELETE RESTRICT,
    CONSTRAINT chk_schedule_slot_weekday CHECK (weekday BETWEEN 1 AND 7),
    CONSTRAINT chk_schedule_slot_time CHECK (ends_at > starts_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE school_holidays (
    id CHAR(36) NOT NULL,
    name VARCHAR(120) NOT NULL,
    starts_on DATE NOT NULL,
    ends_on DATE NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_school_holidays_active_dates (is_active, starts_on, ends_on),
    CONSTRAINT fk_school_holidays_creator FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT chk_school_holiday_dates CHECK (ends_on >= starts_on)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE course_schedule_overrides (
    id CHAR(36) NOT NULL,
    slot_id CHAR(36) NOT NULL,
    original_date DATE NOT NULL,
    override_type VARCHAR(20) NOT NULL,
    replacement_date DATE NULL,
    replacement_starts_at TIME NULL,
    replacement_ends_at TIME NULL,
    substitute_teacher_id CHAR(36) NULL,
    reason VARCHAR(500) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'active',
    created_by CHAR(36) NULL,
    updated_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_schedule_override_slot_date (slot_id, original_date),
    KEY idx_schedule_overrides_date (status, original_date, replacement_date),
    KEY idx_schedule_overrides_substitute (substitute_teacher_id, status, replacement_date),
    CONSTRAINT fk_schedule_overrides_slot FOREIGN KEY (slot_id) REFERENCES course_schedule_slots (id) ON DELETE RESTRICT,
    CONSTRAINT fk_schedule_overrides_substitute FOREIGN KEY (substitute_teacher_id) REFERENCES users (id) ON DELETE RESTRICT,
    CONSTRAINT fk_schedule_overrides_creator FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT fk_schedule_overrides_updater FOREIGN KEY (updated_by) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT chk_schedule_override_type CHECK (override_type IN ('cancelled', 'rescheduled', 'substitute')),
    CONSTRAINT chk_schedule_override_status CHECK (status IN ('active', 'cancelled')),
    CONSTRAINT chk_schedule_override_replacement CHECK (
        (override_type = 'cancelled' AND replacement_date IS NULL AND replacement_starts_at IS NULL AND replacement_ends_at IS NULL AND substitute_teacher_id IS NULL)
        OR (override_type = 'rescheduled' AND replacement_date IS NOT NULL AND replacement_starts_at IS NOT NULL AND replacement_ends_at IS NOT NULL AND replacement_ends_at > replacement_starts_at AND substitute_teacher_id IS NULL)
        OR (override_type = 'substitute' AND replacement_date IS NULL AND replacement_starts_at IS NULL AND replacement_ends_at IS NULL AND substitute_teacher_id IS NOT NULL)
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE course_schedule_override_events (
    id CHAR(36) NOT NULL,
    override_id CHAR(36) NOT NULL,
    actor_id CHAR(36) NULL,
    action VARCHAR(20) NOT NULL,
    before_state JSON NULL,
    after_state JSON NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_schedule_override_events_history (override_id, created_at),
    CONSTRAINT fk_schedule_override_events_override FOREIGN KEY (override_id) REFERENCES course_schedule_overrides (id) ON DELETE RESTRICT,
    CONSTRAINT fk_schedule_override_events_actor FOREIGN KEY (actor_id) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT chk_schedule_override_event_action CHECK (action IN ('created', 'updated', 'cancelled'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
