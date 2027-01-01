package application

import (
	"github.com/dujiao-next/internal/config"
	autoteamdomain "github.com/dujiao-next/internal/modules/autoteam/domain"
)

// ProductCatalog implements contract.ProductCatalog from configuration.
type ProductCatalog struct {
	Mailbox        uint
	GPTWithoutRT   uint
	GPTWithRT      uint
}

func NewProductCatalog(cfg config.AutoTeamConfig) ProductCatalog {
	return ProductCatalog{
		Mailbox:      cfg.MailboxProductID,
		GPTWithoutRT: cfg.GPTProductWithoutRefreshTokenID,
		GPTWithRT:    cfg.GPTProductWithRefreshTokenID,
	}
}

func (c ProductCatalog) MailboxProductID() uint { return c.Mailbox }
func (c ProductCatalog) GPTWithoutRTProductID() uint { return c.GPTWithoutRT }
func (c ProductCatalog) GPTWithRTProductID() uint { return c.GPTWithRT }

func (c ProductCatalog) AllManagedProductIDs() []uint {
	ids := make([]uint, 0, 3)
	for _, id := range []uint{c.Mailbox, c.GPTWithoutRT, c.GPTWithRT} {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c ProductCatalog) KindForProduct(productID uint) string {
	switch productID {
	case c.Mailbox:
		return autoteamdomain.ProductKindMailbox
	case c.GPTWithoutRT:
		return autoteamdomain.ProductKindGPTNoRT
	case c.GPTWithRT:
		return autoteamdomain.ProductKindGPTWithRT
	default:
		return ""
	}
}

func (c ProductCatalog) IsDeliveryRefreshProduct(productID uint) bool {
	return c.KindForProduct(productID) != ""
}