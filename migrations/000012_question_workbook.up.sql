ALTER TABLE questions
    ADD COLUMN explanation TEXT NULL AFTER stem;

ALTER TABLE exam_questions
    ADD COLUMN explanation TEXT NULL AFTER stem;

CREATE TABLE question_import_batches (
    id CHAR(36) NOT NULL,
    course_id CHAR(36) NOT NULL,
    actor_id CHAR(36) NOT NULL,
    idempotency_key VARCHAR(120) NOT NULL,
    content_sha256 CHAR(64) NOT NULL,
    question_count SMALLINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_question_import_actor_key (course_id, actor_id, idempotency_key),
    KEY idx_question_import_batches_created (created_at),
    CONSTRAINT fk_question_import_batches_course FOREIGN KEY (course_id) REFERENCES courses (id) ON DELETE CASCADE,
    CONSTRAINT fk_question_import_batches_actor FOREIGN KEY (actor_id) REFERENCES users (id),
    CONSTRAINT chk_question_import_batches_count CHECK (question_count BETWEEN 1 AND 500)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
