-- Existing rows receive NULL in both columns. No legacy identifier is copied
-- or interpreted as NIS/NISN, so uniqueness can be enforced without backfill.
ALTER TABLE users
    ADD COLUMN nis VARCHAR(10) NULL AFTER identifier,
    ADD COLUMN nisn VARCHAR(10) NULL AFTER nis,
    ADD UNIQUE KEY uq_users_nis (nis),
    ADD UNIQUE KEY uq_users_nisn (nisn);
