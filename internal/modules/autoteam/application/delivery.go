package application

import (
	"context"
	"strings"
	"time"

	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	autoteamcontract "github.com/dujiao-next/internal/modules/autoteam/contract"
	autoteamdomain "github.com/dujiao-next/internal/modules/autoteam/domain"
)

// PrepareSecretForDelivery 在自动交付前校验/刷新邮箱 RT，并返回应写入订单的明文行。
func (s *Service) PrepareSecretForDelivery(ctx context.Context, secret cardsecretdomain.Secret) (autoteamcontract.PreparedDelivery, error) {
	result := autoteamcontract.PreparedDelivery{SecretID: secret.ID, DeliveryLine: strings.TrimSpace(secret.Secret)}
	if !s.enabled() || !s.catalog.IsDeliveryRefreshProduct(secret.ProductID) {
		return result, nil
	}
	kind := s.catalog.KindForProduct(secret.ProductID)
	meta, err := autoteamdomain.ResolveMeta(secret.Secret, secret.CredentialMeta, kind)
	if err != nil {
		return s.failDeliveryRefresh(secret.ID)
	}
	if strings.TrimSpace(meta.ClientID) == "" || strings.TrimSpace(meta.MailboxRefreshToken) == "" {
		// 无 OAuth 字段时无法刷新，仍交付当前 secret
		result.DeliveryLine = deliveryLineForKind(kind, meta, secret.Secret)
		return result, nil
	}
	if s.refresher == nil || s.cfg.DisableMicrosoftRefreshCalls {
		result.DeliveryLine = deliveryLineForKind(kind, meta, secret.Secret)
		return result, nil
	}
	refreshResult, err := s.refresher.RefreshMailboxToken(ctx, meta.ClientID, meta.MailboxRefreshToken)
	if err != nil {
		return s.failDeliveryRefresh(secret.ID)
	}
	deliverToken := meta.MailboxRefreshToken
	if refreshResult != nil && strings.TrimSpace(refreshResult.RefreshToken) != "" {
		deliverToken = strings.TrimSpace(refreshResult.RefreshToken)
		if refreshResult.RefreshTokenRotated && deliverToken != meta.MailboxRefreshToken {
			meta.MailboxRefreshToken = deliverToken
			metaJSON, encErr := autoteamdomain.EncodeCredentialMeta(meta)
			if encErr == nil {
				updates := map[string]interface{}{
					"credential_meta": metaJSON,
					"updated_at":      time.Now(),
				}
				if kind == autoteamdomain.ProductKindMailbox {
					updates["secret"] = autoteamdomain.FormatMailboxSecret(meta)
				}
				if updErr := s.inv.UpdateSecretFields(secret.ID, updates); updErr == nil {
					result.MetaUpdated = true
				}
			}
		}
	}
	_ = deliverToken
	result.DeliveryLine = deliveryLineForKind(kind, meta, secret.Secret)
	return result, nil
}

func deliveryLineForKind(kind string, meta autoteamdomain.CredentialMeta, fallback string) string {
	switch kind {
	case autoteamdomain.ProductKindMailbox:
		return autoteamdomain.FormatMailboxSecret(meta)
	case autoteamdomain.ProductKindGPTNoRT, autoteamdomain.ProductKindGPTWithRT:
		return autoteamdomain.FormatGPTDeliverySecret(meta)
	default:
		return strings.TrimSpace(fallback)
	}
}

func (s *Service) failDeliveryRefresh(secretID uint) (autoteamcontract.PreparedDelivery, error) {
	now := time.Now()
	_ = s.inv.UpdateSecretFields(secretID, map[string]interface{}{
		"status":                   cardsecretdomain.StatusException,
		"registration_hold_reason": cardsecretdomain.RegistrationHoldReasonRefreshFailed,
		"updated_at":               now,
	})
	return autoteamcontract.PreparedDelivery{SecretID: secretID, MarkedException: true}, ErrConflict
}