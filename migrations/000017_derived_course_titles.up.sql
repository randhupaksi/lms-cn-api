-- Keep the legacy Course label for rollback, then make the compatibility cache canonical.
CREATE TABLE IF NOT EXISTS course_name_backup_000017 (
    course_id CHAR(36) NOT NULL,
    legacy_name VARCHAR(160) NOT NULL,
    PRIMARY KEY (course_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO course_name_backup_000017 (course_id, legacy_name)
SELECT id, name FROM courses
ON DUPLICATE KEY UPDATE legacy_name = legacy_name;

ALTER TABLE courses MODIFY name VARCHAR(255) NOT NULL;

UPDATE courses c
JOIN subjects s ON s.id = c.subject_id
JOIN class_groups cg ON cg.id = c.class_group_id
SET c.name = CONCAT(s.name, ' · ', cg.name);