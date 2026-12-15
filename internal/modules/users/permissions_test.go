package users

import (
	"context"
	"lms-cn-api/internal/authz"
	"lms-cn-api/pkg/apperror"
	"testing"
)

func TestCreateRolePolicySeparatesAdminAndSuperadmin(t *testing.T) {
	creatableRoles := []Role{RolePrincipal, RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent}
	for _, test := range []struct {
		actor   Role
		allowed []Role
	}{
		{actor: RoleSuperadmin, allowed: creatableRoles},
		{actor: RolePrincipal, allowed: []Role{RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent}},
		{actor: RoleAdmin, allowed: []Role{RolePrincipal, RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent}},
	} {
		allowed := make(map[Role]bool, len(test.allowed))
		for _, role := range test.allowed {
			allowed[role] = true
		}
		for _, role := range append(append([]Role{}, creatableRoles...), RoleSuperadmin) {
			err := requireCreateRole(authz.Principal{Role: string(test.actor)}, role)
			if (err == nil) != allowed[role] {
				t.Errorf("actor %s create role %s: allowed=%v err=%v", test.actor, role, allowed[role], err)
			}
		}
	}
}

func TestCreateEndpointRejectsNonManagersBeforeRepository(t *testing.T) {
	service := NewService(nil)
	for _, actorRole := range []string{string(RoleCurriculum), string(RoleTeacher), string(RoleStudent)} {
		if _, err := service.Create(context.Background(), authz.Principal{Role: actorRole}, CreateRequest{
			Identifier: "synthetic.user", FullName: "Pengguna Sintetis", Role: RoleTeacher, TemporaryPassword: "synthetic-pass-2026",
		}); err == nil {
			t.Errorf("actor %s reached user creation", actorRole)
		}
	}
}

func TestAdministrativeTargetBoundary(t *testing.T) {
	for _, actor := range []Role{RoleSuperadmin, RolePrincipal, RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent} {
		for _, target := range []Role{RoleSuperadmin, RolePrincipal, RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent} {
			allowed := actor == RoleSuperadmin ||
				(actor == RolePrincipal && (target == RoleCurriculum || target == RoleAdmin || target == RoleTeacher || target == RoleStudent)) ||
				(actor == RoleAdmin && isAdminManagedRole(target))
			err := canManageTarget(
				authz.Principal{UserID: "synthetic-actor", Role: string(actor)},
				User{ID: "synthetic-target", Role: target},
			)
			if (err == nil) != allowed {
				t.Fatalf("actor %s target %s: allowed=%v err=%v", actor, target, allowed, err)
			}
		}
	}
}
func TestSensitiveActionsDenyBeforeDatabase(t *testing.T) {
	s := NewService(nil)
	ctx := context.Background()
	for _, role := range []string{"principal", "admin", "teacher", "student", "unknown"} {
		actor := authz.Principal{Role: role}
		if err := s.ChangeRole(ctx, actor, "target", ChangeRoleRequest{Role: RoleSuperadmin}); err == nil {
			t.Fatal("role escalation admitted")
		}
		if _, err := s.Sessions(ctx, actor, "target"); err == nil {
			t.Fatal("session inspection admitted")
		}
		if err := s.RevokeSessions(ctx, actor, "target"); err == nil {
			t.Fatal("session revocation admitted")
		}
	}
}

func TestUpdateValidationReturnsFieldErrors(t *testing.T) {
	err := validateUpdateRequest(string(RoleAdmin), UpdateRequest{
		FullName: " ", Identifier: "ab", Role: RoleSuperadmin,
		NewPassword: "short", Status: "paused",
	})
	app, ok := apperror.As(err)
	if !ok || app.Code != "VALIDATION_FAILED" {
		t.Fatalf("expected structured validation error, got %v", err)
	}
	for _, field := range []string{"full_name", "identifier", "role", "new_password", "status"} {
		if len(app.Fields[field]) == 0 {
			t.Errorf("expected a field message for %s", field)
		}
	}
}

func TestUpdateValidationAllowsOptionalPasswordAndManagedRoles(t *testing.T) {
	for _, role := range []Role{RoleTeacher, RoleStudent, RoleAdmin, RoleCurriculum, RolePrincipal} {
		request := UpdateRequest{FullName: "Pengguna Sintetis", Role: role}
		if role == RoleStudent {
			request.NIS, request.NISN = stringPointer("CN260099"), stringPointer("0260000099")
		} else {
			request.Identifier = "synthetic.user"
		}
		if err := validateUpdateRequest(string(RoleAdmin), request); err != nil {
			t.Errorf("admin role %s should be valid in the directory: %v", role, err)
		}
	}
	for _, role := range []Role{RoleSuperadmin} {
		if err := validateUpdateRequest(string(RoleAdmin), UpdateRequest{
			FullName: "Pengguna Sintetis", Identifier: "synthetic.user", Role: role,
		}); err == nil {
			t.Errorf("admin role %s should be rejected in the directory", role)
		}
	}
	studentUpdate := UpdateRequest{
		FullName: "Siswa Sintetis", Role: RoleStudent,
		NIS: stringPointer("CN260098"), NISN: stringPointer("0260000098"),
	}
	if err := validateUpdateRequest(string(RoleSuperadmin), studentUpdate); err != nil {
		t.Fatalf("existing student identity edit should remain valid: %v", err)
	}
	if err := validateUpdateRequest(string(RoleSuperadmin), UpdateRequest{
		FullName: "Pengguna Sintetis", Identifier: "synthetic.user", Role: RoleCurriculum,
	}); err == nil {
		t.Fatal("directory edit should not expand Superadmin's managed route scope")
	}
}

func TestStudentIdentityCreateAndUpdateValidation(t *testing.T) {
	student := CreateRequest{
		FullName: "Siswa Sintetis", Role: RoleStudent, NIS: "001234",
		NISN: "0123456789", TemporaryPassword: "Synthetic-password-2026",
	}
	if err := validateCreateRequest(student); err != nil {
		t.Fatalf("student identity should accept text values without a username: %v", err)
	}
	student.NIS = "12345678901"
	if err := validateCreateRequest(student); err == nil {
		t.Fatal("student NIS longer than ten characters should be rejected")
	}
	student.NIS = "001234"
	student.NISN = "12345678901"
	if err := validateCreateRequest(student); err == nil {
		t.Fatal("student NISN longer than ten characters should be rejected")
	}

	missingPair := UpdateRequest{NIS: stringPointer("001234")}
	if err := validateUpdateRequest(string(RoleAdmin), missingPair); err == nil {
		t.Fatal("student NIS and NISN must be updated together")
	}
	validPair := UpdateRequest{NIS: stringPointer("001234"), NISN: stringPointer("0123456789")}
	if err := validateUpdateRequest(string(RoleAdmin), validPair); err != nil {
		t.Fatalf("valid identity pair should be accepted: %v", err)
	}
}

func TestManagedAccountEditProtectsPrivilegedTargets(t *testing.T) {
	for _, role := range []Role{RoleTeacher, RoleStudent} {
		if err := requireManagedAccount(role); err != nil {
			t.Errorf("managed role %s was rejected: %v", role, err)
		}
	}
	for _, role := range []Role{RoleSuperadmin, RolePrincipal, RoleCurriculum, RoleAdmin} {
		if err := requireManagedAccount(role); err == nil {
			t.Errorf("non-directory role %s was accepted by the existing managed-account policy", role)
		}
	}
}

func TestAdminDirectoryCanManageOperationalRolesAndPrincipal(t *testing.T) {
	for _, role := range []Role{RoleTeacher, RoleStudent, RoleAdmin, RoleCurriculum, RolePrincipal} {
		if err := requireAdminManagedAccount(role); err != nil {
			t.Errorf("admin-managed role %s was rejected: %v", role, err)
		}
	}
	for _, role := range []Role{RoleSuperadmin} {
		if err := requireAdminManagedAccount(role); err == nil {
			t.Errorf("protected role %s was admitted to the admin directory", role)
		}
	}
}

func TestAdminCannotManageItsOwnAccount(t *testing.T) {
	actor := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	if err := canManageTarget(actor, User{ID: actor.UserID, Role: RoleAdmin}); err == nil {
		t.Fatal("admin self-management was admitted")
	}
}

func TestDeleteTargetBoundaryPreservesRoleMatrixAndSelfProtection(t *testing.T) {
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	for _, role := range []Role{RoleTeacher, RoleStudent, RoleAdmin, RoleCurriculum, RolePrincipal} {
		if err := canDeleteTarget(admin, User{ID: "synthetic-target", Role: role}); err != nil {
			t.Errorf("admin could not delete unlinked target role %s: %v", role, err)
		}
	}
	for _, role := range []Role{RoleSuperadmin} {
		if err := canDeleteTarget(admin, User{ID: "synthetic-target", Role: role}); err == nil {
			t.Errorf("admin could delete protected role %s", role)
		}
	}
	if err := canDeleteTarget(admin, User{ID: admin.UserID, Role: RoleAdmin}); err == nil {
		t.Fatal("self deletion was admitted")
	}
}

func TestManagedUserListScopeMatchesAdminAndSuperadminRoleMatrices(t *testing.T) {
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	for _, role := range []string{"", string(RoleTeacher), string(RoleStudent), string(RoleAdmin), string(RoleCurriculum), string(RolePrincipal)} {
		if err := authorizeUserListScope(admin, "managed", role); err != nil {
			t.Errorf("admin managed scope rejected role=%s: %v", role, err)
		}
	}
	for _, role := range []string{string(RoleSuperadmin)} {
		if err := authorizeUserListScope(admin, "managed", role); err == nil {
			t.Errorf("admin managed scope admitted role=%s", role)
		}
	}

	superadmin := authz.Principal{UserID: "synthetic-superadmin", Role: string(RoleSuperadmin)}
	for _, role := range []string{"", string(RoleTeacher), string(RoleStudent)} {
		if err := authorizeUserListScope(superadmin, "managed", role); err != nil {
			t.Errorf("superadmin managed scope rejected existing role=%s: %v", role, err)
		}
	}
	for _, role := range []string{string(RoleAdmin), string(RoleCurriculum), string(RolePrincipal), string(RoleSuperadmin)} {
		if err := authorizeUserListScope(superadmin, "managed", role); err == nil {
			t.Errorf("superadmin managed scope expanded to role=%s", role)
		}
	}

	principal := authz.Principal{UserID: "synthetic-principal", Role: string(RolePrincipal)}
	if err := authorizeUserListScope(principal, "managed", ""); err == nil {
		t.Fatal("managed user directory was extended to the principal")
	}
}

func TestUserClassFilterRequiresStudentRole(t *testing.T) {
	if err := validateUserClassFilter(string(RoleStudent), "synthetic-class-id"); err != nil {
		t.Fatalf("student class filter was rejected: %v", err)
	}
	if err := validateUserClassFilter(string(RoleStudent), ""); err != nil {
		t.Fatalf("empty class filter was rejected: %v", err)
	}
	for _, role := range []string{"", string(RoleTeacher), string(RoleAdmin), "teaching_staff"} {
		if err := validateUserClassFilter(role, "synthetic-class-id"); err == nil {
			t.Errorf("class filter was admitted for role %q", role)
		}
	}
}
