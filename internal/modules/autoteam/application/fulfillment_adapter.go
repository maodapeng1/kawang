package application

import (
	"context"

	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
)

// FulfillmentPreparerAdapter bridges fulfillment auto-delivery to auto-team.
type FulfillmentPreparerAdapter struct {
	Svc *Service
}

func (a FulfillmentPreparerAdapter) PrepareForAutoDelivery(ctx context.Context, secret cardsecretdomain.Secret) (string, bool, error) {
	if a.Svc == nil {
		return secret.Secret, true, nil
	}
	prepared, err := a.Svc.PrepareSecretForDelivery(ctx, secret)
	if err != nil {
		return "", false, err
	}
	if prepared.MarkedException {
		return "", false, nil
	}
	return prepared.DeliveryLine, true, nil
}