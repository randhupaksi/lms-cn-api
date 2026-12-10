ALTER TABLE users
    ADD COLUMN class_group_id CHAR(36) NULL AFTER must_change_password,
    ADD KEY idx_users_class_group_id (class_group_id),
    ADD CONSTRAINT fk_users_class_group FOREIGN KEY (class_group_id)
        REFERENCES class_groups (id) ON DELETE RESTRICT;
