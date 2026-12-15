# Local seed data

The API can seed a small connected LMS dataset for a private local walkthrough.
Seeding is opt-in. It must never be enabled for a shared, staging, or
production database.

## Enable it locally

Use the ignored local `.env` file from `lms-cn-api/` and set:

```dotenv
APP_ENV=development
DATABASE_URL=root@tcp(127.0.0.1:3306)/lms_cn?charset=utf8mb4&parseTime=True&loc=Local
SEED_DEMO_DATA=true
DEMO_SEED_PASSWORD=<your-private-local-password>
```

`DEMO_SEED_PASSWORD` is required only when seeding is enabled. The application
hashes it with bcrypt before creating new accounts. It is not logged or
stored as plaintext. Keep the value in the ignored `.env`, never in this file,
an example file, a shell transcript, or source control.

The config rejects local seeding unless `APP_ENV=development`, the database
connection uses loopback TCP, the database is named `lms_cn` or ends in `_demo`,
and the local password has a valid length. `.env.example` keeps seeding disabled.
Start the API from this repository with
`go run ./cmd/api`; migrations run before the seed.

The compact-record-ID migration has its own one-time approval gate. Local
seeding does not enable that cutover. If a pending migration blocks startup,
follow [Compact record IDs](ID_COMPACTION.md) separately and use only a
disposable local database with a verified backup; do not point the seed at an
existing school database.

## What's included

The seed keeps a compact end-to-end walkthrough: school-year and class setup,
synthetic student placements, subjects and Courses, teacher assignments,
weekly teaching slots and date exceptions, learning materials, assignments and
submissions, practice quizzes and attempts, announcements, question banks,
draft and published exams, sample attempts and results, plus the existing audit
and governance examples.

It uses stable seed-owned IDs and upserts those rows on startup. Existing
non-seed rows are not removed. Existing accounts with governed identity,
role, status, or password changes are preserved. Accounts still carrying an
older seeded username or exact old seeded name are relabeled on startup without
resetting credentials or status. Students with an existing class placement are
not moved. Course access is derived from the active student placement, so the
seed does not create manual student Course-membership rows.

Seeded staff account identifiers are `admin`, `admin.02`, `superadmin`,
`superadmin.01`, `kepala.sekolah`, `kurikulum`, and `guru.01` through `guru.06`.
Twenty-seven synthetic students are placed in the example classes and log in
using NIS `CN260001` through `CN260027`; their NISN values are ten digits
(`0260000001` through `0260000027`), including a leading-zero example. One
additional fictional student, Alya Prameswari (`CN260028` / `0260000028`), is
seeded without a class placement so Admin can review that empty state. The
seed leaves that relationship unset and preserves a later Admin placement.
Older seeded student usernames are not used as NIS. Every newly created
account uses the password supplied through `DEMO_SEED_PASSWORD`.

Learning records show distinct supported states: a learner can have no
submission row, work submitted and awaiting grading, graded work, or returned
work with feedback. Published practice quizzes have both attempted and
not-started learners, and a sample attempt contains correct and incorrect
answers. Exam examples include a learner currently in progress, a submitted
attempt with an unpublished draft result, participants who have not started,
and historical exams with published results. Draft and future exams keep their
publication and timing fields consistent. These examples are refreshed with
stable IDs; seeding twice does not add duplicate rows.

## Synthetic school examples

The program names follow the six programs listed by [SMK Citra Negara](https://smk.citranegara.online/jurusan):
PPLG, TJKT, DKV, Pemasaran (PM), MPLB, and Perhotelan (PH). The school
identity is cross-checked against the [Kemendikdasmen school reference](https://referensi.data.kemendikdasmen.go.id/tabs.php?npsn=20232537).
The school history page says Perhotelan opened in 2026, so the example includes
only an X PH class; it does not imply XI or XII PH classes are established.

Class labels, course pairings, subject names, teacher/student accounts,
identifiers, schedules, holidays, announcements, assignments, questions,
submissions, exams, scores, and feedback are fictional examples. They are not
an official school timetable or curriculum. The existing `class_majors` master
is the relational source for program codes; class labels are generated from
the stored grade, major, and room number.

Three established class rows keep their existing seed IDs so Course, exam,
and result references remain intact; their displayed program label is PPLG. The
other sample classes use the six currently listed program abbreviations; the
Perhotelan sample is grade X only.
