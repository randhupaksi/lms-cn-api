DROP TABLE IF EXISTS question_import_batches;

ALTER TABLE questions
    DROP COLUMN explanation;

ALTER TABLE exam_questions
    DROP COLUMN explanation;
