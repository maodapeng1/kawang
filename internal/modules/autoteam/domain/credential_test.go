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

func TestFormatGPTDeliverySecretEmptyTOTP(t *testing.T) {
	got := FormatGPTDeliverySecret(CredentialMeta{
		Email: "a@b.com", GPTPassword: "gpw", MailboxPassword: "mpw",
	})
	if got != "a@b.com----gpw----mpw----" {
		t.Fatalf("got %q", got)
	}
}

func TestParseGPTDeliverySecretWithTOTP(t *testing.T) {
	meta, err := ParseGPTDeliverySecret("a@b.com----gpw----mpw----AAAA2222BBBB3333")
	if err != nil {
		t.Fatal(err)
	}
	if meta.TOTPSecret != "AAAA2222BBBB3333" {
		t.Fatalf("totp: %q", meta.TOTPSecret)
	}
	if got := FormatGPTDeliverySecret(*meta); got != "a@b.com----gpw----mpw----AAAA2222BBBB3333" {
		t.Fatalf("roundtrip: %s", got)
	}
}

func TestMergeMeta(t *testing.T) {
	base := CredentialMeta{Email: "a@b.com", MailboxRefreshToken: "old"}
	merged := MergeMeta(base, CredentialMeta{MailboxRefreshToken: "new", GPTPassword: "gpw"})
	if merged.MailboxRefreshToken != "new" || merged.GPTPassword != "gpw" || merged.Email != "a@b.com" {
		t.Fatalf("unexpected %+v", merged)
	}
}