package users

import (
	"context"
	"testing"

	"lms-cn-api/pkg/apperror"
)

func TestCreateRequestKeepsMajorAsStudentPlacementContext(t *testing.T) {
	err := validateCreateRequest(CreateRequest{
		Identifier: "teacher.demo", FullName: "Guru Demo", Role: RoleTeacher,
		TemporaryPassword: "synthetic-password", MajorID: "synthetic-major",
	})
	appErr, ok := apperror.As(err)
	if !ok || appErr.Code != "VALIDATION_FAILED" {
		t.Fatalf("non-student major hint should be rejected, got %#v", err)
	}
}

func TestMajorSelectionCannotExistWithoutClassPlacement(t *testing.T) {
	repository := NewRepository(nil)
	err := repository.validateClassGroupMajor(context.Background(), "", "11111111-1111-4111-8111-111111111111", false)
	appErr, ok := apperror.As(err)
	if !ok || appErr.Status != 422 || appErr.Code != "CLASS_GROUP_MAJOR_MISMATCH" {
		t.Fatalf("major context without class placement should be rejected, got %#v", err)
	}
}

func TestMajorSelectionValidatesIdentifiersBeforeRepositoryLookup(t *testing.T) {
	repository := NewRepository(nil)
	err := repository.validateClassGroupMajor(context.Background(), "class-id", "not-a-record-id", false)
	appErr, ok := apperror.As(err)
	if !ok || appErr.Status != 422 || appErr.Code != "CLASS_GROUP_MAJOR_MISMATCH" {
		t.Fatalf("invalid major identifier should be rejected, got %#v", err)
	}
}
