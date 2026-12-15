-- Intentionally retain student identity columns and values on rollback.
-- Dropping either column would destroy verified NIS/NISN data.
SELECT 1;
