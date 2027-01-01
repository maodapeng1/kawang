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

func TestFormatGPTDeliverySecretEmptyPickup(t *testing.T) {
	got := FormatGPTDeliverySecret(CredentialMeta{
		Email: "a@b.com", GPTPassword: "gpw", MailboxPassword: "mpw",
	})
	if got != "a@b.com----gpw----mpw----" {
		t.Fatalf("got %q", got)
	}
}

func TestMergeMeta(t *testing.T) {
	base := CredentialMeta{Email: "a@b.com", MailboxRefreshToken: "old"}
	merged := MergeMeta(base, CredentialMeta{MailboxRefreshToken: "new", GPTPassword: "gpw"})
	if merged.MailboxRefreshToken != "new" || merged.GPTPassword != "gpw" || merged.Email != "a@b.com" {
		t.Fatalf("unexpected %+v", merged)
	}
}