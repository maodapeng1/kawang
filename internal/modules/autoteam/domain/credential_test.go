package domain

import "testing"

func TestParseMailboxSecret(t *testing.T) {
	meta, err := ParseMailboxSecret("a@b.com----mpw----cid----mrt")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Email != "a@b.com" || meta.MailboxPassword != "mpw" || meta.ClientID != "cid" || meta.MailboxRefreshToken != "mrt" {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	if got := FormatMailboxSecret(*meta); got != "a@b.com----mpw----cid----mrt" {
		t.Fatalf("format roundtrip: %s", got)
	}
}

func TestFormatGPTDeliverySecretUsesFourDashes(t *testing.T) {
	got := FormatGPTDeliverySecret(CredentialMeta{
		Email: "a@b.com", GPTPassword: "gpw", MailboxPassword: "mpw",
	})
	if got != "a@b.com----gpw----mpw----" {
		t.Fatalf("got %q", got)
	}
	got = FormatGPTDeliverySecret(CredentialMeta{
		Email: "a@b.com", GPTPassword: "gpw", MailboxPassword: "mpw", TotpSecret: "TOTPPLACEHOLDER",
	})
	if got != "a@b.com----gpw----mpw----TOTPPLACEHOLDER" {
		t.Fatalf("got %q", got)
	}
}

func TestParseGPTDeliverySecretCompatTripleDash(t *testing.T) {
	meta, err := ParseGPTDeliverySecret("a@b.com----gpw----mpw---TOTPPLACEHOLDER")
	if err != nil {
		t.Fatal(err)
	}
	if meta.TotpSecret != "TOTPPLACEHOLDER" || meta.MailboxPassword != "mpw" {
		t.Fatalf("unexpected %+v", meta)
	}
}

func TestMergeMetaClearsTotpMissingWhenSecretSet(t *testing.T) {
	base := CredentialMeta{TotpSecretMissing: true}
	merged := MergeMeta(base, CredentialMeta{TotpSecret: "TOTPPLACEHOLDER"})
	if merged.TotpSecretMissing {
		t.Fatal("expected missing flag cleared")
	}
}