package gormstore

import (
	"errors"
	"strings"
	"time"

	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"

	"gorm.io/gorm"
)

// InventoryStore implements autoteam inventory repository on card_secrets.
type InventoryStore struct {
	db *gorm.DB
}

func NewInventoryStore(db *gorm.DB) *InventoryStore {
	return &InventoryStore{db: db}
}

func (s *InventoryStore) ListMailboxPool(productID uint, afterID uint, limit int) ([]cardsecretdomain.Secret, error) {
	if productID == 0 {
		return nil, errors.New("invalid product id")
	}
	query := s.db.Model(&cardsecretdomain.Secret{}).
		Where("product_id = ? AND status = ? AND deleted_at IS NULL", productID, cardsecretdomain.StatusAvailable)
	if afterID > 0 {
		query = query.Where("id > ?", afterID)
	}
	var rows []cardsecretdomain.Secret
	if err := query.Order("id asc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *InventoryStore) GetByEmail(productIDs []uint, email string) (*cardsecretdomain.Secret, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || len(productIDs) == 0 {
		return nil, errors.New("invalid lookup")
	}
	prefix := email + "----"
	likeMeta := "%\"email\":\"" + email + "\"%"
	var row cardsecretdomain.Secret
	err := s.db.Model(&cardsecretdomain.Secret{}).
		Where("product_id IN ? AND deleted_at IS NULL", productIDs).
		Where("LOWER(secret) LIKE ? OR LOWER(credential_meta) LIKE ?", strings.ToLower(prefix)+"%", strings.ToLower(likeMeta)).
		Order("id asc").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *InventoryStore) GetByID(id uint) (*cardsecretdomain.Secret, error) {
	if id == 0 {
		return nil, errors.New("invalid id")
	}
	var row cardsecretdomain.Secret
	err := s.db.First(&row, "id = ? AND deleted_at IS NULL", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *InventoryStore) UpdateSecretFields(id uint, updates map[string]interface{}) error {
	if id == 0 || len(updates) == 0 {
		return errors.New("invalid update")
	}
	return s.db.Model(&cardsecretdomain.Secret{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(updates).Error
}

func (s *InventoryStore) ReserveForRegistration(id uint, holder string, heldAt time.Time) (bool, error) {
	result := s.db.Model(&cardsecretdomain.Secret{}).
		Where("id = ? AND status = ? AND deleted_at IS NULL", id, cardsecretdomain.StatusAvailable).
		Updates(map[string]interface{}{
			"status":                     cardsecretdomain.StatusRegistrationHold,
			"registration_holder":        holder,
			"registration_hold_reason":   cardsecretdomain.RegistrationHoldReasonRegistration,
			"reserved_at":                heldAt,
			"updated_at":                 heldAt,
		})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected > 0 {
		return true, nil
	}
	// idempotent: same holder already holds
	var row cardsecretdomain.Secret
	if err := s.db.First(&row, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		return false, err
	}
	if row.Status == cardsecretdomain.StatusRegistrationHold && row.RegistrationHolder != nil && strings.TrimSpace(*row.RegistrationHolder) == holder {
		return true, nil
	}
	return false, nil
}

func (s *InventoryStore) ReleaseRegistration(id uint, holder string) (bool, error) {
	now := time.Now()
	result := s.db.Model(&cardsecretdomain.Secret{}).
		Where("id = ? AND status = ? AND registration_holder = ? AND deleted_at IS NULL", id, cardsecretdomain.StatusRegistrationHold, holder).
		Where("registration_hold_reason = ?", cardsecretdomain.RegistrationHoldReasonRegistration).
		Updates(map[string]interface{}{
			"status":                   cardsecretdomain.StatusAvailable,
			"registration_holder":      nil,
			"registration_hold_reason": "",
			"reserved_at":              nil,
			"updated_at":               now,
		})
	return result.RowsAffected > 0, result.Error
}

func (s *InventoryStore) MoveUnsoldSecret(id uint, fromProductID, toProductID, toSKUID uint, secret string, meta string, status string, holdReason string) (bool, error) {
	if id == 0 || fromProductID == 0 || toProductID == 0 || toSKUID == 0 {
		return false, errors.New("invalid move")
	}
	now := time.Now()
	updates := map[string]interface{}{
		"product_id":         toProductID,
		"sku_id":             toSKUID,
		"secret":             secret,
		"credential_meta":    meta,
		"status":             status,
		"registration_holder": nil,
		"registration_hold_reason": holdReason,
		"reserved_at":        nil,
		"updated_at":         now,
	}
	result := s.db.Model(&cardsecretdomain.Secret{}).
		Where("id = ? AND product_id = ? AND status <> ? AND deleted_at IS NULL", id, fromProductID, cardsecretdomain.StatusUsed).
		Updates(updates)
	return result.RowsAffected > 0, result.Error
}