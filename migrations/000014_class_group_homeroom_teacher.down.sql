ALTER TABLE class_groups
    DROP FOREIGN KEY fk_class_groups_homeroom_teacher,
    DROP KEY idx_class_groups_homeroom_teacher_id,
    DROP COLUMN homeroom_teacher_id;
