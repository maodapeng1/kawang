package application

import (
	"strconv"
	"strings"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/constants"
)

// resolveStockSKUID 解析目标商品用于卡密库存绑定的 SKU（与卡密录入 resolveCardSecretSKU(productID,0) 一致）。
func (s *Service) resolveStockSKUID(productID uint) (uint, error) {
	if productID == 0 || s.productSKURepo == nil || s.productRepo == nil {
		return 0, ErrTargetSKUUnavailable
	}
	product, err := s.productRepo.GetByID(strings.TrimSpace(strconv.FormatUint(uint64(productID), 10)))
	if err != nil {
		return 0, err
	}
	if product == nil {
		return 0, ErrTargetSKUUnavailable
	}
	skus, err := s.productSKURepo.ListByProduct(productID, false)
	if err != nil {
		return 0, err
	}
	activeSKUs := make([]productdomain.ProductSKU, 0, len(skus))
	for _, sku := range skus {
		if !sku.IsActive {
			continue
		}
		activeSKUs = append(activeSKUs, sku)
	}
	if strings.TrimSpace(product.FulfillmentType) == constants.FulfillmentTypeAuto {
		switch len(activeSKUs) {
		case 0:
		case 1:
			return activeSKUs[0].ID, nil
		default:
			return 0, ErrTargetSKUUnavailable
		}
	}

	defaultSKU, err := s.productSKURepo.GetByProductAndCode(productID, productdomain.DefaultSKUCode)
	if err != nil {
		return 0, err
	}
	if defaultSKU != nil {
		return defaultSKU.ID, nil
	}
	if len(skus) == 1 {
		return skus[0].ID, nil
	}
	return 0, ErrTargetSKUUnavailable
}