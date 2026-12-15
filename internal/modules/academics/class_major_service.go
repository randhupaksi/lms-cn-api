package academics

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"

	"gorm.io/gorm"
)

func normalizeClassMajorFields(code, name string) (string, string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	name = strings.TrimSpace(name)
	fields := make(map[string][]string)
	if len(code) < 2 || len(code) > 16 {
		fields["code"] = []string{"Kode jurusan harus berisi 2–16 huruf atau angka."}
	} else {
		for _, character := range code {
			if (character < 'A' || character > 'Z') && (character < '0' || character > '9') {
				fields["code"] = []string{"Kode jurusan hanya boleh berisi huruf dan angka."}
				break
			}
		}
	}
	nameLength := utf8.RuneCountInString(name)
	if nameLength < 2 || nameLength > 120 {
		fields["name"] = []string{"Nama jurusan wajib berisi 2–120 karakter."}
	}
	if len(fields) > 0 {
		return "", "", apperror.WithFields(http.StatusUnprocessableEntity, "INVALID_CLASS_MAJOR", "Periksa kode dan nama jurusan.", fields)
	}
	return code, name, nil
}

func normalizeClassMajorID(raw string) (string, error) {
	id, err := recordid.Normalize(strings.TrimSpace(raw))
	if err != nil {
		return "", apperror.New(http.StatusUnprocessableEntity, "INVALID_CLASS_MAJOR_ID", "Pilih jurusan yang valid")
	}
	return id, nil
}

func mapClassMajorWriteError(err error) error {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return apperror.WithFields(http.StatusConflict, "CLASS_MAJOR_CODE_EXISTS", "Kode jurusan sudah digunakan.", map[string][]string{
			"code": {"Gunakan kode jurusan lain yang belum dipakai."},
		})
	}
	return apperror.Wrap(http.StatusInternalServerError, "CLASS_MAJOR_WRITE_FAILED", "Data jurusan belum dapat disimpan", err)
}

func (s *Service) ListClassMajors(ctx context.Context, actor authz.Principal) ([]ClassMajorResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return nil, err
	}
	values, err := s.repository.ListClassMajors(ctx)
	if err != nil {
		return nil, internalReadError(err)
	}
	result := make([]ClassMajorResponse, len(values))
	for index, value := range values {
		result[index] = toClassMajorResponse(value)
	}
	return result, nil
}

func (s *Service) CreateClassMajor(ctx context.Context, actor authz.Principal, request CreateClassMajorRequest) (ClassMajorResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassMajorResponse{}, err
	}
	code, name, err := normalizeClassMajorFields(request.Code, request.Name)
	if err != nil {
		return ClassMajorResponse{}, err
	}
	value := ClassMajor{ID: recordid.New(), Code: code, Name: name, IsActive: true}
	if err := s.repository.CreateClassMajor(ctx, &value); err != nil {
		return ClassMajorResponse{}, mapClassMajorWriteError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{
		ActorID: actor.UserID, Action: "class_major.created", EntityType: "class_major", EntityID: value.ID,
	})
	return toClassMajorResponse(value), nil
}

func (s *Service) UpdateClassMajor(ctx context.Context, actor authz.Principal, rawID string, request UpdateClassMajorRequest) (ClassMajorResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassMajorResponse{}, err
	}
	id, err := normalizeClassMajorID(rawID)
	if err != nil {
		return ClassMajorResponse{}, err
	}
	code, name, err := normalizeClassMajorFields(request.Code, request.Name)
	if err != nil {
		return ClassMajorResponse{}, err
	}
	value := ClassMajor{Code: code, Name: name}
	if request.IsActive != nil {
		value.IsActive = *request.IsActive
	}
	updated, err := s.repository.UpdateClassMajor(ctx, id, value, request.IsActive != nil)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ClassMajorResponse{}, apperror.New(http.StatusNotFound, "ACADEMIC_NOT_FOUND", "Jurusan tidak ditemukan")
		}
		return ClassMajorResponse{}, mapClassMajorWriteError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{
		ActorID: actor.UserID, Action: "class_major.updated", EntityType: "class_major", EntityID: id,
		Metadata: map[string]any{"is_active": updated.IsActive},
	})
	return toClassMajorResponse(updated), nil
}

func (s *Service) DeleteClassMajor(ctx context.Context, actor authz.Principal, rawID string) error {
	if err := requireAcademicManager(actor); err != nil {
		return err
	}
	id, err := normalizeClassMajorID(rawID)
	if err != nil {
		return err
	}
	if err := s.repository.DeleteClassMajor(ctx, id); err != nil {
		return mapDeleteError(err, "class_major")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{
		ActorID: actor.UserID, Action: "class_major.deleted", EntityType: "class_major", EntityID: id,
	})
	return nil
}
