package integrationtest

import (
	"testing"

	"github.com/dujiao-next/internal/config"
	autoteamapp "github.com/dujiao-next/internal/modules/autoteam/application"
	autoteamcontract "github.com/dujiao-next/internal/modules/autoteam/contract"
	autoteamgormstore "github.com/dujiao-next/internal/modules/autoteam/infrastructure/gormstore"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
)

func TestReclassifyMovesSKUFromProduct23To24(t *testing.T) {
	env := setupDBWithCatalog(t)
	const (
		mailboxPID uint = 23
		mailboxSKU uint = 2301
		gptPID     uint = 24
		gptSKU     uint = 2401
	)
	seedAutoProductSKU(t, env.DB, mailboxPID, mailboxSKU, "mailbox-23")
	seedAutoProductSKU(t, env.DB, gptPID, gptSKU, "gpt-24")
	secret := cardsecretdomain.Secret{
		ProductID: mailboxPID,
		SKUID:     mailboxSKU,
		Secret:    "user@contoso.com----mpw----cid----rt0",
		Status:    cardsecretdomain.StatusAvailable,
	}
	if err := env.DB.Create(&secret).Error; err != nil {
		t.Fatal(err)
	}
	cfg := config.AutoTeamConfig{
		Enabled: true, InternalAPISecret: "sekret",
		MailboxProductID: mailboxPID, GPTProductWithoutRefreshTokenID: gptPID,
		DisableMicrosoftRefreshCalls: true,
	}
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(env.DB),
		Products:  env.Products, ProductSKUs: env.SKUs,
	})
	if _, err := svc.ReserveRegistration(autoteamcontract.ReserveRegistrationInput{
		CardSecretID: secret.ID, Holder: "job-1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: secret.ID, Holder: "job-1", Outcome: "registration_success",
		GPTPassword: "gpw",
	}); err != nil {
		t.Fatal(err)
	}
	var updated cardsecretdomain.Secret
	if err := env.DB.First(&updated, secret.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.ProductID != gptPID {
		t.Fatalf("product_id want %d got %d", gptPID, updated.ProductID)
	}
	if updated.SKUID != gptSKU {
		t.Fatalf("sku_id want %d got %d", gptSKU, updated.SKUID)
	}
	if updated.SKUID == mailboxSKU {
		t.Fatal("sku_id must not remain on source product sku")
	}
}

func TestGptRTObtainedMovesSKUFromProduct24To25(t *testing.T) {
	env := setupDBWithCatalog(t)
	const (
		gptNoRT    uint = 24
		gptNoRTSKU uint = 2401
		gptWithRT  uint = 25
		gptRTSKU   uint = 2501
	)
	seedAutoProductSKU(t, env.DB, gptNoRT, gptNoRTSKU, "gpt-24")
	seedAutoProductSKU(t, env.DB, gptWithRT, gptRTSKU, "gpt-25")
	secret := cardsecretdomain.Secret{
		ProductID: gptNoRT,
		SKUID:     gptNoRTSKU,
		Secret:    "user@contoso.com----gpw----mpw----TOTPPLACEHOLDER",
		Status:    cardsecretdomain.StatusAvailable,
	}
	if err := env.DB.Create(&secret).Error; err != nil {
		t.Fatal(err)
	}
	cfg := config.AutoTeamConfig{
		Enabled: true, InternalAPISecret: "sekret",
		MailboxProductID: 23, GPTProductWithoutRefreshTokenID: gptNoRT,
		GPTProductWithRefreshTokenID: gptWithRT, DisableMicrosoftRefreshCalls: true,
	}
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(env.DB),
		Products:  env.Products, ProductSKUs: env.SKUs,
	})
	if _, err := svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: secret.ID, Outcome: "gpt_rt_obtained",
		GPTPassword: "gpw", GPTRefreshToken: "GPTREFRESHPLACEHOLDER",
	}); err != nil {
		t.Fatal(err)
	}
	var updated cardsecretdomain.Secret
	_ = env.DB.First(&updated, secret.ID)
	if updated.ProductID != gptWithRT || updated.SKUID != gptRTSKU {
		t.Fatalf("want product %d sku %d, got product %d sku %d", gptWithRT, gptRTSKU, updated.ProductID, updated.SKUID)
	}
}

func TestTotpObtainedDoesNotChangeSKU(t *testing.T) {
	env := setupDBWithCatalog(t)
	const gptPID uint = 24
	const gptSKU uint = 2401
	seedAutoProductSKU(t, env.DB, gptPID, gptSKU, "gpt-24")
	secret := cardsecretdomain.Secret{
		ProductID: gptPID,
		SKUID:     gptSKU,
		Secret:    "user@contoso.com----gpw----mpw----",
		Status:    cardsecretdomain.StatusAvailable,
	}
	_ = env.DB.Create(&secret)
	cfg := config.AutoTeamConfig{
		Enabled: true, InternalAPISecret: "sekret",
		MailboxProductID: 23, GPTProductWithoutRefreshTokenID: gptPID,
		DisableMicrosoftRefreshCalls: true,
	}
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(env.DB),
		Products:  env.Products, ProductSKUs: env.SKUs,
	})
	if _, err := svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: secret.ID, Outcome: "totp_obtained", TotpSecret: "TOTPPLACEHOLDER",
	}); err != nil {
		t.Fatal(err)
	}
	var updated cardsecretdomain.Secret
	_ = env.DB.First(&updated, secret.ID)
	if updated.SKUID != gptSKU {
		t.Fatalf("in-place totp update must keep sku_id %d, got %d", gptSKU, updated.SKUID)
	}
}