ALTER TABLE course_materials
    ADD COLUMN content_json JSON NULL AFTER content,
    ADD COLUMN estimated_minutes SMALLINT UNSIGNED NOT NULL DEFAULT 5 AFTER position;

ALTER TABLE assignments
    ADD COLUMN rubric_json JSON NULL AFTER max_score;

ALTER TABLE assignment_submissions
    ADD COLUMN rubric_scores_json JSON NULL AFTER feedback;

CREATE TABLE practice_quizzes (
    id CHAR(36) NOT NULL,
    course_id CHAR(36) NOT NULL,
    material_id CHAR(36) NULL,
    author_id CHAR(36) NOT NULL,
    title VARCHAR(180) NOT NULL,
    instructions TEXT NULL,
    position SMALLINT UNSIGNED NOT NULL DEFAULT 1,
    max_attempts SMALLINT UNSIGNED NOT NULL DEFAULT 3,
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    published_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_practice_quizzes_id_course (id, course_id),
    KEY idx_practice_quizzes_course_status_position (course_id, status, position),
    CONSTRAINT fk_practice_quizzes_course FOREIGN KEY (course_id) REFERENCES courses (id) ON DELETE CASCADE,
    CONSTRAINT fk_practice_quizzes_material FOREIGN KEY (material_id) REFERENCES course_materials (id) ON DELETE SET NULL,
    CONSTRAINT fk_practice_quizzes_author FOREIGN KEY (author_id) REFERENCES users (id),
    CONSTRAINT chk_practice_quiz_status CHECK (status IN ('draft', 'published', 'archived')),
    CONSTRAINT chk_practice_quiz_attempts CHECK (max_attempts BETWEEN 1 AND 99)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE practice_quiz_questions (
    id CHAR(36) NOT NULL,
    quiz_id CHAR(36) NOT NULL,
    course_id CHAR(36) NOT NULL,
    prompt TEXT NOT NULL,
    explanation TEXT NULL,
    points DECIMAL(8,2) NOT NULL DEFAULT 1.00,
    position SMALLINT UNSIGNED NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_practice_questions_id_course (id, course_id),
    UNIQUE KEY uq_practice_questions_quiz_position (quiz_id, position),
    CONSTRAINT fk_practice_questions_quiz FOREIGN KEY (quiz_id, course_id) REFERENCES practice_quizzes (id, course_id) ON DELETE CASCADE,
    CONSTRAINT chk_practice_question_points CHECK (points > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE practice_quiz_options (
    id CHAR(36) NOT NULL,
    question_id CHAR(36) NOT NULL,
    content TEXT NOT NULL,
    is_correct BOOLEAN NOT NULL DEFAULT FALSE,
    position SMALLINT UNSIGNED NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_practice_options_id_question (id, question_id),
    UNIQUE KEY uq_practice_options_question_position (question_id, position),
    CONSTRAINT fk_practice_options_question FOREIGN KEY (question_id) REFERENCES practice_quiz_questions (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE practice_quiz_attempts (
    id CHAR(36) NOT NULL,
    quiz_id CHAR(36) NOT NULL,
    course_id CHAR(36) NOT NULL,
    student_id CHAR(36) NOT NULL,
    attempt_number SMALLINT UNSIGNED NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'in_progress',
    score DECIMAL(10,2) NULL,
    max_score DECIMAL(10,2) NOT NULL,
    started_at DATETIME(6) NOT NULL,
    submitted_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_practice_attempt_number (quiz_id, student_id, attempt_number),
    UNIQUE KEY uq_practice_attempt_id_course (id, course_id),
    KEY idx_practice_attempt_student (student_id, quiz_id, created_at),
    CONSTRAINT fk_practice_attempt_quiz FOREIGN KEY (quiz_id, course_id) REFERENCES practice_quizzes (id, course_id) ON DELETE CASCADE,
    CONSTRAINT fk_practice_attempt_student FOREIGN KEY (student_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT chk_practice_attempt_status CHECK (status IN ('in_progress', 'submitted')),
    CONSTRAINT chk_practice_attempt_score CHECK (score IS NULL OR (score >= 0 AND score <= max_score))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE practice_quiz_answers (
    id CHAR(36) NOT NULL,
    attempt_id CHAR(36) NOT NULL,
    question_id CHAR(36) NOT NULL,
    selected_option_id CHAR(36) NULL,
    is_correct BOOLEAN NOT NULL DEFAULT FALSE,
    points_earned DECIMAL(10,2) NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_practice_answer_attempt_question (attempt_id, question_id),
    CONSTRAINT fk_practice_answer_attempt FOREIGN KEY (attempt_id) REFERENCES practice_quiz_attempts (id) ON DELETE CASCADE,
    CONSTRAINT fk_practice_answer_question FOREIGN KEY (question_id) REFERENCES practice_quiz_questions (id) ON DELETE CASCADE,
    CONSTRAINT chk_practice_answer_points CHECK (points_earned >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE course_announcements (
    id CHAR(36) NOT NULL,
    course_id CHAR(36) NOT NULL,
    author_id CHAR(36) NOT NULL,
    title VARCHAR(180) NOT NULL,
    body TEXT NOT NULL,
    priority VARCHAR(20) NOT NULL DEFAULT 'normal',
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    scheduled_at DATETIME(6) NULL,
    published_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    KEY idx_course_announcements_schedule (course_id, status, scheduled_at, published_at),
    CONSTRAINT fk_course_announcements_course FOREIGN KEY (course_id) REFERENCES courses (id) ON DELETE CASCADE,
    CONSTRAINT fk_course_announcements_author FOREIGN KEY (author_id) REFERENCES users (id),
    CONSTRAINT chk_course_announcement_priority CHECK (priority IN ('normal', 'important')),
    CONSTRAINT chk_course_announcement_status CHECK (status IN ('draft', 'published', 'archived'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
