package application

import (
	"strings"
	"time"

	"github.com/dujiao-next/internal/config"
	cardsecretcontract "github.com/dujiao-next/internal/modules/cardsecret/contract"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	autoteamcontract "github.com/dujiao-next/internal/modules/autoteam/contract"
	autoteamdomain "github.com/dujiao-next/internal/modules/autoteam/domain"
)

// Service auto-team 与邮箱/GPT 库存联动。
type Service struct {
	cfg           config.AutoTeamConfig
	catalog       ProductCatalog
	inv           autoteamcontract.InventoryRepository
	refresher     autoteamcontract.MailboxTokenRefresher
	productRepo   cardsecretcontract.ProductRepository
	productSKURepo cardsecretcontract.ProductSKURepository
}

type Options struct {
	Config         config.AutoTeamConfig
	Catalog        ProductCatalog
	Inventory      autoteamcontract.InventoryRepository
	Refresher      autoteamcontract.MailboxTokenRefresher
	Products       cardsecretcontract.ProductRepository
	ProductSKUs    cardsecretcontract.ProductSKURepository
}

func New(opts Options) *Service {
	return &Service{
		cfg:            opts.Config,
		catalog:        opts.Catalog,
		inv:            opts.Inventory,
		refresher:      opts.Refresher,
		productRepo:    opts.Products,
		productSKURepo: opts.ProductSKUs,
	}
}

func (s *Service) enabled() bool {
	return s.cfg.Enabled && strings.TrimSpace(s.cfg.InternalAPISecret) != "" && s.catalog.MailboxProductID() > 0
}

func (s *Service) ValidateInternalSecret(provided string) error {
	if !s.enabled() {
		return ErrDisabled
	}
	if strings.TrimSpace(provided) == "" || strings.TrimSpace(provided) != strings.TrimSpace(s.cfg.InternalAPISecret) {
		return ErrUnauthorized
	}
	return nil
}

func (s *Service) ListMailboxPool(afterID uint, limit int) ([]autoteamcontract.MailboxPoolItem, error) {
	if !s.enabled() {
		return nil, ErrDisabled
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.inv.ListMailboxPool(s.catalog.MailboxProductID(), afterID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]autoteamcontract.MailboxPoolItem, 0, len(rows))
	for _, row := range rows {
		kind := s.catalog.KindForProduct(row.ProductID)
		meta, err := autoteamdomain.ResolveMeta(row.Secret, row.CredentialMeta, kind)
		if err != nil {
			continue
		}
		item := autoteamcontract.MailboxPoolItem{
			ID:     row.ID,
			Email:  meta.Email,
			Status: row.Status,
		}
		if row.RegistrationHolder != nil {
			item.RegistrationHolder = strings.TrimSpace(*row.RegistrationHolder)
		}
		item.RegistrationHoldReason = strings.TrimSpace(row.RegistrationHoldReason)
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) GetMailboxByEmail(email string) (*autoteamcontract.MailboxCredentialView, error) {
	if !s.enabled() {
		return nil, ErrDisabled
	}
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return nil, ErrInvalidInput
	}
	row, err := s.inv.GetByEmail(s.catalog.AllManagedProductIDs(), email)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound
	}
	return s.toCredentialView(row)
}

func (s *Service) ReserveRegistration(req autoteamcontract.ReserveRegistrationInput) (*autoteamcontract.ReserveRegistrationResult, error) {
	if !s.enabled() {
		return nil, ErrDisabled
	}
	holder := strings.TrimSpace(req.Holder)
	if holder == "" {
		return nil, ErrInvalidInput
	}
	row, err := s.loadMailboxPoolSecret(req.CardSecretID, req.Email)
	if err != nil {
		return nil, err
	}
	if row.Status == cardsecretdomain.StatusUsed {
		return nil, ErrAlreadySold
	}
	if row.Status == cardsecretdomain.StatusReserved {
		return nil, ErrConflict
	}
	if row.Status == cardsecretdomain.StatusRegistrationHold {
		if row.RegistrationHolder != nil && strings.TrimSpace(*row.RegistrationHolder) != holder {
			return nil, ErrConflict
		}
		// idempotent re-reserve by same holder
	} else if row.Status != cardsecretdomain.StatusAvailable {
		return nil, ErrConflict
	}
	ok, err := s.inv.ReserveForRegistration(row.ID, holder, time.Now())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrConflict
	}
	view, err := s.toCredentialView(row)
	if err != nil {
		return nil, err
	}
	return &autoteamcontract.ReserveRegistrationResult{
		CardSecretID: row.ID,
		Email:        view.Email,
		Status:       cardsecretdomain.StatusRegistrationHold,
	}, nil
}

func (s *Service) ReleaseRegistration(req autoteamcontract.ReleaseRegistrationInput) error {
	if !s.enabled() {
		return ErrDisabled
	}
	holder := strings.TrimSpace(req.Holder)
	if holder == "" {
		return ErrInvalidInput
	}
	row, err := s.loadMailboxPoolSecret(req.CardSecretID, req.Email)
	if err != nil {
		return err
	}
	if row.Status != cardsecretdomain.StatusRegistrationHold {
		return nil
	}
	if row.RegistrationHoldReason == cardsecretdomain.RegistrationHoldReasonReclassify {
		return ErrConflict
	}
	ok, err := s.inv.ReleaseRegistration(row.ID, holder)
	if err != nil {
		return err
	}
	if !ok {
		return ErrHolderMismatch
	}
	return nil
}

func (s *Service) WriteMailboxRefreshToken(req autoteamcontract.WriteMailboxRefreshTokenInput) error {
	if !s.enabled() {
		return ErrDisabled
	}
	token := strings.TrimSpace(req.MailboxRefreshToken)
	if token == "" {
		return ErrInvalidInput
	}
	row, err := s.loadManagedSecret(req.CardSecretID, req.Email)
	if err != nil {
		return err
	}
	if row.Status == cardsecretdomain.StatusUsed {
		return ErrAlreadySold
	}
	kind := s.catalog.KindForProduct(row.ProductID)
	meta, err := autoteamdomain.ResolveMeta(row.Secret, row.CredentialMeta, kind)
	if err != nil {
		return err
	}
	meta.MailboxRefreshToken = token
	metaJSON, err := autoteamdomain.EncodeCredentialMeta(meta)
	if err != nil {
		return err
	}
	secretLine := row.Secret
	if kind == autoteamdomain.ProductKindMailbox {
		secretLine = autoteamdomain.FormatMailboxSecret(meta)
	}
	return s.inv.UpdateSecretFields(row.ID, map[string]interface{}{
		"secret":          secretLine,
		"credential_meta": metaJSON,
		"updated_at":      time.Now(),
	})
}

func (s *Service) Reclassify(req autoteamcontract.ReclassifyInput) (*autoteamcontract.ReclassifyReport, error) {
	if !s.enabled() {
		return nil, ErrDisabled
	}
	outcome := strings.TrimSpace(req.Outcome)
	if req.CardSecretID == 0 {
		return nil, ErrInvalidInput
	}
	row, err := s.inv.GetByID(req.CardSecretID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound
	}
	if row.Status == cardsecretdomain.StatusUsed {
		return nil, ErrAlreadySold
	}
	holder := strings.TrimSpace(req.Holder)
	report := &autoteamcontract.ReclassifyReport{}

	switch outcome {
	case "registration_failure":
		if row.ProductID != s.catalog.MailboxProductID() {
			return nil, ErrProductScope
		}
		if holder != "" {
			ok, err := s.inv.ReleaseRegistration(row.ID, holder)
			if err != nil {
				return nil, err
			}
			if !ok && row.Status == cardsecretdomain.StatusRegistrationHold {
				return nil, ErrHolderMismatch
			}
		} else if row.Status == cardsecretdomain.StatusRegistrationHold &&
			row.RegistrationHoldReason != cardsecretdomain.RegistrationHoldReasonReclassify {
			_, _ = s.inv.ReleaseRegistration(row.ID, derefHolder(row.RegistrationHolder))
		}
		return report, nil

	case "registration_success", "reclassify_retry":
		return s.moveToGPTProduct(row, req, false, report)
	case "gpt_rt_obtained":
		return s.moveToGPTProduct(row, req, true, report)
	case "totp_obtained":
		return s.applyTotpToGPTProduct(row, req, report)
	default:
		return nil, ErrInvalidInput
	}
}

func applyGPTFieldsFromRequest(meta *autoteamdomain.CredentialMeta, req autoteamcontract.ReclassifyInput, withRT *bool) {
	if strings.TrimSpace(req.GPTPassword) != "" {
		meta.GPTPassword = strings.TrimSpace(req.GPTPassword)
	}
	if strings.TrimSpace(req.TotpSecret) != "" {
		meta.TotpSecret = strings.TrimSpace(req.TotpSecret)
		meta.TotpSecretMissing = false
	}
	if strings.TrimSpace(req.GPTRefreshToken) != "" {
		meta.GPTRefreshToken = strings.TrimSpace(req.GPTRefreshToken)
		if withRT != nil {
			*withRT = true
		}
	}
}

func finalizeTotpTracking(meta *autoteamdomain.CredentialMeta, report *autoteamcontract.ReclassifyReport) {
	if strings.TrimSpace(meta.TotpSecret) == "" {
		meta.TotpSecretMissing = true
		report.MissingTotpSecret = true
	} else {
		meta.TotpSecretMissing = false
	}
}

func (s *Service) applyTotpToGPTProduct(row *cardsecretdomain.Secret, req autoteamcontract.ReclassifyInput, report *autoteamcontract.ReclassifyReport) (*autoteamcontract.ReclassifyReport, error) {
	if strings.TrimSpace(req.TotpSecret) == "" {
		return nil, ErrInvalidInput
	}
	kind := s.catalog.KindForProduct(row.ProductID)
	if kind != autoteamdomain.ProductKindGPTNoRT && kind != autoteamdomain.ProductKindGPTWithRT {
		return nil, ErrProductScope
	}
	meta, err := autoteamdomain.ResolveMeta(row.Secret, row.CredentialMeta, kind)
	if err != nil {
		return s.markReclassifyPending(row.ID)
	}
	applyGPTFieldsFromRequest(&meta, req, nil)
	if meta.GPTPassword == "" {
		return nil, ErrInvalidInput
	}
	finalizeTotpTracking(&meta, report)
	deliverySecret := autoteamdomain.FormatGPTDeliverySecret(meta)
	metaJSON, err := autoteamdomain.EncodeCredentialMeta(meta)
	if err != nil {
		return s.markReclassifyPending(row.ID)
	}
	now := time.Now()
	err = s.inv.UpdateSecretFields(row.ID, map[string]interface{}{
		"secret":                     deliverySecret,
		"credential_meta":            metaJSON,
		"status":                     cardsecretdomain.StatusAvailable,
		"registration_holder":        nil,
		"registration_hold_reason":   "",
		"updated_at":                 now,
	})
	if err != nil {
		_, markErr := s.markReclassifyPending(row.ID)
		if markErr != nil {
			return report, markErr
		}
		return report, err
	}
	return report, nil
}

func (s *Service) moveToGPTProduct(row *cardsecretdomain.Secret, req autoteamcontract.ReclassifyInput, withRT bool, report *autoteamcontract.ReclassifyReport) (*autoteamcontract.ReclassifyReport, error) {
	if row.Status == cardsecretdomain.StatusRegistrationHold && req.Holder != "" {
		if row.RegistrationHolder == nil || strings.TrimSpace(*row.RegistrationHolder) != strings.TrimSpace(req.Holder) {
			return nil, ErrHolderMismatch
		}
	}
	kind := s.catalog.KindForProduct(row.ProductID)
	meta, err := autoteamdomain.ResolveMeta(row.Secret, row.CredentialMeta, kind)
	if err != nil {
		return s.markReclassifyPending(row.ID)
	}
	applyGPTFieldsFromRequest(&meta, req, &withRT)
	if meta.GPTPassword == "" {
		return nil, ErrInvalidInput
	}
	targetID := s.catalog.GPTWithoutRTProductID()
	if withRT && meta.GPTRefreshToken != "" && s.catalog.GPTWithRTProductID() > 0 {
		targetID = s.catalog.GPTWithRTProductID()
	}
	if targetID == 0 {
		_, err := s.markReclassifyPending(row.ID)
		return report, err
	}
	targetSKUID, err := s.resolveStockSKUID(targetID)
	if err != nil || targetSKUID == 0 {
		_, markErr := s.markReclassifyPending(row.ID)
		if markErr != nil {
			return report, markErr
		}
		if err != nil {
			return report, err
		}
		return report, ErrTargetSKUUnavailable
	}
	finalizeTotpTracking(&meta, report)
	deliverySecret := autoteamdomain.FormatGPTDeliverySecret(meta)
	metaJSON, err := autoteamdomain.EncodeCredentialMeta(meta)
	if err != nil {
		_, markErr := s.markReclassifyPending(row.ID)
		if markErr != nil {
			return report, markErr
		}
		return report, err
	}
	ok, err := s.inv.MoveUnsoldSecret(row.ID, row.ProductID, targetID, targetSKUID, deliverySecret, metaJSON, cardsecretdomain.StatusAvailable, "")
	if err != nil {
		_, markErr := s.markReclassifyPending(row.ID)
		if markErr != nil {
			return report, markErr
		}
		return report, err
	}
	if !ok {
		_, markErr := s.markReclassifyPending(row.ID)
		if markErr != nil {
			return report, markErr
		}
		return report, ErrConflict
	}
	return report, nil
}

func (s *Service) markReclassifyPending(id uint) (*autoteamcontract.ReclassifyReport, error) {
	now := time.Now()
	err := s.inv.UpdateSecretFields(id, map[string]interface{}{
		"status":                     cardsecretdomain.StatusRegistrationHold,
		"registration_hold_reason":   cardsecretdomain.RegistrationHoldReasonReclassify,
		"registration_holder":        nil,
		"updated_at":                 now,
	})
	return &autoteamcontract.ReclassifyReport{}, err
}

func (s *Service) loadMailboxPoolSecret(id uint, email string) (*cardsecretdomain.Secret, error) {
	if id > 0 {
		row, err := s.inv.GetByID(id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, ErrNotFound
		}
		if row.ProductID != s.catalog.MailboxProductID() {
			return nil, ErrProductScope
		}
		return row, nil
	}
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return nil, ErrInvalidInput
	}
	row, err := s.inv.GetByEmail([]uint{s.catalog.MailboxProductID()}, email)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound
	}
	return row, nil
}

func (s *Service) loadManagedSecret(id uint, email string) (*cardsecretdomain.Secret, error) {
	if id > 0 {
		row, err := s.inv.GetByID(id)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, ErrNotFound
		}
		if s.catalog.KindForProduct(row.ProductID) == "" {
			return nil, ErrProductScope
		}
		return row, nil
	}
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" {
		return nil, ErrInvalidInput
	}
	row, err := s.inv.GetByEmail(s.catalog.AllManagedProductIDs(), email)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrNotFound
	}
	return row, nil
}

func (s *Service) toCredentialView(row *cardsecretdomain.Secret) (*autoteamcontract.MailboxCredentialView, error) {
	kind := s.catalog.KindForProduct(row.ProductID)
	meta, err := autoteamdomain.ResolveMeta(row.Secret, row.CredentialMeta, kind)
	if err != nil {
		return nil, err
	}
	view := &autoteamcontract.MailboxCredentialView{
		ID:                  row.ID,
		Email:               meta.Email,
		MailboxPassword:     meta.MailboxPassword,
		ClientID:            meta.ClientID,
		MailboxRefreshToken: meta.MailboxRefreshToken,
		ProductID:           row.ProductID,
		ProductKind:         kind,
		Status:              row.Status,
		Meta:                meta,
	}
	if row.RegistrationHolder != nil {
		view.RegistrationHolder = strings.TrimSpace(*row.RegistrationHolder)
	}
	view.RegistrationHoldReason = strings.TrimSpace(row.RegistrationHoldReason)
	return view, nil
}

func derefHolder(holder *string) string {
	if holder == nil {
		return ""
	}
	return strings.TrimSpace(*holder)
}