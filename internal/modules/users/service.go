package users

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/recordid"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type Service struct {
	repository *Repository
}

func NewService(repository *Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) Create(ctx context.Context, actor authz.Principal, request CreateRequest) (Response, error) {
	if err := actor.RequireRole(string(RoleSuperadmin), string(RolePrincipal), string(RoleAdmin)); err != nil {
		return Response{}, err
	}
	if len(request.TemporaryPassword) > 72 {
		return Response{}, apperror.New(http.StatusUnprocessableEntity, "PASSWORD_TOO_LONG", "Password sementara maksimal 72 byte")
	}
	if err := requireCreateRole(actor, request.Role); err != nil {
		return Response{}, err
	}
	if err := validateCreateRequest(request); err != nil {
		return Response{}, err
	}
	userID := recordid.New()
	identifier := normalizeIdentifier(request.Identifier)
	var nis, nisn *string
	if request.Role == RoleStudent {
		cleanNIS, cleanNISN := strings.TrimSpace(request.NIS), strings.TrimSpace(request.NISN)
		nis, nisn = &cleanNIS, &cleanNISN
		// The required compatibility column is opaque; student login resolves
		// through NIS and never treats this value as a verified student number.
		identifier = "siswa." + strings.ReplaceAll(userID, "-", "")
	}
	classGroupID, err := validateClassAssignment(actor.Role, request.Role, request.ClassGroupID)
	if err != nil {
		return Response{}, err
	}
	if err := s.repository.validateClassGroupMajor(ctx, classGroupID, request.MajorID, false); err != nil {
		return Response{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(request.TemporaryPassword), bcrypt.DefaultCost)
	if err != nil {
		return Response{}, apperror.Wrap(http.StatusInternalServerError, "PASSWORD_HASH_FAILED", "Gagal menyiapkan credential", err)
	}
	user := User{
		ID: userID, Identifier: identifier, NIS: nis, NISN: nisn,
		FullName: strings.TrimSpace(request.FullName), Role: request.Role,
		Status: StatusActive, PasswordHash: string(hash), MustChangePassword: true,
	}
	if classGroupID != "" {
		user.ClassGroupID = &classGroupID
	}
	metadata := map[string]any{"role": user.Role}
	if user.ClassGroupID != nil {
		metadata["class_group_id"] = *user.ClassGroupID
	}
	if err := s.repository.CreateAudited(ctx, &user, audit.Record{ActorID: actor.UserID, Action: "user.created", EntityType: "user", EntityID: user.ID, Metadata: metadata}); err != nil {
		if errors.Is(err, ErrClassGroupNotFound) {
			return Response{}, invalidClassGroupAssignment("Pilih rombel yang berada dalam tahun ajaran aktif.")
		}
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			if request.Role == RoleStudent {
				if field, conflictErr := s.repository.StudentIdentityConflict(ctx, nis, nisn, ""); conflictErr == nil && field != "" {
					return Response{}, studentIdentityConflict(field)
				}
			}
			return Response{}, apperror.New(http.StatusConflict, "IDENTIFIER_EXISTS", "Identifier sudah digunakan")
		}
		return Response{}, apperror.Wrap(http.StatusInternalServerError, "USER_CREATE_FAILED", "Gagal membuat pengguna", err)
	}
	return toResponseForActor(user, actor.Role), nil
}

func requireCreateRole(actor authz.Principal, role Role) error {
	if role == RolePrincipal && actor.Role != string(RoleSuperadmin) && actor.Role != string(RoleAdmin) {
		return apperror.New(http.StatusForbidden, "ROLE_ASSIGNMENT_DENIED", "Aktor ini tidak dapat membuat akun kepala sekolah")
	}

	if role == RoleCurriculum && actor.Role != string(RoleSuperadmin) && actor.Role != string(RolePrincipal) && actor.Role != string(RoleAdmin) {
		return apperror.New(http.StatusForbidden, "ROLE_ASSIGNMENT_DENIED", "Akun guru kurikulum tidak dapat dibuat oleh aktor ini")
	}
	if role != RolePrincipal && role != RoleCurriculum && role != RoleAdmin && role != RoleTeacher && role != RoleStudent {
		return apperror.New(http.StatusUnprocessableEntity, "INVALID_CREATE_ROLE", "Role akun baru tidak valid")
	}
	return nil
}

func (s *Service) List(ctx context.Context, actor authz.Principal, page pagination.Request, search, role, scope, classGroupID string, includeClassGroups bool) ([]Response, int64, error) {
	if err := actor.RequireRole(string(RoleSuperadmin), string(RolePrincipal), string(RoleAdmin)); err != nil {
		return nil, 0, err
	}
	if err := authorizeUserListScope(actor, scope, role); err != nil {
		return nil, 0, err
	}
	if actor.Role == string(RolePrincipal) && role != "" && role != string(RoleCurriculum) && role != string(RoleAdmin) && role != string(RoleTeacher) && role != string(RoleStudent) {
		return nil, 0, apperror.New(http.StatusForbidden, "ROLE_ACCESS_DENIED", "Kepala sekolah hanya dapat melihat akun operasional sekolah")
	}
	if actor.Role == string(RoleAdmin) && role != "" && !isAdminManagedRole(Role(role)) {
		return nil, 0, apperror.New(http.StatusForbidden, "ROLE_ACCESS_DENIED", "Administrator hanya dapat melihat akun kepala sekolah, guru, siswa, admin, dan kurikulum")
	}
	if err := validateUserClassFilter(role, classGroupID); err != nil {
		return nil, 0, err
	}
	users, total, err := s.repository.List(ctx, page, search, role, Role(actor.Role), scope, classGroupID)
	if err != nil {
		return nil, 0, apperror.Wrap(http.StatusInternalServerError, "USERS_READ_FAILED", "Gagal memuat pengguna", err)
	}
	studentIDs := make([]string, 0, len(users))
	for _, user := range users {
		if user.Role == RoleStudent {
			studentIDs = append(studentIDs, user.ID)
		}
	}
	classGroupsByStudent := make(map[string][]StudentClassGroup)
	if includeClassGroups {
		classGroupsByStudent, err = s.repository.StudentClassGroups(ctx, studentIDs)
		if err != nil {
			return nil, 0, apperror.Wrap(http.StatusInternalServerError, "STUDENT_CLASSES_READ_FAILED", "Gagal memuat kelas siswa", err)
		}
	}
	result := make([]Response, len(users))
	for index, user := range users {
		result[index] = toResponseForActor(user, actor.Role)
		if user.Role == RoleStudent {
			result[index].ClassGroups = classGroupsByStudent[user.ID]
		}
	}
	return result, total, nil
}

func validateUserClassFilter(role, classGroupID string) error {
	if classGroupID != "" && role != string(RoleStudent) {
		return apperror.New(http.StatusBadRequest, "CLASS_FILTER_REQUIRES_STUDENTS", "Filter kelas hanya tersedia saat memuat akun siswa.")
	}
	return nil
}

func authorizeUserListScope(actor authz.Principal, scope, role string) error {
	if scope == "" {
		return nil
	}
	if scope != string(UserWorkbookManaged) {
		return apperror.New(http.StatusBadRequest, "USER_LIST_SCOPE_INVALID", "Cakupan daftar pengguna tidak valid.")
	}
	if actor.Role != string(RoleAdmin) && actor.Role != string(RoleSuperadmin) {
		return apperror.New(http.StatusForbidden, "USER_LIST_SCOPE_DENIED", "Cakupan direktori ini hanya tersedia untuk admin atau superadmin.")
	}
	if role == "" {
		return nil
	}
	allowed := isManagedRole(Role(role))
	if actor.Role == string(RoleAdmin) {
		allowed = isAdminManagedRole(Role(role))
	}
	if !allowed {
		return apperror.New(http.StatusForbidden, "USER_LIST_ROLE_DENIED", "Role tersebut tidak termasuk cakupan direktori untuk aktor ini.")
	}
	return nil
}

func (s *Service) Update(ctx context.Context, actor authz.Principal, id string, request UpdateRequest) (Response, error) {
	if err := actor.RequireRole(string(RoleSuperadmin), string(RolePrincipal), string(RoleAdmin)); err != nil {
		return Response{}, err
	}
	if err := validateUpdateRequest(string(actor.Role), request); err != nil {
		return Response{}, err
	}
	passwordHash := ""
	if request.NewPassword != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(request.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			return Response{}, apperror.Wrap(http.StatusInternalServerError, "PASSWORD_HASH_FAILED", "Gagal menyiapkan credential", err)
		}
		passwordHash = string(hash)
	}
	var result *User
	metadata := map[string]any{"status": request.Status}
	if request.NewPassword != "" {
		metadata["password_changed"] = true
	}
	revokeSessions := request.Status == StatusInactive || request.Role != "" || request.NewPassword != ""
	err := s.repository.Mutate(ctx, id, revokeSessions, func(repo *Repository, user *User) error {
		if err := canManageTarget(actor, *user); err != nil {
			return err
		}
		previousClassGroupID := ""
		if user.ClassGroupID != nil {
			previousClassGroupID = *user.ClassGroupID
		}
		if request.Role != "" || request.NewPassword != "" {
			var err error
			if actor.Role == string(RoleAdmin) {
				err = requireAdminManagedAccount(user.Role)
			} else {
				err = requireManagedAccount(user.Role)
			}
			if err != nil {
				return err
			}
		}
		if user.ID == actor.UserID && request.Status == StatusInactive {
			return apperror.New(http.StatusConflict, "SELF_DEACTIVATION_DENIED", "Akun sendiri tidak dapat dinonaktifkan")
		}
		if request.Identifier != "" {
			if request.Role == RoleStudent || (request.Role == "" && user.Role == RoleStudent) {
				return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Perbarui identitas siswa melalui NIS dan NISN.", map[string][]string{
					"identifier": {"Untuk akun siswa, gunakan NIS dan NISN."},
				})
			}
			user.Identifier = normalizeIdentifier(request.Identifier)
		}
		if request.FullName != "" {
			user.FullName = strings.TrimSpace(request.FullName)
		}
		if request.Role != "" && request.Role != user.Role {
			linked, err := repo.HasAcademicRecords(ctx, *user)
			if err != nil {
				return err
			}
			if linked {
				return apperror.WithFields(http.StatusConflict, "ACADEMIC_ROLE_LOCKED", "Akun masih memiliki relasi atau riwayat akademik. Gunakan akun terpisah untuk role baru.", map[string][]string{
					"role": {"Role tidak dapat diubah karena akun masih memiliki relasi atau riwayat akademik."},
				})
			}
			metadata["role_from"] = user.Role
			metadata["role_to"] = request.Role
			if request.Role == RoleStudent && (request.NIS == nil || request.NISN == nil) {
				return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Identitas siswa wajib dilengkapi.", map[string][]string{
					"nis":  {"NIS wajib diisi saat mengubah akun menjadi siswa."},
					"nisn": {"NISN wajib diisi saat mengubah akun menjadi siswa."},
				})
			}
			user.Role = request.Role
			if user.Role != RoleStudent {
				user.NIS, user.NISN = nil, nil
			}
		}
		if request.NIS != nil || request.NISN != nil {
			if user.Role != RoleStudent {
				return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "NIS dan NISN hanya berlaku untuk akun siswa.", map[string][]string{
					"nis":  {"NIS hanya berlaku untuk akun siswa."},
					"nisn": {"NISN hanya berlaku untuk akun siswa."},
				})
			}
			cleanNIS, cleanNISN := strings.TrimSpace(*request.NIS), strings.TrimSpace(*request.NISN)
			user.NIS, user.NISN = &cleanNIS, &cleanNISN
		}
		if request.ClassGroupID != nil {
			classGroupID := strings.TrimSpace(*request.ClassGroupID)
			if classGroupID != "" {
				if user.Role != RoleStudent {
					return invalidClassGroupAssignment("Penetapan kelas hanya berlaku untuk akun siswa.")
				}
				if classGroupID != previousClassGroupID {
					exists, err := repo.ClassGroupExists(ctx, classGroupID)
					if err != nil {
						return err
					}
					if !exists {
						return invalidClassGroupAssignment("Pilih rombel yang berada dalam tahun ajaran aktif.")
					}
				}
				user.ClassGroupID = &classGroupID
			} else {
				user.ClassGroupID = nil
			}
		}
		if strings.TrimSpace(request.MajorID) != "" && user.Role != RoleStudent {
			return invalidClassGroupMajorAssignment("Jurusan hanya digunakan untuk penempatan akun siswa.")
		}
		assignedClassGroupID := classGroupIDOrEmpty(user.ClassGroupID)
		if err := repo.validateClassGroupMajor(ctx, assignedClassGroupID, request.MajorID, assignedClassGroupID == previousClassGroupID); err != nil {
			return err
		}
		if user.Role != RoleStudent && user.ClassGroupID != nil {
			return apperror.WithFields(http.StatusConflict, "CLASS_ASSIGNMENT_ROLE_CONFLICT", "Lepaskan penetapan kelas siswa sebelum mengubah peran akun.", map[string][]string{
				"class_group_id": {"Kelas hanya dapat ditetapkan pada akun siswa. Pilih Tanpa kelas sebelum mengubah peran."},
			})
		}
		if request.ClassGroupID != nil {
			currentClassGroupID := ""
			if user.ClassGroupID != nil {
				currentClassGroupID = *user.ClassGroupID
			}
			if previousClassGroupID != currentClassGroupID {
				metadata["class_group_id_from"] = previousClassGroupID
				metadata["class_group_id_to"] = currentClassGroupID
			}
		}
		if passwordHash != "" {
			user.PasswordHash = passwordHash
			user.MustChangePassword = true
		}
		if request.Status != "" {
			user.Status = request.Status
		}
		if user.Role == RoleSuperadmin && user.Status == StatusInactive {
			if err := requireOtherSuperadmin(ctx, repo, user.ID); err != nil {
				return err
			}
		}
		result = user
		return nil
	}, audit.Record{ActorID: actor.UserID, Action: "user.updated", EntityType: "user", EntityID: id, Metadata: metadata})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			if field, conflictErr := s.repository.StudentIdentityConflict(ctx, request.NIS, request.NISN, id); conflictErr == nil && field != "" {
				return Response{}, studentIdentityConflict(field)
			}
			return Response{}, apperror.WithFields(http.StatusConflict, "IDENTIFIER_EXISTS", "Username sudah digunakan.", map[string][]string{
				"identifier": {"Username ini sudah digunakan."},
			})
		}
		if errors.Is(err, ErrClassGroupNotFound) {
			return Response{}, invalidClassGroupAssignment("Pilih rombel yang berada dalam tahun ajaran aktif.")
		}
		return Response{}, mutationError(err)
	}
	return toResponseForActor(*result, actor.Role), nil
}

func validateCreateRequest(request CreateRequest) error {
	fields := make(map[string][]string)
	fullName := strings.TrimSpace(request.FullName)
	if length := utf8.RuneCountInString(fullName); length < 2 || length > 160 {
		fields["full_name"] = append(fields["full_name"], "Nama lengkap wajib berisi 2–160 karakter.")
	}
	if request.Role == RoleStudent {
		for field, message := range studentIdentityErrors(strings.TrimSpace(request.NIS), strings.TrimSpace(request.NISN), true) {
			fields[field] = append(fields[field], message)
		}
		if strings.TrimSpace(request.Identifier) != "" {
			fields["identifier"] = append(fields["identifier"], "Akun siswa menggunakan NIS dan NISN, bukan username.")
		}
	} else {
		length := utf8.RuneCountInString(strings.TrimSpace(request.Identifier))
		if length < 3 || length > 64 {
			fields["identifier"] = append(fields["identifier"], "Username atau NIP wajib berisi 3–64 karakter.")
		}
		if strings.TrimSpace(request.NIS) != "" || strings.TrimSpace(request.NISN) != "" {
			if strings.TrimSpace(request.NIS) != "" {
				fields["nis"] = append(fields["nis"], "NIS hanya berlaku untuk akun siswa.")
			}
			if strings.TrimSpace(request.NISN) != "" {
				fields["nisn"] = append(fields["nisn"], "NISN hanya berlaku untuk akun siswa.")
			}
		}
		if strings.TrimSpace(request.MajorID) != "" {
			fields["major_id"] = append(fields["major_id"], "Jurusan hanya digunakan untuk penempatan akun siswa.")
		}
	}
	if utf8.RuneCountInString(request.TemporaryPassword) < 8 || len([]byte(request.TemporaryPassword)) > 72 {
		fields["temporary_password"] = append(fields["temporary_password"], "Password sementara harus berisi minimal 8 karakter dan maksimal 72 byte.")
	}
	if len(fields) > 0 {
		return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Periksa kembali data pengguna.", fields)
	}
	return nil
}

func studentIdentityErrors(nis, nisn string, required bool) map[string]string {
	errorsByField := make(map[string]string)
	if required && nis == "" {
		errorsByField["nis"] = "NIS wajib diisi."
	} else if utf8.RuneCountInString(nis) > 10 {
		errorsByField["nis"] = "NIS maksimal 10 karakter; nilainya tidak dipotong."
	}
	if required && nisn == "" {
		errorsByField["nisn"] = "NISN wajib diisi."
	} else if utf8.RuneCountInString(nisn) > 10 {
		errorsByField["nisn"] = "NISN maksimal 10 karakter; nilainya tidak dipotong."
	}
	return errorsByField
}

func studentIdentityConflict(field string) error {
	label := "NIS"
	if field == "nisn" {
		label = "NISN"
	}
	return apperror.WithFields(http.StatusConflict, strings.ToUpper(field)+"_EXISTS", label+" sudah digunakan oleh siswa lain.", map[string][]string{
		field: {label + " sudah digunakan oleh siswa lain."},
	})
}

func toResponseForActor(user User, actorRole string) Response {
	result := ToResponse(user)
	if user.Role == RoleStudent {
		result.NIS, result.NISN = user.NIS, user.NISN
	}
	if actorRole == string(RoleAdmin) || actorRole == string(RoleSuperadmin) {
		result.AssignedClassGroupID = user.ClassGroupID
	}
	return result
}

func validateUpdateRequest(actorRole string, request UpdateRequest) error {
	fields := make(map[string][]string)
	if request.FullName != "" {
		length := utf8.RuneCountInString(strings.TrimSpace(request.FullName))
		if length < 2 || length > 160 {
			fields["full_name"] = append(fields["full_name"], "Nama lengkap harus berisi 2–160 karakter.")
		}
	}
	if request.Identifier != "" {
		if request.Role == RoleStudent {
			fields["identifier"] = append(fields["identifier"], "Akun siswa menggunakan NIS dan NISN, bukan username.")
		} else {
			length := utf8.RuneCountInString(strings.TrimSpace(request.Identifier))
			if length < 3 || length > 64 {
				fields["identifier"] = append(fields["identifier"], "Username atau NIP harus berisi 3–64 karakter.")
			}
		}
	}
	if request.MajorID != "" && request.Role != "" && request.Role != RoleStudent {
		fields["major_id"] = append(fields["major_id"], "Jurusan hanya digunakan untuk penempatan akun siswa.")
	}
	if request.NIS != nil || request.NISN != nil {
		if request.NIS == nil || request.NISN == nil {
			fields["nis"] = append(fields["nis"], "NIS dan NISN harus diperbarui bersama.")
			fields["nisn"] = append(fields["nisn"], "NIS dan NISN harus diperbarui bersama.")
		} else {
			for field, message := range studentIdentityErrors(strings.TrimSpace(*request.NIS), strings.TrimSpace(*request.NISN), true) {
				fields[field] = append(fields[field], message)
			}
		}
		if request.Role != "" && request.Role != RoleStudent {
			fields["nis"] = append(fields["nis"], "NIS dan NISN hanya berlaku untuk akun siswa.")
			fields["nisn"] = append(fields["nisn"], "NIS dan NISN hanya berlaku untuk akun siswa.")
		}
	}
	if request.NewPassword != "" {
		if utf8.RuneCountInString(request.NewPassword) < 8 {
			fields["new_password"] = append(fields["new_password"], "Password baru minimal 8 karakter.")
		}
		if len([]byte(request.NewPassword)) > 72 {
			fields["new_password"] = append(fields["new_password"], "Password baru maksimal 72 byte.")
		}
	}
	if request.Role != "" && !directoryRoleAllowed(actorRole, request.Role) {
		fields["role"] = append(fields["role"], "Role yang dapat dikelola melalui formulir ini tidak valid untuk aktor Anda.")
	}
	if request.ClassGroupID != nil {
		if actorRole != string(RoleAdmin) && actorRole != string(RoleSuperadmin) {
			return apperror.New(http.StatusForbidden, "CLASS_ASSIGNMENT_DENIED", "Hanya admin atau superadmin dapat mengubah penetapan kelas siswa.")
		}
		classGroupID := strings.TrimSpace(*request.ClassGroupID)
		if classGroupID != "" {
			if _, err := recordid.Normalize(classGroupID); err != nil {
				fields["class_group_id"] = append(fields["class_group_id"], "Kelas yang dipilih tidak valid.")
			}
			if request.Role != "" && request.Role != RoleStudent {
				fields["class_group_id"] = append(fields["class_group_id"], "Penetapan kelas hanya dapat disimpan untuk peran siswa.")
			}
		}
	}
	if request.Status != "" && request.Status != StatusActive && request.Status != StatusInactive {
		fields["status"] = append(fields["status"], "Status akun tidak valid.")
	}
	if len(fields) > 0 {
		return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Periksa kembali data pengguna.", fields)
	}
	return nil
}

func isManagedRole(role Role) bool { return role == RoleTeacher || role == RoleStudent }

func validateClassAssignment(actorRole string, targetRole Role, rawClassGroupID string) (string, error) {
	classGroupID := strings.TrimSpace(rawClassGroupID)
	if classGroupID == "" {
		return "", nil
	}
	if actorRole != string(RoleAdmin) && actorRole != string(RoleSuperadmin) {
		return "", apperror.New(http.StatusForbidden, "CLASS_ASSIGNMENT_DENIED", "Hanya admin atau superadmin dapat menetapkan kelas siswa.")
	}
	if targetRole != RoleStudent {
		return "", invalidClassGroupAssignment("Penetapan kelas hanya dapat diberikan kepada akun siswa.")
	}
	compactClassGroupID, err := recordid.Normalize(classGroupID)
	if err != nil {
		return "", invalidClassGroupAssignment("Kelas yang dipilih tidak valid.")
	}
	return compactClassGroupID, nil
}

func invalidClassGroupAssignment(message string) error {
	return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Periksa kembali penetapan kelas.", map[string][]string{
		"class_group_id": {message},
	})
}

func invalidClassGroupMajorAssignment(message string) error {
	return apperror.WithFields(http.StatusUnprocessableEntity, "CLASS_GROUP_MAJOR_MISMATCH", "Jurusan harus sesuai dengan kelas yang dipilih.", map[string][]string{
		"major_id":       {message},
		"class_group_id": {message},
	})
}

func (r *Repository) validateClassGroupMajor(ctx context.Context, rawClassGroupID, rawMajorID string, allowInactiveMajor bool) error {
	majorID := strings.TrimSpace(rawMajorID)
	if majorID == "" {
		return nil
	}
	if strings.TrimSpace(rawClassGroupID) == "" {
		return invalidClassGroupMajorAssignment("Pilih kelas yang sesuai dengan jurusan, atau hapus pilihan jurusan.")
	}
	majorID, err := recordid.Normalize(majorID)
	if err != nil {
		return apperror.WithFields(http.StatusUnprocessableEntity, "CLASS_GROUP_MAJOR_MISMATCH", "Jurusan yang dipilih tidak valid.", map[string][]string{
			"major_id": {"Pilih jurusan yang tersedia."},
		})
	}
	matches, err := r.ClassGroupMatchesMajor(ctx, strings.TrimSpace(rawClassGroupID), majorID, allowInactiveMajor)
	if err != nil {
		return apperror.Wrap(http.StatusInternalServerError, "CLASS_GROUP_MAJOR_CHECK_FAILED", "Kesesuaian jurusan dan kelas belum dapat diperiksa", err)
	}
	if !matches {
		return invalidClassGroupMajorAssignment("Pilih jurusan yang benar-benar dimiliki oleh kelas tersebut. Jurusan nonaktif hanya dapat dipertahankan pada penempatan yang sudah ada.")
	}
	return nil
}

func classGroupIDOrEmpty(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

func isAdminManagedRole(role Role) bool {
	return isManagedRole(role) || role == RoleAdmin || role == RoleCurriculum || role == RolePrincipal
}

func directoryRoleAllowed(actorRole string, role Role) bool {
	if actorRole == string(RoleAdmin) {
		return isAdminManagedRole(role)
	}
	return isManagedRole(role)
}

func requireManagedAccount(role Role) error {
	if !isManagedRole(role) {
		return apperror.New(http.StatusForbidden, "MANAGED_ACCOUNT_EDIT_DENIED", "Formulir ini hanya dapat mengubah kata sandi atau role akun guru dan siswa.")
	}
	return nil
}

func requireAdminManagedAccount(role Role) error {
	if !isAdminManagedRole(role) {
		return apperror.New(http.StatusForbidden, "ADMIN_MANAGED_ACCOUNT_EDIT_DENIED", "Direktori admin hanya dapat mengubah akun kepala sekolah, guru, siswa, admin, dan kurikulum.")
	}
	return nil
}

func canDeleteTarget(actor authz.Principal, target User) error {
	if target.ID == actor.UserID {
		return apperror.New(http.StatusConflict, "SELF_DELETION_DENIED", "Akun sendiri tidak dapat dihapus")
	}
	if err := canManageTarget(actor, target); err != nil {
		return err
	}
	if actor.Role == string(RoleAdmin) && isAdminManagedRole(target.Role) {
		return nil
	}
	if !isManagedRole(target.Role) {
		return apperror.New(http.StatusForbidden, "USER_DELETE_SCOPE_DENIED", "Dari direktori ini, akun target tidak dapat dihapus")
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, actor authz.Principal, id string) error {
	if err := actor.RequireRole(string(RoleSuperadmin), string(RolePrincipal), string(RoleAdmin)); err != nil {
		return err
	}
	err := s.repository.DeleteUnlinked(ctx, id, func(target User) error {
		return canDeleteTarget(actor, target)
	}, audit.Record{ActorID: actor.UserID, Action: "user.deleted", EntityType: "user", EntityID: id})
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "USER_NOT_FOUND", "Pengguna tidak ditemukan")
	}
	if errors.Is(err, ErrAcademicRecords) || errors.Is(err, gorm.ErrForeignKeyViolated) {
		return apperror.New(http.StatusConflict, "USER_HAS_LINKED_RECORDS", "Pengguna masih memiliki relasi atau riwayat akademik sehingga tidak dapat dihapus. Nonaktifkan akun agar riwayat tetap tersimpan.")
	}
	var app *apperror.Error
	if errors.As(err, &app) {
		return err
	}
	return apperror.Wrap(http.StatusInternalServerError, "USER_DELETE_FAILED", "Pengguna belum dapat dihapus. Periksa kembali status dan relasi akun.", err)
}

func (s *Service) ResetCredential(ctx context.Context, actor authz.Principal, id string, request ResetCredentialRequest) error {
	if err := actor.RequireRole(string(RoleSuperadmin), string(RolePrincipal), string(RoleAdmin)); err != nil {
		return err
	}
	user, err := s.repository.FindByID(ctx, id)
	if err != nil {
		return mapUserError(err)
	}
	if err := canManageTarget(actor, user); err != nil {
		return err
	}
	if len(request.TemporaryPassword) > 72 {
		return apperror.New(http.StatusUnprocessableEntity, "PASSWORD_TOO_LONG", "Password sementara maksimal 72 byte")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(request.TemporaryPassword), bcrypt.DefaultCost)
	if err != nil {
		return apperror.Wrap(http.StatusInternalServerError, "PASSWORD_HASH_FAILED", "Gagal menyiapkan credential", err)
	}
	err = s.repository.Mutate(ctx, id, true, func(_ *Repository, target *User) error {
		if err := canManageTarget(actor, *target); err != nil {
			return err
		}
		target.PasswordHash = string(hash)
		target.MustChangePassword = true
		return nil
	}, audit.Record{ActorID: actor.UserID, Action: "user.credential_reset", EntityType: "user", EntityID: id})
	if err != nil {
		return mutationError(err)
	}
	return nil
}

func canManageTarget(actor authz.Principal, target User) error {
	if actor.Role == string(RoleAdmin) && target.ID == actor.UserID {
		return apperror.New(http.StatusForbidden, "SELF_ACCOUNT_MANAGEMENT_DENIED", "Akun sendiri tidak dapat dikelola melalui direktori pengguna")
	}
	if actor.Role == string(RoleSuperadmin) ||
		(actor.Role == string(RolePrincipal) && (target.Role == RoleCurriculum || target.Role == RoleAdmin || target.Role == RoleTeacher || target.Role == RoleStudent)) ||
		(actor.Role == string(RoleAdmin) && isAdminManagedRole(target.Role)) {
		return nil
	}
	return apperror.New(http.StatusForbidden, "PRIVILEGED_ACCOUNT_PROTECTED", "Akun ini tidak dapat dikelola oleh aktor saat ini")
}

func requireOtherSuperadmin(ctx context.Context, repo *Repository, id string) error {
	count, err := repo.OtherActiveSuperadmins(ctx, id)
	if err != nil {
		return err
	}
	if count == 0 {
		return apperror.New(http.StatusConflict, "LAST_SUPERADMIN_PROTECTED", "Minimal satu superadmin aktif harus tetap tersedia")
	}
	return nil
}

func mutationError(err error) error {
	var app *apperror.Error
	if errors.As(err, &app) {
		return err
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return apperror.New(http.StatusConflict, "IDENTIFIER_EXISTS", "Identifier sudah digunakan")
	}
	return mapUserError(err)
}

func (s *Service) ChangeRole(ctx context.Context, actor authz.Principal, id string, request ChangeRoleRequest) error {
	if err := actor.RequireRole(string(RoleSuperadmin)); err != nil {
		return err
	}
	if actor.UserID == id {
		return apperror.New(http.StatusConflict, "SELF_ROLE_CHANGE_DENIED", "Role akun sendiri tidak dapat diubah")
	}
	if len([]rune(strings.TrimSpace(request.Reason))) < 10 {
		return apperror.New(422, "ROLE_REASON_REQUIRED", "Alasan perubahan minimal 10 karakter")
	}
	if request.Role == RoleStudent {
		fields := studentIdentityErrors(strings.TrimSpace(request.NIS), strings.TrimSpace(request.NISN), true)
		if len(fields) > 0 {
			messages := make(map[string][]string, len(fields))
			for field, message := range fields {
				messages[field] = []string{message}
			}
			return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Identitas siswa wajib dilengkapi.", messages)
		}
	} else if strings.TrimSpace(request.NIS) != "" || strings.TrimSpace(request.NISN) != "" {
		return apperror.WithFields(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "NIS dan NISN hanya berlaku untuk akun siswa.", map[string][]string{
			"nis":  {"NIS dan NISN hanya berlaku untuk akun siswa."},
			"nisn": {"NIS dan NISN hanya berlaku untuk akun siswa."},
		})
	}
	current, err := s.repository.FindByID(ctx, actor.UserID)
	if err != nil || current.Role != RoleSuperadmin || !current.IsActive() || bcrypt.CompareHashAndPassword([]byte(current.PasswordHash), []byte(request.CurrentPassword)) != nil {
		return apperror.New(http.StatusForbidden, "REAUTHENTICATION_FAILED", "Konfirmasi kata sandi tidak sesuai")
	}
	meta := map[string]any{"to": request.Role, "reason": strings.TrimSpace(request.Reason)}
	err = s.repository.Mutate(ctx, id, true, func(repo *Repository, user *User) error {
		meta["from"] = user.Role
		if user.Role == request.Role {
			return apperror.New(http.StatusConflict, "ROLE_UNCHANGED", "Role pengguna belum berubah")
		}
		if request.Role != RoleStudent && user.ClassGroupID != nil {
			return apperror.New(http.StatusConflict, "CLASS_ASSIGNMENT_ROLE_CONFLICT", "Lepaskan penetapan kelas siswa sebelum mengubah peran akun.")
		}
		if user.Role == RoleSuperadmin {
			if err := requireOtherSuperadmin(ctx, repo, id); err != nil {
				return err
			}
		}
		linked, err := repo.HasAcademicRecords(ctx, *user)
		if err != nil {
			return err
		}
		if linked {
			return apperror.New(http.StatusConflict, "ACADEMIC_ROLE_LOCKED", "Akun masih memiliki relasi atau riwayat akademik. Gunakan akun terpisah untuk role baru.")
		}
		user.Role = request.Role
		if request.Role == RoleStudent {
			nis, nisn := strings.TrimSpace(request.NIS), strings.TrimSpace(request.NISN)
			user.NIS, user.NISN = &nis, &nisn
		} else {
			user.NIS, user.NISN = nil, nil
		}
		return nil
	}, audit.Record{ActorID: actor.UserID, Action: "user.role_changed", EntityType: "user", EntityID: id, Metadata: meta})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) && request.Role == RoleStudent {
			nis, nisn := strings.TrimSpace(request.NIS), strings.TrimSpace(request.NISN)
			if field, conflictErr := s.repository.StudentIdentityConflict(ctx, &nis, &nisn, id); conflictErr == nil && field != "" {
				return studentIdentityConflict(field)
			}
		}
		return mutationError(err)
	}
	return nil
}

func (s *Service) Sessions(ctx context.Context, actor authz.Principal, id string) ([]SessionResponse, error) {
	if err := actor.RequireRole(string(RoleSuperadmin)); err != nil {
		return nil, err
	}
	if _, err := s.repository.FindByID(ctx, id); err != nil {
		return nil, mapUserError(err)
	}
	rows, err := s.repository.Sessions(ctx, id)
	if err != nil {
		return nil, mapUserError(err)
	}
	return rows, nil
}

func (s *Service) RevokeSessions(ctx context.Context, actor authz.Principal, id string) error {
	if err := actor.RequireRole(string(RoleSuperadmin)); err != nil {
		return err
	}
	err := s.repository.Mutate(ctx, id, true, func(_ *Repository, _ *User) error { return nil }, audit.Record{ActorID: actor.UserID, Action: "user.sessions_revoked", EntityType: "user", EntityID: id})
	if err != nil {
		return mutationError(err)
	}
	return nil
}

func mapUserError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "USER_NOT_FOUND", "Pengguna tidak ditemukan")
	}
	return apperror.Wrap(http.StatusInternalServerError, "USER_READ_FAILED", "Gagal memuat pengguna", err)
}
