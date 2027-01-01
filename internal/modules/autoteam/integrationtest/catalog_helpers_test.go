package integrationtest

import (
	"fmt"
	"testing"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type catalogEnv struct {
	DB       *gorm.DB
	Products *productgormstore.ProductStore
	SKUs     *productgormstore.SKUStore
}

func setupDBWithCatalog(t *testing.T) catalogEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:autoteam_cat_%p?mode=memory&cache=shared", t)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&cardsecretdomain.Secret{},
		&cardsecretdomain.Batch{},
	); err != nil {
		t.Fatal(err)
	}
	return catalogEnv{
		DB:       db,
		Products: productgormstore.NewProductStore(db),
		SKUs:     productgormstore.NewSKUStore(db),
	}
}

func seedAutoProductSKU(t *testing.T, db *gorm.DB, productID, skuID uint, slug string) {
	t.Helper()
	var cat categorydomain.Category
	if err := db.FirstOrCreate(&cat, categorydomain.Category{Slug: "autoteam-cat", NameJSON: jsonmap.JSON{"zh-CN": "cat"}}).Error; err != nil {
		t.Fatal(err)
	}
	if cat.ID == 0 {
		_ = db.First(&cat, "slug = ?", "autoteam-cat")
	}
	product := productdomain.Product{
		ID:              productID,
		CategoryID:      cat.ID,
		Slug:            slug,
		TitleJSON:       jsonmap.JSON{"zh-CN": slug},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(1)),
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        true,
	}
	if err := db.Save(&product).Error; err != nil {
		t.Fatal(err)
	}
	sku := productdomain.ProductSKU{
		ID:          skuID,
		ProductID:   productID,
		SKUCode:     productdomain.DefaultSKUCode,
		PriceAmount: money.FromDecimal(decimal.NewFromInt(1)),
		IsActive:    true,
	}
	if err := db.Save(&sku).Error; err != nil {
		t.Fatal(err)
	}
}