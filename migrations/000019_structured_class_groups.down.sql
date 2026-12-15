-- Canonical names remain in class_groups.name, so stored class IDs and all
-- foreign-key relationships survive a rollback of the structured metadata.
ALTER TABLE class_groups
    DROP FOREIGN KEY fk_class_groups_major,
    DROP CHECK chk_class_groups_number,
    DROP KEY idx_class_groups_major,
    DROP KEY uq_class_groups_year_structure,
    DROP COLUMN class_number,
    DROP COLUMN major_id;

DROP TABLE class_majors;
