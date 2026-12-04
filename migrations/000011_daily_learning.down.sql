DROP TABLE IF EXISTS course_announcements;
DROP TABLE IF EXISTS practice_quiz_answers;
DROP TABLE IF EXISTS practice_quiz_attempts;
DROP TABLE IF EXISTS practice_quiz_options;
DROP TABLE IF EXISTS practice_quiz_questions;
DROP TABLE IF EXISTS practice_quizzes;

ALTER TABLE assignments
    DROP COLUMN rubric_json;

ALTER TABLE assignment_submissions
    DROP COLUMN rubric_scores_json;

ALTER TABLE course_materials
    DROP COLUMN estimated_minutes,
    DROP COLUMN content_json;
