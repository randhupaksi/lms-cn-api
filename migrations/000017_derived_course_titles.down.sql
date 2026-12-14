-- Restore the original labels while retaining the widened column for compatibility.
UPDATE courses c
JOIN course_name_backup_000017 b ON b.course_id = c.id
SET c.name = b.legacy_name;

DROP TABLE course_name_backup_000017;