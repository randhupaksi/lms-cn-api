ALTER TABLE users
    DROP FOREIGN KEY fk_users_class_group,
    DROP INDEX idx_users_class_group_id,
    DROP COLUMN class_group_id;
