package database

import (
	"encoding/json"
	"gorm.io/gorm"
	"lms-cn-api/internal/modules/governance"
	"time"
)

func seedDemoGovernance(tx *gorm.DB, d demoDataset, now time.Time) error {
	var settings governance.Settings
	if err := tx.First(&settings, 1).Error; err != nil {
		return err
	}
	var historyCount int64
	if err := tx.Model(&governance.SettingChange{}).Where("id=?", seedID(900300)).Count(&historyCount).Error; err != nil {
		return err
	}
	if historyCount == 0 {
		snapshot, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		if err = tx.Create(&governance.SettingChange{ID: seedID(900300), ActorID: d.superadmin.ID, Version: settings.Version, Reason: "Konfigurasi awal profil dan layanan sekolah untuk lingkungan development.", Snapshot: snapshot, CreatedAt: now}).Error; err != nil {
			return err
		}
	}
	return nil
}
