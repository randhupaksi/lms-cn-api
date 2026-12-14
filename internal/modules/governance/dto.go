package governance

import "time"

type SettingsInput struct {
	SchoolName       string  `json:"school_name" binding:"required,min=2,max=160"`
	Motto            string  `json:"motto" binding:"max=255"`
	ContactEmail     string  `json:"contact_email" binding:"omitempty,email,max=160"`
	SupportMessage   string  `json:"support_message" binding:"max=1000"`
	PassingReference float64 `json:"passing_reference" binding:"gte=0,lte=100"`
	Version          int     `json:"version" binding:"required,min=1"`
	Reason           string  `json:"reason" binding:"required,min=10,max=500"`
}
type AgendaItem struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Category string    `json:"category"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}
type ExamReadiness struct {
	ID                   string    `json:"id"`
	Title                string    `json:"title"`
	CourseID             string    `json:"course_id"`
	CourseName           string    `json:"course_name"`
	ClassName            string    `json:"class_name"`
	Status               string    `json:"status"`
	StartsAt             time.Time `json:"starts_at"`
	EndsAt               time.Time `json:"ends_at"`
	DurationMinutes      int       `json:"duration_minutes"`
	QuestionCount        int64     `json:"question_count"`
	ParticipantCount     int64     `json:"participant_count"`
	InactiveParticipants int64     `json:"inactive_participants"`
	TeacherCount         int64     `json:"teacher_count"`
	AttemptCount         int64     `json:"attempt_count"`
	ConflictCount        int64     `json:"conflict_count"`
	Issues               []string  `json:"issues" gorm:"-"`
	Lifecycle            string    `json:"lifecycle" gorm:"-"`
}
type RoleCount struct {
	Role     string `json:"role"`
	Active   int64  `json:"active"`
	Inactive int64  `json:"inactive"`
}
type Overview struct {
	GeneratedAt    time.Time       `json:"generated_at"`
	Roles          []RoleCount     `json:"roles" gorm:"-"`
	Courses        int64           `json:"courses"`
	Classes        int64           `json:"classes"`
	ActiveAttempts int64           `json:"active_attempts"`
	DraftResults   int64           `json:"draft_results"`
	Exams          []ExamReadiness `json:"exams" gorm:"-"`
	ExamStates     []StateCount    `json:"exam_states" gorm:"-"`
	Quality        []QualityGroup  `json:"quality" gorm:"-"`
	Agenda         []AgendaItem    `json:"agenda" gorm:"-"`
}
type Finding struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type QualityGroup struct {
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Count       int64     `json:"count"`
	Samples     []Finding `json:"samples"`
}
type CourseReport struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	ClassName         string   `json:"class_name"`
	YearName          string   `json:"year_name"`
	Students          int64    `json:"students"`
	Teachers          int64    `json:"teachers"`
	Exams             int64    `json:"exams"`
	SubmittedAttempts int64    `json:"submitted_attempts"`
	PublishedResults  int64    `json:"published_results"`
	AverageScore      *float64 `json:"average_score"`
	BelowReference    int64    `json:"below_reference"`
	PassingReference  float64  `json:"passing_reference"`
	Assignments       int64    `json:"assignments"`
	PendingGrading    int64    `json:"pending_grading"`
}

type SystemReportQuery struct {
	Now      time.Time
	From     time.Time
	To       time.Time
	YearID   string
	ClassID  string
	Page     int
	PageSize int
}

type SystemReportPeriod struct {
	Months    int    `json:"months"`
	FromMonth string `json:"from_month"`
	ToMonth   string `json:"to_month"`
}

type SystemReportSummary struct {
	ActiveUsers    int64 `json:"active_users"`
	InactiveUsers  int64 `json:"inactive_users"`
	ActiveCourses  int64 `json:"active_courses"`
	PublishedExams int64 `json:"published_exams"`
	PendingGrading int64 `json:"pending_grading"`
}

type SystemReportActivityPoint struct {
	Month                 string `json:"month"`
	ExamAttempts          int64  `json:"exam_attempts"`
	PracticeAttempts      int64  `json:"practice_attempts"`
	AssignmentSubmissions int64  `json:"assignment_submissions"`
	MaterialCompletions   int64  `json:"material_completions"`
}

type SystemReportMonthlyAccounts struct {
	Month   string `json:"month"`
	Created int64  `json:"created"`
}

type SystemReportContentState struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type SystemReportSubmissionState struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type SystemReportResultSummary struct {
	Total            int64    `json:"total"`
	BelowReference   int64    `json:"below_reference"`
	MeetsReference   int64    `json:"meets_reference"`
	PassingReference float64  `json:"passing_reference"`
	AverageScore     *float64 `json:"average_score"`
}

type SystemReportScoreBand struct {
	Band  string `json:"band"`
	Count int64  `json:"count"`
}

type SystemReportClassRow struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	YearName       string   `json:"year_name"`
	ActiveStudents int64    `json:"active_students"`
	ActiveCourses  int64    `json:"active_courses"`
	PublishedExams int64    `json:"published_exams"`
	ExamAttempts   int64    `json:"exam_attempts"`
	AverageScore   *float64 `json:"average_score"`
}

type SystemReportCourseActivity struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ClassName     string `json:"class_name"`
	ActivityCount int64  `json:"activity_count"`
}

type SystemReportCourseMeta struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"page_size"`
	Total      int64 `json:"total"`
	TotalPages int   `json:"total_pages"`
}

type SystemReport struct {
	GeneratedAt      time.Time                     `json:"generated_at"`
	Period           SystemReportPeriod            `json:"period"`
	Summary          SystemReportSummary           `json:"summary"`
	RoleCounts       []RoleCount                   `json:"role_counts"`
	ExamStates       []StateCount                  `json:"exam_states"`
	ActivityTrend    []SystemReportActivityPoint   `json:"activity_trend"`
	MonthlyAccounts  []SystemReportMonthlyAccounts `json:"monthly_accounts"`
	ContentStates    []SystemReportContentState    `json:"content_states"`
	SubmissionStates []SystemReportSubmissionState `json:"submission_states"`
	ResultSummary    SystemReportResultSummary     `json:"result_summary"`
	ScoreBands       []SystemReportScoreBand       `json:"score_bands"`
	Classes          []SystemReportClassRow        `json:"classes"`
	CourseActivity   []SystemReportCourseActivity  `json:"course_activity"`
	Courses          []CourseReport                `json:"courses"`
	CourseMeta       SystemReportCourseMeta        `json:"course_meta"`
}
