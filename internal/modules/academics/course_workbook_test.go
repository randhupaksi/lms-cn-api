package academics

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"lms-cn-api/internal/authz"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

func TestCourseWorkbookTemplateProvidesCanonicalDropdowns(t *testing.T) {
	data, err := courseWorkbookTemplate(
		[]ClassGroup{{Name: "X DKV 1", AcademicYear: AcademicYear{Name: "2026/2027"}}},
		[]Subject{{Code: "MAT", Name: "Matematika"}},
		time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("create Course workbook template: %v", err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open Course workbook template: %v", err)
	}
	defer file.Close()

	if got := strings.Join(file.GetSheetList(), ","); got != "Panduan,Course,Referensi" {
		t.Fatalf("template sheets = %q", got)
	}
	for cell, want := range map[string]string{
		"A3": "Kelas (Tahun Ajaran · Kelas)",
		"B3": "Mata Pelajaran (Kode — Nama)",
		"A4": "",
	} {
		got, err := file.GetCellValue("Course", cell)
		if err != nil || got != want {
			t.Errorf("Course!%s = %q, %v; want %q", cell, got, err, want)
		}
	}
	if got, _ := file.GetCellValue("Referensi", "A2"); got != "2026/2027 · X DKV 1" {
		t.Errorf("class dropdown label = %q", got)
	}
	if got, _ := file.GetCellValue("Referensi", "C2"); got != "MAT — Matematika" {
		t.Errorf("subject dropdown label = %q", got)
	}
	visible, err := file.GetSheetVisible("Referensi")
	if err != nil || visible {
		t.Errorf("reference sheet should be hidden: visible=%v err=%v", visible, err)
	}
	validations, err := file.GetDataValidations("Course")
	if err != nil || len(validations) != 2 {
		t.Errorf("Course dropdown validations = %d, %v; want 2", len(validations), err)
	}
}

func TestCourseWorkbookParserRejectsDuplicateRows(t *testing.T) {
	data, err := courseWorkbookTemplate(
		[]ClassGroup{{Name: "X DKV 1", AcademicYear: AcademicYear{Name: "2026/2027"}}},
		[]Subject{{Code: "MAT", Name: "Matematika"}}, time.Now(),
	)
	if err != nil {
		t.Fatalf("create Course workbook template: %v", err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open Course workbook template: %v", err)
	}
	for _, row := range []int{4, 5} {
		if err := file.SetCellValue("Course", fmt.Sprintf("A%d", row), "2026/2027 · X DKV 1"); err != nil {
			t.Fatalf("set class row %d: %v", row, err)
		}
		if err := file.SetCellValue("Course", fmt.Sprintf("B%d", row), "MAT — Matematika"); err != nil {
			t.Fatalf("set subject row %d: %v", row, err)
		}
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		t.Fatalf("write Course workbook: %v", err)
	}
	file.Close()
	if _, err := parseCourseWorkbook(buffer.Bytes()); err == nil || !strings.Contains(err.Error(), "duplikat") {
		t.Fatalf("expected duplicate row validation, got %v", err)
	}
}

func TestCourseWorkbookServiceRejectsNonAcademicManagers(t *testing.T) {
	service := NewService(nil, nil)
	if _, err := service.CourseWorkbookTemplate(context.Background(), authz.Principal{Role: "teacher"}, "", ""); err == nil {
		t.Fatal("teacher must not download the Course template")
	}
	if _, err := service.ImportCourseWorkbook(context.Background(), authz.Principal{Role: "student"}, nil); err == nil {
		t.Fatal("student must not import Course workbook")
	}
}

func TestCourseWorkbookRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewHandler(nil).RegisterRoutes(engine.Group("/api/v1"))
	want := map[string]bool{
		"GET /api/v1/courses/workbook/template": false,
		"POST /api/v1/courses/workbook/import":  false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := want[key]; exists {
			want[key] = true
		}
	}
	for route, registered := range want {
		if !registered {
			t.Errorf("route %s was not registered", route)
		}
	}
}
