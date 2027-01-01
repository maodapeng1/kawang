package contract

import (
	"context"
	"time"

	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	autoteamdomain "github.com/dujiao-next/internal/modules/autoteam/domain"
)

// MailboxTokenRefreshResult Microsoft 刷新邮箱 RT 的结果（可注入 mock）。
type MailboxTokenRefreshResult struct {
	AccessToken          string
	RefreshToken         string
	RefreshTokenRotated  bool
}

// MailboxTokenRefresher 刷新邮箱 OAuth refresh token。
type MailboxTokenRefresher interface {
	RefreshMailboxToken(ctx context.Context, clientID, refreshToken string) (*MailboxTokenRefreshResult, error)
}

// InventoryRepository auto-team 对卡密库存的专用读写。
type InventoryRepository interface {
	ListMailboxPool(productID uint, afterID uint, limit int) ([]cardsecretdomain.Secret, error)
	GetByEmail(productIDs []uint, email string) (*cardsecretdomain.Secret, error)
	GetByID(id uint) (*cardsecretdomain.Secret, error)
	UpdateSecretFields(id uint, updates map[string]interface{}) error
	ReserveForRegistration(id uint, holder string, heldAt time.Time) (bool, error)
	ReleaseRegistration(id uint, holder string) (bool, error)
	MoveUnsoldSecret(id uint, fromProductID, toProductID, toSKUID uint, secret string, meta string, status string, holdReason string) (bool, error)
}

// ProductCatalog classifies configured products.
type ProductCatalog interface {
	MailboxProductID() uint
	GPTWithoutRTProductID() uint
	GPTWithRTProductID() uint
	AllManagedProductIDs() []uint
	KindForProduct(productID uint) string
	IsDeliveryRefreshProduct(productID uint) bool
}

// ReclassifyReport 记录交付格式缺口。
type ReclassifyReport struct {
	MissingTotpSecret bool `json:"missing_totp_secret"`
}

// PreparedDelivery 交付前处理结果。
type PreparedDelivery struct {
	SecretID       uint
	DeliveryLine   string
	MetaUpdated    bool
	MarkedException bool
}

// ServicePort HTTP 层依赖的应用端口。
type ServicePort interface {
	ListMailboxPool(afterID uint, limit int) ([]MailboxPoolItem, error)
	GetMailboxByEmail(email string) (*MailboxCredentialView, error)
	ReserveRegistration(req ReserveRegistrationInput) (*ReserveRegistrationResult, error)
	ReleaseRegistration(req ReleaseRegistrationInput) error
	WriteMailboxRefreshToken(req WriteMailboxRefreshTokenInput) error
	Reclassify(req ReclassifyInput) (*ReclassifyReport, error)
	PrepareSecretForDelivery(ctx context.Context, secret cardsecretdomain.Secret) (PreparedDelivery, error)
}

type MailboxPoolItem struct {
	ID                    uint   `json:"id"`
	Email                 string `json:"email"`
	Status                string `json:"status"`
	RegistrationHolder    string `json:"registration_holder,omitempty"`
	RegistrationHoldReason string `json:"registration_hold_reason,omitempty"`
}

type MailboxCredentialView struct {
	ID                         uint                          `json:"id"`
	Email                      string                        `json:"email"`
	MailboxPassword            string                        `json:"mailbox_password"`
	ClientID                   string                        `json:"client_id"`
	MailboxRefreshToken        string                        `json:"mailbox_refresh_token"`
	ProductID                  uint                          `json:"product_id"`
	ProductKind                string                        `json:"product_kind"`
	Status                     string                        `json:"status"`
	RegistrationHolder         string                        `json:"registration_holder,omitempty"`
	RegistrationHoldReason     string                        `json:"registration_hold_reason,omitempty"`
	Meta                       autoteamdomain.CredentialMeta `json:"meta"`
}

type ReserveRegistrationInput struct {
	CardSecretID uint
	Email        string
	Holder       string
}

type ReserveRegistrationResult struct {
	CardSecretID uint   `json:"card_secret_id"`
	Email        string `json:"email"`
	Status       string `json:"status"`
}

type ReleaseRegistrationInput struct {
	CardSecretID uint
	Email        string
	Holder       string
}

type WriteMailboxRefreshTokenInput struct {
	CardSecretID          uint
	Email                 string
	MailboxRefreshToken   string
}

type ReclassifyInput struct {
	CardSecretID    uint
	Holder          string
	Outcome         string // registration_success | registration_failure | gpt_rt_obtained | totp_obtained | reclassify_retry
	GPTPassword     string
	GPTRefreshToken string
	TotpSecret      string
	ReclassifyOnly  bool
}