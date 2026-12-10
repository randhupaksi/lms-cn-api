ALTER TABLE class_groups
    ADD COLUMN homeroom_teacher_id CHAR(36) NULL AFTER academic_year_id,
    ADD KEY idx_class_groups_homeroom_teacher_id (homeroom_teacher_id),
    ADD CONSTRAINT fk_class_groups_homeroom_teacher
        FOREIGN KEY (homeroom_teacher_id) REFERENCES users (id) ON DELETE RESTRICT;
