# Compact record IDs

LMS record IDs are now stored and returned as 26-character lowercase Base32hex
values. Each value encodes all 128 bits of the UUID used by the old format, so
the conversion is reversible and does not rely on a shortened UUID suffix.
These IDs identify records; they are not an authorization mechanism.

## What changes

The API creates compact IDs for users, academic records, learning content,
questions, exams, attempts, results, and schedule records. The stable demo seed
IDs use the same format, so rerunning the seed keeps matching the same rows.
The database columns remain `CHAR(36)` in this cutover to avoid rebuilding the
existing foreign keys; the values stored in those columns are 26 characters.

The migration updates record IDs and their references across the existing
`CHAR(36)` columns, including references without a declared foreign key. It also
updates record references in material content, schedule override history,
attempt events, and audit metadata. Before it finishes, it checks for leftover
old references and broken foreign-key relationships.

UUID URLs and request fields remain accepted. The API normalizes record IDs in
path parameters, supported query filters, request DTOs, and legacy access-token
subjects. Responses use compact values, so clients can move to the new form
without losing existing links.

## Values that stay unchanged

The following values are opaque credentials or retry keys, not record IDs:

- authentication session IDs and JWT `sid` values;
- refresh-token hashes;
- exam submission receipts;
- idempotency keys and request IDs.

They remain unchanged during migration. A user's session foreign key is updated
with the user's record ID, while the session's own ID stays as-is.

## Migration and recovery

Migration `000016_compact_record_ids.up.sql` runs through the regular migration
runner. A database whose name ends in `_test` can apply it automatically. For
any other database, startup stops before applying this migration unless
`LMS_ALLOW_COMPACT_RECORD_ID_MIGRATION=1` is explicitly set. The opt-in exists
for a planned local cutover; use it only after creating and checking a backup
of the intended database. Do not leave it enabled in a shared environment.

The conversion runs in a transaction and does not alter column definitions.
If the cutover fails, the transaction rolls back the row updates. The recovery
helper `database.RestoreCompactRecordIDs` can expand IDs to UUIDs and replay the
migration, but it deliberately refuses databases whose names do not end in
`_test`. For another database, recover from a verified backup rather than
editing IDs by hand. The `.down.sql` file is a note for the test-only helper;
the migration runner does not execute down migrations.

No school or demo database is migrated by these code changes. The automated
rehearsal is limited to the disposable integration fixture described in
[Testing and verification](TESTING.md); it does not prove that a school backup
can be restored or that a particular database is ready for cutover.

## Implementation and checks

- ID encoding and validation: [`pkg/recordid`](../pkg/recordid/recordid.go)
- Data conversion and integrity checks: [`internal/database/compact_ids.go`](../internal/database/compact_ids.go)
- HTTP input compatibility: [`pkg/request/bind.go`](../pkg/request/bind.go)
- Migration gate: [`internal/database/migrations.go`](../internal/database/migrations.go)
- Integration coverage: [`tests/integration/mysql_workflows_test.go`](../tests/integration/mysql_workflows_test.go)

Run unit checks with `go test ./pkg/recordid ./pkg/request`. The migration and
school workflow check requires a disposable loopback MySQL database ending in
`_test` and `LMS_INTEGRATION_TEST_DSN`; it also rehearses restoring and replaying
the ID migration. Never point that test at a shared or school database.
