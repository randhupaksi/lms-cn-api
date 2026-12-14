package governance

import (
	"context"
	"gorm.io/gorm"
	"sort"
	"strings"
	"time"
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func scopeToAssignedCourse(q *gorm.DB, courseIDExpr, userID string) *gorm.DB {
	return q.Where("EXISTS (SELECT 1 FROM course_teachers ct WHERE ct.course_id="+courseIDExpr+" AND ct.teacher_id=?)", userID)
}

func qualityGroupHasCourseScope(key string) bool {
	switch key {
	case "courses_without_teachers", "courses_without_students", "exams_without_questions", "exams_without_participants":
		return true
	default:
		return false
	}
}

const examSelect = `e.id, e.title, e.course_id, c.name AS course_name, cg.name AS class_name,
 e.status, e.starts_at, e.ends_at, e.duration_minutes,
 (SELECT COUNT(*) FROM exam_questions q WHERE q.exam_id = e.id) AS question_count,
 (SELECT COUNT(*) FROM exam_participants p WHERE p.exam_id = e.id) AS participant_count,
 (SELECT COUNT(*) FROM exam_participants p JOIN users u ON u.id=p.student_id WHERE p.exam_id=e.id AND u.status<>'active') AS inactive_participants,
 (SELECT COUNT(*) FROM course_teachers ct JOIN users u ON u.id=ct.teacher_id WHERE ct.course_id=e.course_id AND u.status='active') AS teacher_count,
 (SELECT COUNT(*) FROM attempts a WHERE a.exam_id=e.id) AS attempt_count,
 (SELECT COUNT(*) FROM exams other JOIN courses oc ON oc.id=other.course_id WHERE other.id<>e.id AND other.status='published' AND oc.class_group_id=c.class_group_id AND other.starts_at<e.ends_at AND other.ends_at>e.starts_at) AS conflict_count`

func (r *Repository) Exams(ctx context.Context, page, size int, search, role, userID string) ([]ExamReadiness, int64, error) {
	q := r.db.WithContext(ctx).Table("exams e").Joins("JOIN courses c ON c.id=e.course_id").Joins("JOIN class_groups cg ON cg.id=c.class_group_id")
	if role == "teacher" || role == "curriculum" {
		q = scopeToAssignedCourse(q, "e.course_id", userID)
	}
	if search != "" {
		q = q.Where("e.title LIKE ? OR c.name LIKE ?", "%"+search+"%", "%"+search+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ExamReadiness{}
	err := q.Select(examSelect).Order("e.starts_at DESC, e.id").Offset((page - 1) * size).Limit(size).Scan(&rows).Error
	return rows, total, err
}

type StateCount struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

func (r *Repository) UpcomingExams(ctx context.Context, now time.Time) ([]ExamReadiness, error) {
	rows := []ExamReadiness{}
	err := r.db.WithContext(ctx).Table("exams e").Joins("JOIN courses c ON c.id=e.course_id").Joins("JOIN class_groups cg ON cg.id=c.class_group_id").Select(examSelect).Where("e.status='published' AND e.ends_at>?", now).Order("e.starts_at,e.id").Limit(6).Scan(&rows).Error
	return rows, err
}

func (r *Repository) Overview(ctx context.Context, now time.Time) (Overview, []StateCount, error) {
	result := Overview{GeneratedAt: now, Roles: []RoleCount{}}
	err := r.db.WithContext(ctx).Raw(`SELECT (SELECT COUNT(*) FROM courses WHERE status='active') AS courses,
 (SELECT COUNT(*) FROM class_groups) AS classes,
 (SELECT COUNT(*) FROM attempts WHERE status='in_progress') AS active_attempts,
 (SELECT COUNT(*) FROM results WHERE status<>'published') AS draft_results`).Scan(&result).Error
	if err != nil {
		return result, nil, err
	}
	if err = r.db.WithContext(ctx).Table("users").Select("role, SUM(status='active') AS active, SUM(status='inactive') AS inactive").Group("role").Scan(&result.Roles).Error; err != nil {
		return result, nil, err
	}
	states := []StateCount{}
	err = r.db.WithContext(ctx).Table("exams").Select("CASE WHEN status='draft' THEN 'draft' WHEN status IN ('closed','archived') OR ends_at<=? THEN 'ended' WHEN starts_at>? THEN 'scheduled' ELSE 'running' END AS `key`, COUNT(*) AS count", now, now).Group("`key`").Scan(&states).Error
	return result, states, err
}

func (r *Repository) Quality(ctx context.Context, scope ...string) ([]QualityGroup, error) {
	role, userID := "", ""
	if len(scope) >= 2 {
		role, userID = scope[0], scope[1]
	}
	definitions := []struct{ key, title, description, from, where, label string }{
		{"students_without_courses", "Siswa belum memiliki course", "Tempatkan siswa aktif pada rombel tahun ajaran aktif yang memiliki course.", "users u", "u.role='student' AND u.status='active' AND NOT EXISTS (SELECT 1 FROM courses c JOIN class_groups cg ON cg.id=c.class_group_id AND cg.academic_year_id=c.academic_year_id JOIN academic_years ay ON ay.id=cg.academic_year_id WHERE c.status='active' AND ay.status='active' AND cg.id=u.class_group_id)", "u.full_name"},
		{"teachers_without_courses", "Guru belum ditugaskan", "Tinjau guru aktif yang belum memiliki penugasan mengajar.", "users u", "u.role='teacher' AND u.status='active' AND NOT EXISTS (SELECT 1 FROM course_teachers ct WHERE ct.teacher_id=u.id)", "u.full_name"},
		{"courses_without_teachers", "Course tanpa guru aktif", "Tetapkan minimal satu guru aktif sebelum menyiapkan ujian.", "courses u", "u.status='active' AND NOT EXISTS (SELECT 1 FROM course_teachers ct JOIN users t ON t.id=ct.teacher_id WHERE ct.course_id=u.id AND t.status='active')", "u.name"},
		{"courses_without_students", "Course belum memiliki siswa", "Tinjau penempatan siswa pada rombel Course di tahun ajaran aktif.", "courses u", "u.status='active' AND EXISTS (SELECT 1 FROM academic_years ay WHERE ay.id=u.academic_year_id AND ay.status='active') AND NOT EXISTS (SELECT 1 FROM users s JOIN class_groups cg ON cg.id=s.class_group_id AND cg.academic_year_id=u.academic_year_id WHERE s.class_group_id=u.class_group_id AND s.role='student' AND s.status='active')", "u.name"},
		{"exams_without_questions", "Ujian tanpa soal", "Lengkapi bank soal dan konfigurasi ujian bersama guru.", "exams u", "u.status='draft' AND NOT EXISTS (SELECT 1 FROM exam_questions q WHERE q.exam_id=u.id)", "u.title"},
		{"exams_without_participants", "Ujian belum memiliki peserta", "Tetapkan peserta sebelum publikasi ujian.", "exams u", "u.status='draft' AND NOT EXISTS (SELECT 1 FROM exam_participants p WHERE p.exam_id=u.id)", "u.title"},
	}
	groups := make([]QualityGroup, 0, len(definitions))
	for _, d := range definitions {
		if role == "curriculum" && !qualityGroupHasCourseScope(d.key) {
			// Unassigned users have no course/class relation to scope safely.
			continue
		}
		g := QualityGroup{Key: d.key, Title: d.title, Description: d.description, Samples: []Finding{}}
		q := r.db.WithContext(ctx).Table(d.from).Where(d.where)
		if role == "curriculum" {
			if d.key == "courses_without_teachers" || d.key == "courses_without_students" {
				q = scopeToAssignedCourse(q, "u.id", userID)
			} else {
				q = scopeToAssignedCourse(q, "u.course_id", userID)
			}
		}
		if err := q.Count(&g.Count).Error; err != nil {
			return nil, err
		}
		if err := q.Select("u.id, " + d.label + " AS label").Order(d.label).Limit(8).Scan(&g.Samples).Error; err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, nil
}

func (r *Repository) ExamAgenda(ctx context.Context, from, to time.Time) ([]AgendaItem, error) {
	rows := []AgendaItem{}
	err := r.db.WithContext(ctx).Table("exams").Select("id,title,'exam' AS category,starts_at,ends_at").Where("status='published' AND starts_at < ? AND ends_at > ?", to, from).Order("starts_at,id").Limit(500).Scan(&rows).Error
	return rows, err
}
func (r *Repository) Settings(ctx context.Context) (Settings, error) {
	var row Settings
	err := r.db.WithContext(ctx).First(&row, 1).Error
	return row, err
}

type ChangeRow struct {
	SettingChange
	ActorName string `json:"actor_name"`
}

func (r *Repository) History(ctx context.Context) ([]ChangeRow, error) {
	rows := []ChangeRow{}
	err := r.db.WithContext(ctx).Table("school_setting_changes s").Select("s.*,u.full_name AS actor_name").Joins("JOIN users u ON u.id=s.actor_id").Order("s.created_at DESC").Limit(50).Scan(&rows).Error
	return rows, err
}
func (r *Repository) Reports(ctx context.Context, year, classID string, page, size int, scope ...string) ([]CourseReport, int64, error) {
	q := r.db.WithContext(ctx).Table("courses c").Joins("JOIN class_groups g ON g.id=c.class_group_id").Joins("JOIN academic_years y ON y.id=c.academic_year_id")
	if len(scope) >= 2 && scope[0] == "curriculum" {
		q = scopeToAssignedCourse(q, "c.id", scope[1])
	}
	if year != "" {
		q = q.Where("c.academic_year_id=?", year)
	}
	if classID != "" {
		q = q.Where("c.class_group_id=?", classID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []CourseReport{}
	err := q.Select(`c.id,c.name,g.name AS class_name,y.name AS year_name,
		(SELECT COUNT(*) FROM users s JOIN class_groups sc ON sc.id=s.class_group_id JOIN academic_years sy ON sy.id=sc.academic_year_id WHERE sc.id=c.class_group_id AND sc.academic_year_id=c.academic_year_id AND c.status='active' AND sy.status='active' AND s.role='student' AND s.status='active') AS students,
 (SELECT COUNT(*) FROM course_teachers t WHERE t.course_id=c.id) AS teachers,
 (SELECT COUNT(*) FROM exams e WHERE e.course_id=c.id) AS exams,
 (SELECT COUNT(*) FROM attempts a JOIN exams e ON e.id=a.exam_id WHERE e.course_id=c.id AND a.status<>'in_progress') AS submitted_attempts,
 (SELECT COUNT(*) FROM results r JOIN exams e ON e.id=r.exam_id WHERE e.course_id=c.id AND r.status='published') AS published_results,
 (SELECT AVG(r.score/NULLIF(r.max_score,0)*100) FROM results r JOIN exams e ON e.id=r.exam_id WHERE e.course_id=c.id AND r.status='published') AS average_score,
 (SELECT COUNT(*) FROM results r JOIN exams e ON e.id=r.exam_id WHERE e.course_id=c.id AND r.status='published' AND r.max_score>0 AND r.score/r.max_score*100<(SELECT passing_reference FROM school_settings WHERE id=1)) AS below_reference,
 (SELECT passing_reference FROM school_settings WHERE id=1) AS passing_reference,
 (SELECT COUNT(*) FROM assignments a WHERE a.course_id=c.id) AS assignments,
 (SELECT COUNT(*) FROM assignment_submissions s JOIN assignments a ON a.id=s.assignment_id WHERE a.course_id=c.id AND s.status='submitted') AS pending_grading`).Order("y.starts_on DESC,g.name,c.name,c.id").Offset((page - 1) * size).Limit(size).Scan(&rows).Error
	return rows, total, err
}

func (r *Repository) SystemReport(ctx context.Context, query SystemReportQuery) (SystemReport, error) {
	report := SystemReport{
		RoleCounts: []RoleCount{}, ExamStates: []StateCount{},
		ActivityTrend: []SystemReportActivityPoint{}, MonthlyAccounts: []SystemReportMonthlyAccounts{},
		ContentStates: []SystemReportContentState{}, SubmissionStates: []SystemReportSubmissionState{},
		ScoreBands: []SystemReportScoreBand{}, Classes: []SystemReportClassRow{},
		CourseActivity: []SystemReportCourseActivity{}, Courses: []CourseReport{},
	}
	db := r.db.WithContext(ctx)

	if err := db.Table("users").
		Select("role, SUM(status='active') AS active, SUM(status='inactive') AS inactive").
		Group("role").Scan(&report.RoleCounts).Error; err != nil {
		return report, err
	}
	courses := func() *gorm.DB {
		value := db.Table("courses c")
		if query.YearID != "" {
			value = value.Where("c.academic_year_id = ?", query.YearID)
		}
		if query.ClassID != "" {
			value = value.Where("c.class_group_id = ?", query.ClassID)
		}
		return value
	}
	if err := courses().Where("c.status='active'").Count(&report.Summary.ActiveCourses).Error; err != nil {
		return report, err
	}
	if err := db.Table("exams e").Joins("JOIN courses c ON c.id=e.course_id").
		Where("e.status='published'").
		Scopes(systemReportCourseScope(query)).Count(&report.Summary.PublishedExams).Error; err != nil {
		return report, err
	}
	if err := db.Table("assignment_submissions s").
		Joins("JOIN assignments a ON a.id=s.assignment_id").
		Joins("JOIN courses c ON c.id=a.course_id").
		Where("s.status='submitted'").
		Scopes(systemReportCourseScope(query)).Count(&report.Summary.PendingGrading).Error; err != nil {
		return report, err
	}
	if err := db.Table("exams e").Joins("JOIN courses c ON c.id=e.course_id").
		Select("CASE WHEN e.status='draft' THEN 'draft' WHEN e.status IN ('closed','archived') OR e.ends_at<=? THEN 'ended' WHEN e.starts_at>? THEN 'scheduled' ELSE 'running' END AS `key`, COUNT(*) AS count", query.Now, query.Now).
		Scopes(systemReportCourseScope(query)).Group("`key`").Scan(&report.ExamStates).Error; err != nil {
		return report, err
	}
	trend, err := querySystemReportActivity(db, query)
	if err != nil {
		return report, err
	}
	report.ActivityTrend = trend
	if report.MonthlyAccounts, err = querySystemReportMonthlyAccounts(db, query); err != nil {
		return report, err
	}
	if report.ContentStates, err = querySystemReportContentStates(db, query); err != nil {
		return report, err
	}
	if report.SubmissionStates, err = querySystemReportSubmissionStates(db, query); err != nil {
		return report, err
	}
	if report.ResultSummary, report.ScoreBands, err = querySystemReportResults(db, query); err != nil {
		return report, err
	}
	if report.Classes, err = querySystemReportClasses(db, query); err != nil {
		return report, err
	}
	if report.CourseActivity, err = querySystemReportCourseActivity(db, query); err != nil {
		return report, err
	}
	report.Courses, report.CourseMeta.Total, err = r.Reports(ctx, query.YearID, query.ClassID, query.Page, query.PageSize)
	if err != nil {
		return report, err
	}
	return report, nil
}

func systemReportScopeSQL(query SystemReportQuery) (string, []any) {
	filters := ""
	args := []any{}
	if query.YearID != "" {
		filters += " AND c.academic_year_id = ?"
		args = append(args, query.YearID)
	}
	if query.ClassID != "" {
		filters += " AND c.class_group_id = ?"
		args = append(args, query.ClassID)
	}
	return filters, args
}

func querySystemReportMonthlyAccounts(db *gorm.DB, query SystemReportQuery) ([]SystemReportMonthlyAccounts, error) {
	rows := []SystemReportMonthlyAccounts{}
	err := db.Raw(`SELECT DATE_FORMAT(DATE_ADD(created_at, INTERVAL 7 HOUR), '%Y-%m') AS month, COUNT(*) AS created
		FROM users WHERE created_at >= ? AND created_at < ? GROUP BY month ORDER BY month`, query.From, query.To).Scan(&rows).Error
	return rows, err
}

func querySystemReportContentStates(db *gorm.DB, query SystemReportQuery) ([]SystemReportContentState, error) {
	filters, filterArgs := systemReportScopeSQL(query)
	definitions := []struct {
		kind  string
		table string
		alias string
	}{
		{"materials", "course_materials", "m"},
		{"assignments", "assignments", "a"},
		{"practice_quizzes", "practice_quizzes", "q"},
	}
	selects := make([]string, 0, len(definitions))
	args := make([]any, 0, len(definitions)*len(filterArgs))
	for _, item := range definitions {
		selects = append(selects, "SELECT '"+item.kind+"' AS kind, "+item.alias+".status AS status, COUNT(*) AS count FROM "+item.table+" "+item.alias+" JOIN courses c ON c.id="+item.alias+".course_id WHERE 1=1"+filters+" GROUP BY "+item.alias+".status")
		args = append(args, filterArgs...)
	}
	rows := []SystemReportContentState{}
	err := db.Raw("SELECT kind,status,SUM(count) AS count FROM ("+strings.Join(selects, " UNION ALL ")+") content_states GROUP BY kind,status ORDER BY kind,status", args...).Scan(&rows).Error
	return rows, err
}

func querySystemReportSubmissionStates(db *gorm.DB, query SystemReportQuery) ([]SystemReportSubmissionState, error) {
	filters, filterArgs := systemReportScopeSQL(query)
	definitions := []struct {
		kind  string
		from  string
		alias string
	}{
		{"exam", "attempts a JOIN exams e ON e.id=a.exam_id JOIN courses c ON c.id=e.course_id", "a"},
		{"practice", "practice_quiz_attempts p JOIN courses c ON c.id=p.course_id", "p"},
		{"assignment", "assignment_submissions s JOIN assignments a ON a.id=s.assignment_id JOIN courses c ON c.id=a.course_id", "s"},
	}
	selects := make([]string, 0, len(definitions))
	args := make([]any, 0, len(definitions)*len(filterArgs))
	for _, item := range definitions {
		selects = append(selects, "SELECT '"+item.kind+"' AS kind, "+item.alias+".status AS status, COUNT(*) AS count FROM "+item.from+" WHERE 1=1"+filters+" GROUP BY "+item.alias+".status")
		args = append(args, filterArgs...)
	}
	rows := []SystemReportSubmissionState{}
	err := db.Raw("SELECT kind,status,SUM(count) AS count FROM ("+strings.Join(selects, " UNION ALL ")+") submission_states GROUP BY kind,status ORDER BY kind,status", args...).Scan(&rows).Error
	return rows, err
}

func querySystemReportResults(db *gorm.DB, query SystemReportQuery) (SystemReportResultSummary, []SystemReportScoreBand, error) {
	result := SystemReportResultSummary{}
	results := func() *gorm.DB {
		return db.Table("results r").Joins("JOIN exams e ON e.id=r.exam_id").Joins("JOIN courses c ON c.id=e.course_id").Where("r.status='published' AND r.max_score>0").Scopes(systemReportCourseScope(query))
	}
	if err := results().Select(`COUNT(*) AS total,
		SUM(CASE WHEN r.score / NULLIF(r.max_score,0) * 100 < COALESCE((SELECT passing_reference FROM school_settings WHERE id=1),0) THEN 1 ELSE 0 END) AS below_reference,
		AVG(r.score / NULLIF(r.max_score,0) * 100) AS average_score,
		COALESCE((SELECT passing_reference FROM school_settings WHERE id=1),0) AS passing_reference`).Scan(&result).Error; err != nil {
		return result, nil, err
	}
	result.MeetsReference = result.Total - result.BelowReference
	bands := []SystemReportScoreBand{}
	err := results().Select(`CASE
		WHEN r.score / NULLIF(r.max_score,0) * 100 < 60 THEN '0–59'
		WHEN r.score / NULLIF(r.max_score,0) * 100 < 70 THEN '60–69'
		WHEN r.score / NULLIF(r.max_score,0) * 100 < 80 THEN '70–79'
		WHEN r.score / NULLIF(r.max_score,0) * 100 < 90 THEN '80–89'
		ELSE '90–100' END AS band, COUNT(*) AS count`).Group("band").Scan(&bands).Error
	return result, bands, err
}

func querySystemReportClasses(db *gorm.DB, query SystemReportQuery) ([]SystemReportClassRow, error) {
	rows := []SystemReportClassRow{}
	statement := db.Table("class_groups g").Joins("JOIN academic_years y ON y.id=g.academic_year_id").Select(`g.id,g.name,y.name AS year_name,
		(SELECT COUNT(*) FROM users u WHERE u.class_group_id=g.id AND u.role='student' AND u.status='active') AS active_students,
		(SELECT COUNT(*) FROM courses c WHERE c.class_group_id=g.id AND c.academic_year_id=g.academic_year_id AND c.status='active') AS active_courses,
		(SELECT COUNT(*) FROM exams e JOIN courses c ON c.id=e.course_id WHERE c.class_group_id=g.id AND c.academic_year_id=g.academic_year_id AND e.status='published') AS published_exams,
		(SELECT COUNT(*) FROM attempts a JOIN exams e ON e.id=a.exam_id JOIN courses c ON c.id=e.course_id WHERE c.class_group_id=g.id AND c.academic_year_id=g.academic_year_id) AS exam_attempts,
		(SELECT AVG(r.score/NULLIF(r.max_score,0)*100) FROM results r JOIN exams e ON e.id=r.exam_id JOIN courses c ON c.id=e.course_id WHERE c.class_group_id=g.id AND c.academic_year_id=g.academic_year_id AND r.status='published' AND r.max_score>0) AS average_score`)
	if query.YearID != "" {
		statement = statement.Where("g.academic_year_id=?", query.YearID)
	}
	if query.ClassID != "" {
		statement = statement.Where("g.id=?", query.ClassID)
	}
	err := statement.Order("active_students DESC,y.starts_on DESC,g.name").Limit(12).Scan(&rows).Error
	return rows, err
}

func querySystemReportCourseActivity(db *gorm.DB, query SystemReportQuery) ([]SystemReportCourseActivity, error) {
	filters, filterArgs := systemReportScopeSQL(query)
	events := []struct {
		timestamp string
		from      string
	}{
		{"a.started_at", "attempts a JOIN exams e ON e.id=a.exam_id JOIN courses c ON c.id=e.course_id JOIN class_groups g ON g.id=c.class_group_id"},
		{"p.started_at", "practice_quiz_attempts p JOIN courses c ON c.id=p.course_id JOIN class_groups g ON g.id=c.class_group_id"},
		{"s.submitted_at", "assignment_submissions s JOIN assignments a ON a.id=s.assignment_id JOIN courses c ON c.id=a.course_id JOIN class_groups g ON g.id=c.class_group_id"},
		{"mp.completed_at", "material_progress mp JOIN course_materials m ON m.id=mp.material_id JOIN courses c ON c.id=m.course_id JOIN class_groups g ON g.id=c.class_group_id"},
	}
	selects := make([]string, 0, len(events))
	args := make([]any, 0, len(events)*(2+len(filterArgs)))
	for _, event := range events {
		selects = append(selects, "SELECT c.id,c.name AS name,g.name AS class_name,COUNT(*) AS activity_count FROM "+event.from+" WHERE "+event.timestamp+" >= ? AND "+event.timestamp+" < ?"+filters+" GROUP BY c.id,c.name,g.name")
		args = append(args, query.From, query.To)
		args = append(args, filterArgs...)
	}
	rows := []SystemReportCourseActivity{}
	statement := "SELECT id,name,class_name,SUM(activity_count) AS activity_count FROM (" + strings.Join(selects, " UNION ALL ") + ") course_events GROUP BY id,name,class_name ORDER BY activity_count DESC,name LIMIT 8"
	err := db.Raw(statement, args...).Scan(&rows).Error
	return rows, err
}

func systemReportCourseScope(query SystemReportQuery) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if query.YearID != "" {
			db = db.Where("c.academic_year_id = ?", query.YearID)
		}
		if query.ClassID != "" {
			db = db.Where("c.class_group_id = ?", query.ClassID)
		}
		return db
	}
}

func querySystemReportActivity(db *gorm.DB, query SystemReportQuery) ([]SystemReportActivityPoint, error) {
	events := []struct {
		key       string
		timestamp string
		from      string
	}{
		{"exam_attempts", "a.started_at", "attempts a JOIN exams e ON e.id=a.exam_id JOIN courses c ON c.id=e.course_id"},
		{"practice_attempts", "p.started_at", "practice_quiz_attempts p JOIN courses c ON c.id=p.course_id"},
		{"assignment_submissions", "s.submitted_at", "assignment_submissions s JOIN assignments a ON a.id=s.assignment_id JOIN courses c ON c.id=a.course_id"},
		{"material_completions", "mp.completed_at", "material_progress mp JOIN course_materials m ON m.id=mp.material_id JOIN courses c ON c.id=m.course_id"},
	}
	filters := ""
	filterArgs := []any{}
	if query.YearID != "" {
		filters += " AND c.academic_year_id = ?"
		filterArgs = append(filterArgs, query.YearID)
	}
	if query.ClassID != "" {
		filters += " AND c.class_group_id = ?"
		filterArgs = append(filterArgs, query.ClassID)
	}
	selects := make([]string, 0, len(events))
	args := make([]any, 0, len(events)*2*(2+len(filterArgs)))
	for _, event := range events {
		selects = append(selects, "SELECT DATE_FORMAT(DATE_ADD("+event.timestamp+", INTERVAL 7 HOUR), '%Y-%m') AS month, '"+event.key+"' AS activity, COUNT(*) AS count FROM "+event.from+" WHERE "+event.timestamp+" >= ? AND "+event.timestamp+" < ?"+filters+" GROUP BY month")
		args = append(args, query.From, query.To)
		args = append(args, filterArgs...)
	}
	statement := "SELECT month, activity, SUM(count) AS count FROM (" + strings.Join(selects, " UNION ALL ") + ") report_events GROUP BY month, activity ORDER BY month, activity"
	rows := []struct {
		Month    string `gorm:"column:month"`
		Activity string `gorm:"column:activity"`
		Count    int64  `gorm:"column:count"`
	}{}
	if err := db.Raw(statement, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	byMonth := map[string]SystemReportActivityPoint{}
	for _, row := range rows {
		point := byMonth[row.Month]
		point.Month = row.Month
		switch row.Activity {
		case "exam_attempts":
			point.ExamAttempts = row.Count
		case "practice_attempts":
			point.PracticeAttempts = row.Count
		case "assignment_submissions":
			point.AssignmentSubmissions = row.Count
		case "material_completions":
			point.MaterialCompletions = row.Count
		}
		byMonth[row.Month] = point
	}
	result := make([]SystemReportActivityPoint, 0, len(byMonth))
	for _, point := range byMonth {
		result = append(result, point)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Month < result[j].Month })
	return result, nil
}
