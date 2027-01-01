package domain

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

const SecretDelimiter = "----"

var gptSecretDelimiter = regexp.MustCompile(`-{3,4}`)

// CredentialMeta 持久化的邮箱/GPT 凭据（权威来源，交付时可不全部出现在 secret 明文里）。
type CredentialMeta struct {
	Email               string `json:"email,omitempty"`
	MailboxPassword     string `json:"mailbox_password,omitempty"`
	ClientID            string `json:"client_id,omitempty"`
	MailboxRefreshToken string `json:"mailbox_refresh_token,omitempty"`
	GPTPassword         string `json:"gpt_password,omitempty"`
	TotpSecret          string `json:"totp_secret,omitempty"`
	GPTRefreshToken     string `json:"gpt_refresh_token,omitempty"`
	TotpSecretMissing   bool   `json:"totp_secret_missing,omitempty"`
}

var ErrInvalidCredentialFormat = errors.New("invalid credential format")

// ParseMailboxSecret 解析 Outlook 邮箱库存格式：email----mailbox_password----client_id----mailbox_refresh_token。
func ParseMailboxSecret(secret string) (*CredentialMeta, error) {
	parts := strings.Split(strings.TrimSpace(secret), SecretDelimiter)
	if len(parts) != 4 {
		return nil, ErrInvalidCredentialFormat
	}
	email := strings.TrimSpace(parts[0])
	if email == "" {
		return nil, ErrInvalidCredentialFormat
	}
	return &CredentialMeta{
		Email:               email,
		MailboxPassword:     strings.TrimSpace(parts[1]),
		ClientID:            strings.TrimSpace(parts[2]),
		MailboxRefreshToken: strings.TrimSpace(parts[3]),
	}, nil
}

// FormatMailboxSecret 还原邮箱商品交付/库存格式。
func FormatMailboxSecret(meta CredentialMeta) string {
	return strings.Join([]string{
		meta.Email,
		meta.MailboxPassword,
		meta.ClientID,
		meta.MailboxRefreshToken,
	}, SecretDelimiter)
}

// ParseGPTDeliverySecret 解析 GPT 普号交付格式：email----gpt_password----mailbox_password----totp_secret。
// 生成分隔符固定为 ----；解析时兼容字段间使用 --- 或 ----。
func ParseGPTDeliverySecret(secret string) (*CredentialMeta, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, ErrInvalidCredentialFormat
	}
	parts := gptSecretDelimiter.Split(secret, 4)
	if len(parts) != 4 {
		return nil, ErrInvalidCredentialFormat
	}
	email := strings.TrimSpace(parts[0])
	if email == "" {
		return nil, ErrInvalidCredentialFormat
	}
	return &CredentialMeta{
		Email:           email,
		GPTPassword:     strings.TrimSpace(parts[1]),
		MailboxPassword: strings.TrimSpace(parts[2]),
		TotpSecret:      strings.TrimSpace(parts[3]),
	}, nil
}

// FormatGPTDeliverySecret 生成 GPT 商品交付 secret（四段，固定 ---- 连接）；totp_secret 为空时第四段留空。
func FormatGPTDeliverySecret(meta CredentialMeta) string {
	return strings.Join([]string{
		meta.Email,
		meta.GPTPassword,
		meta.MailboxPassword,
		meta.TotpSecret,
	}, SecretDelimiter)
}

// MergeMeta 以 base 为准合并 overlay 中非空字段。
func MergeMeta(base, overlay CredentialMeta) CredentialMeta {
	out := base
	if overlay.Email != "" {
		out.Email = overlay.Email
	}
	if overlay.MailboxPassword != "" {
		out.MailboxPassword = overlay.MailboxPassword
	}
	if overlay.ClientID != "" {
		out.ClientID = overlay.ClientID
	}
	if overlay.MailboxRefreshToken != "" {
		out.MailboxRefreshToken = overlay.MailboxRefreshToken
	}
	if overlay.GPTPassword != "" {
		out.GPTPassword = overlay.GPTPassword
	}
	if overlay.TotpSecret != "" {
		out.TotpSecret = overlay.TotpSecret
	}
	if overlay.GPTRefreshToken != "" {
		out.GPTRefreshToken = overlay.GPTRefreshToken
	}
	if overlay.TotpSecretMissing {
		out.TotpSecretMissing = true
	} else if overlay.TotpSecret != "" {
		out.TotpSecretMissing = false
	}
	return out
}

func DecodeCredentialMeta(raw string) (CredentialMeta, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return CredentialMeta{}, nil
	}
	var meta CredentialMeta
	var legacy struct {
		PickupAddress string `json:"pickup_address,omitempty"`
	}
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return CredentialMeta{}, err
	}
	_ = json.Unmarshal([]byte(raw), &legacy)
	if meta.TotpSecret == "" && strings.TrimSpace(legacy.PickupAddress) != "" {
		meta.TotpSecret = strings.TrimSpace(legacy.PickupAddress)
	}
	return meta, nil
}

func EncodeCredentialMeta(meta CredentialMeta) (string, error) {
	if meta == (CredentialMeta{}) {
		return "", nil
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ResolveMeta 从 DB 记录合并 meta 与 secret 明文（兼容历史仅明文入库的数据）。
func ResolveMeta(secret string, metaJSON string, productKind string) (CredentialMeta, error) {
	meta, err := DecodeCredentialMeta(metaJSON)
	if err != nil {
		return CredentialMeta{}, err
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return meta, nil
	}
	switch productKind {
	case ProductKindMailbox:
		parsed, err := ParseMailboxSecret(secret)
		if err != nil {
			return meta, err
		}
		return MergeMeta(*parsed, meta), nil
	case ProductKindGPTNoRT, ProductKindGPTWithRT:
		parsed, err := ParseGPTDeliverySecret(secret)
		if err != nil {
			return meta, err
		}
		return MergeMeta(*parsed, meta), nil
	default:
		if meta.Email != "" {
			return meta, nil
		}
		if parsed, err := ParseMailboxSecret(secret); err == nil {
			return MergeMeta(*parsed, meta), nil
		}
		if parsed, err := ParseGPTDeliverySecret(secret); err == nil {
			return MergeMeta(*parsed, meta), nil
		}
		return meta, nil
	}
}

const (
	ProductKindMailbox   = "mailbox"
	ProductKindGPTNoRT   = "gpt_no_rt"
	ProductKindGPTWithRT = "gpt_with_rt"
)