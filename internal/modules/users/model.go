package users

import "time"

type Role string

const (
	RoleSuperadmin Role = "superadmin"
	RolePrincipal  Role = "principal"
	RoleCurriculum Role = "curriculum"
	RoleAdmin      Role = "admin"
	RoleTeacher    Role = "teacher"
	RoleStudent    Role = "student"
)

type Status string

const (
	StatusActive   Status = "active"
	StatusInactive Status = "inactive"
)

type User struct {
	ID                 string  `gorm:"type:char(36);primaryKey"`
	Identifier         string  `gorm:"size:64;uniqueIndex;not null"`
	NIS                *string `gorm:"size:10;uniqueIndex:uq_users_nis"`
	NISN               *string `gorm:"size:10;uniqueIndex:uq_users_nisn"`
	FullName           string  `gorm:"size:160;not null"`
	Role               Role    `gorm:"size:20;not null"`
	Status             Status  `gorm:"size:20;not null"`
	PasswordHash       string  `gorm:"size:255;not null"`
	MustChangePassword bool
	ClassGroupID       *string `gorm:"type:char(36);index"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (User) TableName() string { return "users" }

func (u User) IsActive() bool { return u.Status == StatusActive }
