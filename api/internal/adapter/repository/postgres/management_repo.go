package postgres

import (
	"context"

	"gorm.io/gorm"
)

// ManagementRepository answers whether a user creates or manages anything.
type ManagementRepository struct {
	db *gorm.DB
}

func NewManagementRepository(db *gorm.DB) *ManagementRepository {
	return &ManagementRepository{db: db}
}

// ManagesAnything reports whether userID is the creator or a current manager
// of at least one group buy or event.
func (r *ManagementRepository) ManagesAnything(ctx context.Context, userID string) (bool, error) {
	var found bool
	err := r.db.WithContext(ctx).Raw(`
SELECT EXISTS (SELECT 1 FROM group_buys WHERE creator_id = @id)
    OR EXISTS (SELECT 1 FROM group_buy_managers WHERE user_id = @id)
    OR EXISTS (SELECT 1 FROM events WHERE creator_id = @id)
    OR EXISTS (SELECT 1 FROM event_managers WHERE user_id = @id)`,
		map[string]any{"id": userID}).Scan(&found).Error
	return found, err
}
