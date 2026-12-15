CREATE TABLE class_majors (
    id CHAR(36) NOT NULL,
    code VARCHAR(16) NOT NULL,
    name VARCHAR(120) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_class_majors_code (code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO class_majors (id, code, name, is_active) VALUES
    ('00000000-0000-4000-8000-000000000120', 'PPLG', 'Pengembangan Perangkat Lunak dan Gim', TRUE),
    ('00000000-0000-4000-8000-000000000121', 'TJKT', 'Teknik Jaringan Komputer dan Telekomunikasi', TRUE),
    ('00000000-0000-4000-8000-000000000122', 'DKV', 'Desain Komunikasi Visual', TRUE),
    ('00000000-0000-4000-8000-000000000123', 'PM', 'Pemasaran', TRUE),
    ('00000000-0000-4000-8000-000000000124', 'MPLB', 'Manajemen Perkantoran dan Layanan Bisnis', TRUE),
    ('00000000-0000-4000-8000-000000000125', 'PH', 'Perhotelan', TRUE);

ALTER TABLE class_groups
    ADD COLUMN major_id CHAR(36) NULL AFTER grade_level,
    ADD COLUMN class_number INT UNSIGNED NULL AFTER major_id,
    ADD KEY idx_class_groups_major (major_id),
    ADD UNIQUE KEY uq_class_groups_year_structure (academic_year_id, grade_level, major_id, class_number),
    ADD CONSTRAINT fk_class_groups_major FOREIGN KEY (major_id) REFERENCES class_majors (id) ON DELETE RESTRICT,
    ADD CONSTRAINT chk_class_groups_number CHECK (class_number IS NULL OR class_number > 0);

-- Only exact roman-grade + known major-code + positive integer labels are
-- normalized. Names that do not match this grammar retain their old label and
-- NULL structural fields for an administrator to resolve in the same record.
UPDATE class_groups AS cg
JOIN class_majors AS m
    ON m.code = SUBSTRING_INDEX(SUBSTRING_INDEX(TRIM(cg.name), ' ', 2), ' ', -1)
LEFT JOIN (
    SELECT academic_year_id, grade_level, TRIM(name) AS label
    FROM class_groups
    GROUP BY academic_year_id, grade_level, TRIM(name)
    HAVING COUNT(*) > 1
) AS duplicate_labels
    ON duplicate_labels.academic_year_id = cg.academic_year_id
    AND duplicate_labels.grade_level = cg.grade_level
    AND duplicate_labels.label = TRIM(cg.name)
SET cg.major_id = m.id,
    cg.class_number = CAST(SUBSTRING_INDEX(TRIM(cg.name), ' ', -1) AS UNSIGNED),
    cg.name = CONCAT(
        CASE cg.grade_level
            WHEN 1 THEN 'I' WHEN 2 THEN 'II' WHEN 3 THEN 'III' WHEN 4 THEN 'IV'
            WHEN 5 THEN 'V' WHEN 6 THEN 'VI' WHEN 7 THEN 'VII' WHEN 8 THEN 'VIII'
            WHEN 9 THEN 'IX' WHEN 10 THEN 'X' WHEN 11 THEN 'XI' WHEN 12 THEN 'XII'
        END,
        ' ', m.code, ' ', CAST(SUBSTRING_INDEX(TRIM(cg.name), ' ', -1) AS UNSIGNED)
    )
WHERE TRIM(cg.name) REGEXP '^(I|II|III|IV|V|VI|VII|VIII|IX|X|XI|XII) (PPLG|TJKT|DKV|PM|MPLB|PH) [1-9][0-9]*$'
  AND (
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'I' AND cg.grade_level = 1) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'II' AND cg.grade_level = 2) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'III' AND cg.grade_level = 3) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'IV' AND cg.grade_level = 4) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'V' AND cg.grade_level = 5) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'VI' AND cg.grade_level = 6) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'VII' AND cg.grade_level = 7) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'VIII' AND cg.grade_level = 8) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'IX' AND cg.grade_level = 9) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'X' AND cg.grade_level = 10) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'XI' AND cg.grade_level = 11) OR
      (SUBSTRING_INDEX(TRIM(cg.name), ' ', 1) = 'XII' AND cg.grade_level = 12)
  )
  AND duplicate_labels.academic_year_id IS NULL;
