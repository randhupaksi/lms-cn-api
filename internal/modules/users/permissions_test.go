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
		{actor: RoleAdmin, allowed: []Role{RoleTeacher, RoleStudent}},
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
				(actor == RoleAdmin && (target == RoleTeacher || target == RoleStudent))
			err := canManageTarget(authz.Principal{Role: string(actor)}, User{Role: target})
			if (err == nil) != allowed {
				t.Fatalf("actor %s target %s", actor, target)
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
	err := validateUpdateRequest(UpdateRequest{
		FullName: " ", Identifier: "ab", Role: RolePrincipal,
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
	if err := validateUpdateRequest(UpdateRequest{
		FullName: "Guru Sintetis", Identifier: "synthetic.teacher", Role: RoleStudent,
	}); err != nil {
		t.Fatalf("empty optional password should be accepted: %v", err)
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
			t.Errorf("privileged role %s was accepted by the directory editor", role)
		}
	}
}

func TestDeleteTargetBoundaryPreservesAdminScope(t *testing.T) {
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	for _, role := range []Role{RoleTeacher, RoleStudent} {
		if err := canDeleteTarget(admin, User{ID: "synthetic-target", Role: role}); err != nil {
			t.Errorf("admin could not manage target role %s: %v", role, err)
		}
	}
	for _, role := range []Role{RoleSuperadmin, RolePrincipal, RoleCurriculum, RoleAdmin} {
		if err := canDeleteTarget(admin, User{ID: "synthetic-target", Role: role}); err == nil {
			t.Errorf("admin could delete privileged role %s", role)
		}
	}
	if err := canDeleteTarget(admin, User{ID: admin.UserID, Role: RoleTeacher}); err == nil {
		t.Fatal("self deletion was admitted")
	}
}

func TestManagedUserListScopeDoesNotExposePrivilegedRoles(t *testing.T) {
	for _, actor := range []authz.Principal{
		{UserID: "synthetic-admin", Role: string(RoleAdmin)},
		{UserID: "synthetic-superadmin", Role: string(RoleSuperadmin)},
	} {
		for _, role := range []string{"", string(RoleTeacher), string(RoleStudent)} {
			if err := authorizeUserListScope(actor, "managed", role); err != nil {
				t.Errorf("managed scope rejected actor=%s role=%s: %v", actor.Role, role, err)
			}
		}
		if err := authorizeUserListScope(actor, "managed", string(RoleAdmin)); err == nil {
			t.Errorf("managed scope admitted privileged role for actor=%s", actor.Role)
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
