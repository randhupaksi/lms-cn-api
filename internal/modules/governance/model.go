package governance

import (
	"encoding/json"
	"time"
)

type Settings struct {
	ID               int       `json:"-"`
	SchoolName       string    `json:"school_name"`
	Motto            string    `json:"motto"`
	ContactEmail     string    `json:"contact_email"`
	SupportMessage   string    `json:"support_message"`
	PassingReference float64   `json:"passing_reference"`
	Version          int       `json:"version"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (Settings) TableName() string { return "school_settings" }

type SettingChange struct {
	ID        string          `json:"id"`
	ActorID   string          `json:"-"`
	Version   int             `json:"version"`
	Reason    string          `json:"reason"`
	Snapshot  json.RawMessage `json:"snapshot"`
	CreatedAt time.Time       `json:"created_at"`
}

func (SettingChange) TableName() string { return "school_setting_changes" }
