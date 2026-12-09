package governance

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/pkg/apperror"
)

func (r *Repository) SaveSettings(ctx context.Context, value Settings, actorID, reason string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current Settings
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, 1).Error; err != nil {
			return err
		}
		if current.Version != value.Version {
			return apperror.New(409, "STALE_SETTINGS", "Pengaturan telah berubah. Muat ulang sebelum menyimpan.")
		}
		value.Version++
		value.ID = 1
		if err := tx.Save(&value).Error; err != nil {
			return err
		}
		snapshot, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if err = tx.Create(&SettingChange{ID: uuid.NewString(), ActorID: actorID, Version: value.Version, Reason: reason, Snapshot: snapshot, CreatedAt: value.UpdatedAt}).Error; err != nil {
			return err
		}
		return audit.NewService(tx).Record(ctx, audit.Record{ActorID: actorID, Action: "school.settings_updated", EntityType: "school_settings", Metadata: map[string]any{"version": value.Version, "reason": reason}})
	})
}
