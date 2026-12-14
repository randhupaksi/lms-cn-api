package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"lms-cn-api/pkg/recordid"

	"gorm.io/gorm"
)

const compactRecordIDMigration = "000016_compact_record_ids.up.sql"

// These columns contain opaque values rather than record references. All other
// CHAR(36) columns are included, even when a historical relation has no FK.
var excludedRecordIDColumns = map[recordIDColumn]struct{}{
	{table: "auth_sessions", column: "id"}:            {},
	{table: "attempts", column: "submission_receipt"}: {},
}

type recordIDColumn struct {
	table  string
	column string
}

type recordIDMapEntry struct {
	OldID string `gorm:"column:old_id"`
	NewID string `gorm:"column:new_id"`
}

func (recordIDMapEntry) TableName() string { return "compact_record_id_map" }

type foreignKeyPart struct {
	Constraint string `gorm:"column:constraint_name"`
	Table      string `gorm:"column:table_name"`
	Column     string `gorm:"column:column_name"`
	Parent     string `gorm:"column:referenced_table_name"`
	ParentCol  string `gorm:"column:referenced_column_name"`
	Position   int    `gorm:"column:ordinal_position"`
}

type foreignKey struct {
	name  string
	table string
	parts []foreignKeyPart
}

// applyCompactRecordIDs is called only by the versioned migration runner. It
// keeps the schema's existing CHAR(36) columns compatible while storing
// compact values; this avoids rebuilding all of the existing foreign keys in
// the same cutover.
func applyCompactRecordIDs(db *gorm.DB) error {
	return rewriteRecordIDs(db, false)
}

// RestoreCompactRecordIDs is a guarded recovery path for a disposable _test
// database. It reverses the lossless mapping and unmarks the migration so the
// regular migration runner can replay it during recovery rehearsal.
func RestoreCompactRecordIDs(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return errors.New("database connection is required")
	}
	var name string
	if err := db.WithContext(ctx).Raw("SELECT DATABASE()").Scan(&name).Error; err != nil {
		return fmt.Errorf("identify rollback database: %w", err)
	}
	if !strings.HasSuffix(name, "_test") {
		return errors.New("ID rollback is allowed only on a disposable database ending in _test")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := rewriteRecordIDs(tx, true); err != nil {
			return err
		}
		return tx.Exec("DELETE FROM schema_migrations WHERE version = ?", compactRecordIDMigration).Error
	})
}

func rewriteRecordIDs(db *gorm.DB, expand bool) (result error) {
	if err := db.Exec("SET FOREIGN_KEY_CHECKS=0").Error; err != nil {
		return fmt.Errorf("temporarily defer record ID foreign keys: %w", err)
	}
	defer func() {
		if err := db.Exec("SET FOREIGN_KEY_CHECKS=1").Error; err != nil {
			result = errors.Join(result, fmt.Errorf("restore record ID foreign key checks: %w", err))
		}
	}()

	if err := db.Exec(`CREATE TEMPORARY TABLE compact_record_id_map (
		old_id VARCHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
		new_id VARCHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL
	) ENGINE=InnoDB`).Error; err != nil {
		return fmt.Errorf("create temporary record ID map: %w", err)
	}
	defer db.Exec("DROP TEMPORARY TABLE IF EXISTS compact_record_id_map")

	parentTables, err := recordIDParentTables(db)
	if err != nil {
		return err
	}
	columns, err := recordIDColumns(db)
	if err != nil {
		return err
	}
	entries, lookup, err := collectRecordIDMap(db, columns, expand)
	if err != nil {
		return err
	}
	if err := insertRecordIDMap(db, entries); err != nil {
		return err
	}
	if err := verifyNoRecordIDCollisions(db, parentTables); err != nil {
		return err
	}

	if err := rewriteRecordIDJSON(db, lookup); err != nil {
		return err
	}
	for _, target := range columns {
		query := fmt.Sprintf(
			"UPDATE `%s` AS target JOIN compact_record_id_map AS id_map ON BINARY target.`%s` = BINARY id_map.old_id SET target.`%s` = id_map.new_id",
			target.table, target.column, target.column,
		)
		if err := db.Exec(query).Error; err != nil {
			return fmt.Errorf("rewrite record IDs in %s.%s: %w", target.table, target.column, err)
		}
	}

	if err := verifyNoLegacyRecordIDs(db, columns, entries); err != nil {
		return err
	}
	if err := verifyForeignKeyIntegrity(db); err != nil {
		return err
	}
	return nil
}

func recordIDParentTables(db *gorm.DB) ([]string, error) {
	var rows []struct {
		Table string `gorm:"column:table_name"`
	}
	err := db.Raw(`SELECT DISTINCT TABLE_NAME AS table_name
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND COLUMN_NAME = 'id'
		  AND COLUMN_KEY = 'PRI' AND DATA_TYPE = 'char'
		  AND CHARACTER_MAXIMUM_LENGTH = 36 AND TABLE_NAME <> 'auth_sessions'
		ORDER BY TABLE_NAME`).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("inspect persistent record ID tables: %w", err)
	}
	tables := make([]string, 0, len(rows))
	for _, row := range rows {
		tables = append(tables, row.Table)
	}
	if len(tables) == 0 {
		return nil, errors.New("no persistent record ID tables were found")
	}
	return tables, nil
}

func collectRecordIDMap(db *gorm.DB, columns []recordIDColumn, expand bool) ([]recordIDMapEntry, map[string]string, error) {
	ids := make(map[string]struct{})
	for _, column := range columns {
		var values []string
		quotedColumn := fmt.Sprintf("`%s`", column.column)
		if err := db.Table(column.table).Where(quotedColumn+" IS NOT NULL").Distinct(quotedColumn).Pluck(quotedColumn, &values).Error; err != nil {
			return nil, nil, fmt.Errorf("read record IDs from %s.%s: %w", column.table, column.column, err)
		}
		for _, value := range values {
			ids[value] = struct{}{}
		}
	}

	entries := make([]recordIDMapEntry, 0, len(ids))
	lookup := make(map[string]string, len(ids))
	for value := range ids {
		var converted string
		var err error
		switch len(value) {
		case recordid.EncodedLength:
			if expand {
				converted, err = recordid.Expand(value)
			} else if _, decodeErr := recordid.Decode(value); decodeErr == nil {
				continue
			} else {
				err = decodeErr
			}
		case 36:
			if expand {
				if _, err = recordid.FromUUID(value); err == nil {
					continue
				}
			} else {
				converted, err = recordid.FromUUID(value)
			}
		default:
			err = recordid.ErrInvalid
		}
		if err != nil {
			return nil, nil, fmt.Errorf("record ID %q is not a supported UUID or compact ID", value)
		}
		if converted == value {
			continue
		}
		entries = append(entries, recordIDMapEntry{OldID: value, NewID: converted})
		lookup[value] = converted
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].OldID < entries[j].OldID })
	return entries, lookup, nil
}

func insertRecordIDMap(db *gorm.DB, entries []recordIDMapEntry) error {
	for start := 0; start < len(entries); start += 500 {
		end := min(start+500, len(entries))
		if err := db.CreateInBatches(entries[start:end], 500).Error; err != nil {
			return fmt.Errorf("prepare record ID mapping (collision or invalid legacy ID): %w", err)
		}
	}
	return nil
}

func recordIDColumns(db *gorm.DB) ([]recordIDColumn, error) {
	var rows []struct {
		Table  string `gorm:"column:table_name"`
		Column string `gorm:"column:column_name"`
	}
	if err := db.Raw(`SELECT TABLE_NAME AS table_name, COLUMN_NAME AS column_name
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND DATA_TYPE = 'char'
		  AND CHARACTER_MAXIMUM_LENGTH = 36 AND EXTRA NOT LIKE '%GENERATED%'
		ORDER BY TABLE_NAME, COLUMN_NAME`).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("inspect persistent record ID references: %w", err)
	}
	result := make([]recordIDColumn, 0, len(rows))
	for _, row := range rows {
		column := recordIDColumn{table: row.Table, column: row.Column}
		if _, excluded := excludedRecordIDColumns[column]; excluded {
			continue
		}
		result = append(result, column)
	}
	return result, nil
}

func verifyNoRecordIDCollisions(db *gorm.DB, tables []string) error {
	for _, table := range tables {
		query := fmt.Sprintf("SELECT 1 FROM `%s` AS existing "+
			"JOIN compact_record_id_map AS id_map ON BINARY existing.id = BINARY id_map.new_id "+
			"WHERE BINARY existing.id <> BINARY id_map.old_id LIMIT 1", table)
		rows, err := db.Raw(query).Rows()
		if err != nil {
			return fmt.Errorf("check compact ID collisions in %s: %w", table, err)
		}
		collision := rows.Next()
		rows.Close()
		if collision {
			return fmt.Errorf("compact ID collision in %s; no record IDs were changed", table)
		}
	}
	return nil
}

func rewriteRecordIDJSON(db *gorm.DB, lookup map[string]string) error {
	for _, target := range []recordIDColumn{
		{table: "course_materials", column: "content_json"},
		{table: "course_schedule_override_events", column: "before_state"},
		{table: "course_schedule_override_events", column: "after_state"},
		{table: "attempt_events", column: "metadata"},
		{table: "audit_logs", column: "metadata"},
	} {
		if err := rewriteJSONColumn(db, target, lookup); err != nil {
			return err
		}
	}
	return nil
}

func rewriteJSONColumn(db *gorm.DB, target recordIDColumn, lookup map[string]string) error {
	type row struct {
		ID    string `gorm:"column:id"`
		Value []byte `gorm:"column:value"`
	}
	query := fmt.Sprintf("SELECT id, `%s` AS value FROM `%s` WHERE `%s` IS NOT NULL", target.column, target.table, target.column)
	rows, err := db.Raw(query).Rows()
	if err != nil {
		return fmt.Errorf("read historical IDs from %s.%s: %w", target.table, target.column, err)
	}
	var updates []row
	for rows.Next() {
		var current row
		if err := rows.Scan(&current.ID, &current.Value); err != nil {
			return fmt.Errorf("scan historical IDs from %s.%s: %w", target.table, target.column, err)
		}
		rewritten, changed, err := rewriteJSONIDs(current.Value, lookup)
		if err != nil {
			return fmt.Errorf("decode historical IDs in %s.%s: %w", target.table, target.column, err)
		}
		if !changed {
			continue
		}
		updates = append(updates, row{ID: current.ID, Value: rewritten})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate historical IDs from %s.%s: %w", target.table, target.column, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close historical ID rows in %s.%s: %w", target.table, target.column, err)
	}
	update := fmt.Sprintf("UPDATE `%s` SET `%s` = ? WHERE id = ?", target.table, target.column)
	for _, current := range updates {
		if err := db.Exec(update, string(current.Value), current.ID).Error; err != nil {
			return fmt.Errorf("rewrite historical IDs in %s.%s: %w", target.table, target.column, err)
		}
	}
	return nil
}

func rewriteJSONIDs(raw []byte, lookup map[string]string) ([]byte, bool, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, false, err
	}
	// rewriteJSONValue mutates the decoded tree while restricting substitutions
	// to fields that carry LMS record identifiers.
	value, changed := rewriteJSONValue(value, lookup, false)
	encoded, err := json.Marshal(value)
	return encoded, changed, err
}

func rewriteJSONValue(value any, lookup map[string]string, idField bool) (any, bool) {
	changed := false
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			rewritten, childChanged := rewriteJSONValue(child, lookup, isRecordIDJSONKey(key))
			item[key] = rewritten
			changed = changed || childChanged
		}
	case []any:
		for index, child := range item {
			rewritten, childChanged := rewriteJSONValue(child, lookup, idField)
			item[index] = rewritten
			changed = changed || childChanged
		}
	case string:
		if idField {
			if replacement, ok := lookup[item]; ok {
				return replacement, true
			}
		}
	}
	return value, changed
}

func isRecordIDJSONKey(key string) bool {
	key = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
	known := map[string]struct{}{
		"id": {}, "userid": {}, "academicyearid": {}, "classgroupid": {},
		"homeroomteacherid": {}, "subjectid": {}, "courseid": {}, "teacherid": {},
		"studentid": {}, "questionid": {}, "sourcequestionid": {}, "optionid": {},
		"sourceoptionid": {}, "examid": {}, "examquestionid": {}, "selectedoptionid": {},
		"attemptid": {}, "answerid": {}, "actorid": {}, "entityid": {},
		"materialid": {}, "attachmentid": {}, "assignmentid": {}, "submissionid": {},
		"gradedby": {}, "authorid": {}, "quizid": {}, "slotid": {}, "planid": {},
		"overrideid": {}, "substituteteacherid": {}, "createdby": {}, "updatedby": {},
		"assigneeid": {}, "requesterid": {}, "reviewerid": {}, "participantids": {},
		"studentids": {}, "userids": {}, "expecteduserids": {}, "adduserids": {},
		"removeuserids": {},
	}
	_, ok := known[key]
	return ok
}

func verifyNoLegacyRecordIDs(db *gorm.DB, columns []recordIDColumn, entries []recordIDMapEntry) error {
	if len(entries) == 0 {
		return nil
	}
	for _, target := range columns {
		var count int64
		query := fmt.Sprintf("SELECT COUNT(*) FROM `%s` AS target JOIN compact_record_id_map AS id_map ON BINARY target.`%s` = BINARY id_map.old_id", target.table, target.column)
		if err := db.Raw(query).Scan(&count).Error; err != nil {
			return fmt.Errorf("verify converted IDs in %s.%s: %w", target.table, target.column, err)
		}
		if count > 0 {
			return fmt.Errorf("ID conversion left %d legacy references in %s.%s", count, target.table, target.column)
		}
	}
	return nil
}

func verifyForeignKeyIntegrity(db *gorm.DB) error {
	var parts []foreignKeyPart
	if err := db.Raw(`SELECT CONSTRAINT_NAME AS constraint_name, TABLE_NAME AS table_name,
		COLUMN_NAME AS column_name, REFERENCED_TABLE_NAME AS referenced_table_name,
		REFERENCED_COLUMN_NAME AS referenced_column_name, ORDINAL_POSITION AS ordinal_position
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = DATABASE() AND REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY TABLE_NAME, CONSTRAINT_NAME, ORDINAL_POSITION`).Scan(&parts).Error; err != nil {
		return fmt.Errorf("inspect relationships after ID conversion: %w", err)
	}
	groups := make(map[string]*foreignKey)
	for _, part := range parts {
		key := part.Table + "." + part.Constraint
		group := groups[key]
		if group == nil {
			group = &foreignKey{name: part.Constraint, table: part.Table}
			groups[key] = group
		}
		group.parts = append(group.parts, part)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		group := groups[key]
		if len(group.parts) == 0 {
			continue
		}
		parent := group.parts[0].Parent
		conditions := make([]string, 0, len(group.parts))
		nonNull := make([]string, 0, len(group.parts))
		for _, part := range group.parts {
			conditions = append(conditions, fmt.Sprintf("BINARY child.`%s` = BINARY parent.`%s`", part.Column, part.ParentCol))
			nonNull = append(nonNull, fmt.Sprintf("child.`%s` IS NOT NULL", part.Column))
		}
		query := fmt.Sprintf("SELECT 1 FROM `%s` AS child LEFT JOIN `%s` AS parent ON %s WHERE %s AND parent.`%s` IS NULL LIMIT 1", group.table, parent, strings.Join(conditions, " AND "), strings.Join(nonNull, " AND "), group.parts[0].ParentCol)
		rows, err := db.Raw(query).Rows()
		if err != nil {
			return fmt.Errorf("verify relationship %s: %w", key, err)
		}
		orphan := rows.Next()
		rows.Close()
		if orphan {
			return fmt.Errorf("ID conversion found an orphan in relationship %s", key)
		}
	}
	return nil
}
