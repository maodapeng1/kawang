package integrationtest

import (
	"context"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/config"
	autoteamapp "github.com/dujiao-next/internal/modules/autoteam/application"
	autoteamcontract "github.com/dujiao-next/internal/modules/autoteam/contract"
	autoteamgormstore "github.com/dujiao-next/internal/modules/autoteam/infrastructure/gormstore"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type stubRefresher struct{}

func (stubRefresher) RefreshMailboxToken(ctx context.Context, clientID, refreshToken string) (*autoteamcontract.MailboxTokenRefreshResult, error) {
	return &autoteamcontract.MailboxTokenRefreshResult{
		AccessToken:         "at",
		RefreshToken:        refreshToken,
		RefreshTokenRotated: false,
	}, nil
}

func setupDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&cardsecretdomain.Secret{}, &cardsecretdomain.Batch{}); err != nil {
		t.Fatal(err)
	}
	gormdb.DB = db
	return db
}

func TestAutoteamReserveReclassifyFlow(t *testing.T) {
	env := setupDBWithCatalog(t)
	const mailboxPID uint = 23
	const mailboxSKU uint = 2301
	const gptPID uint = 101
	const gptSKU uint = 10101
	const gptRTPID uint = 102
	seedAutoProductSKU(t, env.DB, mailboxPID, mailboxSKU, "mailbox-23")
	seedAutoProductSKU(t, env.DB, gptPID, gptSKU, "gpt-101")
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
		GPTProductWithRefreshTokenID: gptRTPID, DisableMicrosoftRefreshCalls: true,
	}
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(env.DB), Refresher: stubRefresher{},
		Products: env.Products, ProductSKUs: env.SKUs,
	})
	items, err := svc.ListMailboxPool(0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("list pool: %v items=%d", err, len(items))
	}
	_, err = svc.ReserveRegistration(autoteamcontract.ReserveRegistrationInput{
		CardSecretID: secret.ID, Holder: "job-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	report, err := svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: secret.ID, Holder: "job-1", Outcome: "registration_success",
		GPTPassword: "gpw",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.MissingTotpSecret {
		t.Fatal("expected missing totp warning")
	}
	var updated cardsecretdomain.Secret
	if err := env.DB.First(&updated, secret.ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.ProductID != gptPID || updated.Status != cardsecretdomain.StatusAvailable {
		t.Fatalf("unexpected move: pid=%d status=%s", updated.ProductID, updated.Status)
	}
	if updated.SKUID != gptSKU {
		t.Fatalf("sku_id want %d got %d", gptSKU, updated.SKUID)
	}
	if updated.Secret != "user@contoso.com----gpw----mpw----" {
		t.Fatalf("gpt secret: %s", updated.Secret)
	}
	if !strings.Contains(updated.CredentialMeta, "totp_secret_missing") {
		t.Fatalf("meta should track missing totp: %s", updated.CredentialMeta)
	}
}

func TestAutoteamTotpObtainedUpdatesGPTLine(t *testing.T) {
	db := setupDB(t)
	const gptPID uint = 101
	secret := cardsecretdomain.Secret{
		ProductID:      gptPID,
		Secret:         "user@contoso.com----gpw----mpw----",
		Status:         cardsecretdomain.StatusAvailable,
		CredentialMeta: `{"email":"user@contoso.com","gpt_password":"gpw","mailbox_password":"mpw","totp_secret_missing":true}`,
	}
	if err := db.Create(&secret).Error; err != nil {
		t.Fatal(err)
	}
	cfg := config.AutoTeamConfig{
		Enabled: true, InternalAPISecret: "sekret",
		MailboxProductID: 23, GPTProductWithoutRefreshTokenID: gptPID,
		DisableMicrosoftRefreshCalls: true,
	}
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(db),
	})
	report, err := svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: secret.ID, Outcome: "totp_obtained", TotpSecret: "TOTPPLACEHOLDER",
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.MissingTotpSecret {
		t.Fatal("totp should be present")
	}
	var updated cardsecretdomain.Secret
	_ = db.First(&updated, secret.ID)
	if updated.Secret != "user@contoso.com----gpw----mpw----TOTPPLACEHOLDER" {
		t.Fatalf("got %s", updated.Secret)
	}
}

func TestAutoteamRegistrationFailureReleases(t *testing.T) {
	db := setupDB(t)
	const mailboxPID uint = 23
	row := cardsecretdomain.Secret{
		ProductID: mailboxPID,
		Secret:    "a@b.com----mpw----cid----rt",
		Status:    cardsecretdomain.StatusAvailable,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	cfg := config.AutoTeamConfig{Enabled: true, InternalAPISecret: "x", MailboxProductID: mailboxPID, DisableMicrosoftRefreshCalls: true}
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(db),
	})
	if _, err := svc.ReserveRegistration(autoteamcontract.ReserveRegistrationInput{CardSecretID: row.ID, Holder: "job"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: row.ID, Holder: "job", Outcome: "registration_failure",
	}); err != nil {
		t.Fatal(err)
	}
	var updated cardsecretdomain.Secret
	_ = db.First(&updated, row.ID)
	if updated.Status != cardsecretdomain.StatusAvailable {
		t.Fatalf("want available, got %s", updated.Status)
	}
}

func TestSoldSecretCannotReclassify(t *testing.T) {
	db := setupDB(t)
	cfg := config.AutoTeamConfig{Enabled: true, InternalAPISecret: "x", MailboxProductID: 23, DisableMicrosoftRefreshCalls: true}
	row := cardsecretdomain.Secret{ProductID: 23, Secret: "a@b.com----1----2----3", Status: cardsecretdomain.StatusUsed}
	_ = db.Create(&row)
	svc := autoteamapp.New(autoteamapp.Options{
		Config: cfg, Catalog: autoteamapp.NewProductCatalog(cfg),
		Inventory: autoteamgormstore.NewInventoryStore(db),
	})
	_, err := svc.Reclassify(autoteamcontract.ReclassifyInput{CardSecretID: row.ID, Outcome: "registration_success", GPTPassword: "g"})
	if err == nil {
		t.Fatal("expected error for sold secret")
	}
}