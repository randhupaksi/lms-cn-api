package users

import "time"

type CreateRequest struct {
	Identifier        string `json:"identifier,omitempty"`
	NIS               string `json:"nis,omitempty"`
	NISN              string `json:"nisn,omitempty"`
	FullName          string `json:"full_name" binding:"required,min=2,max=160"`
	Role              Role   `json:"role" binding:"required,oneof=principal curriculum admin teacher student"`
	TemporaryPassword string `json:"temporary_password" binding:"required,min=8,max=72"`
	ClassGroupID      string `json:"class_group_id"`
	// MajorID is a validation hint for student placement forms. The class group
	// remains the only persisted source of the student's academic placement.
	MajorID string `json:"major_id,omitempty"`
}

type UpdateRequest struct {
	Identifier   string  `json:"identifier" binding:"omitempty"`
	NIS          *string `json:"nis"`
	NISN         *string `json:"nisn"`
	FullName     string  `json:"full_name" binding:"omitempty"`
	Role         Role    `json:"role" binding:"omitempty"`
	NewPassword  string  `json:"new_password" binding:"omitempty"`
	Status       Status  `json:"status" binding:"omitempty"`
	ClassGroupID *string `json:"class_group_id"`
	// MajorID is accepted only to validate the selected class group; it is not persisted.
	MajorID string `json:"major_id,omitempty"`
}

type ResetCredentialRequest struct {
	TemporaryPassword string `json:"temporary_password" binding:"required,min=8,max=72"`
}

type ChangeRoleRequest struct {
	Role            Role   `json:"role" binding:"required,oneof=superadmin principal curriculum admin teacher student"`
	NIS             string `json:"nis,omitempty"`
	NISN            string `json:"nisn,omitempty"`
	Reason          string `json:"reason" binding:"required,min=10,max=500"`
	CurrentPassword string `json:"current_password" binding:"required,max=72"`
}

type SessionResponse struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type StudentClassGroup struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	GradeLevel       int    `json:"grade_level"`
	AcademicYearName string `json:"academic_year_name"`
}

type Response struct {
	ID                   string              `json:"id"`
	Identifier           string              `json:"identifier"`
	NIS                  *string             `json:"nis,omitempty"`
	NISN                 *string             `json:"nisn,omitempty"`
	FullName             string              `json:"full_name"`
	Role                 Role                `json:"role"`
	Status               Status              `json:"status"`
	MustChangePassword   bool                `json:"must_change_password"`
	ClassGroups          []StudentClassGroup `json:"class_groups,omitempty"`
	AssignedClassGroupID *string             `json:"assigned_class_group_id,omitempty"`
	CreatedAt            time.Time           `json:"created_at"`
	UpdatedAt            time.Time           `json:"updated_at"`
}

func ToResponse(user User) Response {
	identifier := user.Identifier
	if user.Role == RoleStudent && user.NIS != nil {
		identifier = ""
	}
	return Response{
		ID: user.ID, Identifier: identifier, FullName: user.FullName,
		Role: user.Role, Status: user.Status, MustChangePassword: user.MustChangePassword,
		CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt,
	}
}

// ToSelfResponse may include a student's own NIS/NISN. General roster
// responses deliberately use ToResponse so these identifiers stay private.
func ToSelfResponse(user User) Response {
	response := ToResponse(user)
	if user.Role == RoleStudent {
		response.NIS, response.NISN = user.NIS, user.NISN
	}
	return response
}
