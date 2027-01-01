# auto-team internal API (Dujiao / kawang)

Authenticated service-to-service API for mailbox registration and GPT stock reclassification.

## Authentication

- Header: `Authorization: Bearer <AUTOTEAM_INTERNAL_API_SECRET>`
- Secret from configuration only (`autoteam.internal_api_secret` / env `AUTOTEAM_INTERNAL_API_SECRET`), never committed.
- Integration must be enabled: `autoteam.enabled: true`.

## Base path

`/api/v1/internal/autoteam`

## GPT 普号交付格式

四段明文，**生成时固定用四个连字符 `----` 连接**：

`email----gpt_password----mailbox_password----totp_secret`

- 第四段为 **2FA / TOTP 密钥**（不是接码地址）。
- **解析**库存或回写时兼容字段之间使用 `---` 或 `----` 作为分隔（例如历史 `邮箱密码---2fa` 写法）。
- 输出交付内容时始终规范为 `----`。

`credential_meta` 中对应字段：`totp_secret`；缺失时另设 `totp_secret_missing: true`（可追踪，但已成功注册的库存仍在 GPT 商品上，不会退回可售普通邮箱）。

## Endpoints

### `GET /mailboxes`

List **available** ordinary mailbox stock on the configured mailbox product (registration pool).

Query:

| Field | Type | Description |
|-------|------|-------------|
| `after_id` | uint | Pagination cursor (exclusive), default 0 |
| `limit` | int | Max 500, default 100 |

Response `200`:

```json
{
  "items": [
    {
      "id": 123,
      "email": "user@example.com",
      "status": "available",
      "registration_holder": "",
      "registration_hold_reason": ""
    }
  ]
}
```

### `GET /mailboxes/by-email`

Fetch current credentials for an email across mailbox/GPT managed products.

Query: `email` (required)

Response `200` (excerpt):

```json
{
  "id": 123,
  "email": "user@example.com",
  "mailbox_password": "...",
  "client_id": "...",
  "mailbox_refresh_token": "...",
  "product_id": 23,
  "product_kind": "mailbox",
  "status": "registration_hold",
  "meta": {
    "email": "...",
    "gpt_password": "",
    "totp_secret": "",
    "totp_secret_missing": false
  }
}
```

### `POST /mailboxes/reserve`

Hold a mailbox so it cannot be sold during registration (`status` → `registration_hold`).

Body:

```json
{
  "card_secret_id": 123,
  "email": "",
  "holder": "job-uuid"
}
```

Either `card_secret_id` or `email` is required. `holder` is required (auto-team job id).

Response `200`:

```json
{ "card_secret_id": 123, "email": "user@example.com", "status": "registration_hold" }
```

### `POST /mailboxes/release`

Release a registration hold after **failed** registration (not allowed when hold reason is `reclassify_pending`).

Body: same shape as reserve (`holder` must match).

Response `200`: `{ "ok": true }`

### `PUT /mailboxes/mailbox-refresh-token`

Write back a rotated **mailbox** refresh token (updates `credential_meta` and mailbox-format `secret`).

Body:

```json
{
  "card_secret_id": 123,
  "email": "",
  "mailbox_refresh_token": "new-rt"
}
```

Response `200`: `{ "ok": true }`

### `POST /mailboxes/reclassify`

Move the **same unsold** card row to a GPT product and/or update GPT delivery `secret`.

Body:

```json
{
  "card_secret_id": 123,
  "holder": "job-uuid",
  "outcome": "registration_success",
  "gpt_password": "required-on-success",
  "gpt_refresh_token": "",
  "totp_secret": ""
}
```

`outcome` values:

| Value | Behavior |
|-------|----------|
| `registration_success` | Move to GPT product; write four-segment GPT delivery line |
| `registration_failure` | Release registration hold; stays ordinary mailbox |
| `gpt_rt_obtained` | Move from GPT without-RT to with-RT when `gpt_refresh_token` is set |
| `totp_obtained` | On an existing GPT product row, set `totp_secret` and rewrite delivery line |
| `reclassify_retry` | Retry a failed reclassify after `reclassify_pending` |

Request field **`totp_secret`**: TOTP / 2FA secret for the fourth segment.  
Deprecated alias (still accepted on input only): `pickup_address` → mapped to `totp_secret`.

Response `200`:

```json
{
  "ok": true,
  "report": { "missing_totp_secret": true }
}
```

- Do **not** invent a fourth segment when `totp_secret` is omitted; `missing_totp_secret: true` and `totp_secret_missing` in meta.
- Sold stock (`status=used`) always returns `409`.

When a move changes `product_id` (e.g. mailbox → GPT, GPT without RT → with RT), Dujiao also sets `sku_id` to the target product’s resolved stock SKU (typically `DEFAULT`). In-place updates such as `totp_obtained` do not change `sku_id`.

If reclassify fails after successful registration, the secret stays `registration_hold` with reason `reclassify_pending` and is **not** sellable as an ordinary mailbox.

## Configuration

```yaml
autoteam:
  enabled: true
  internal_api_secret: "<from-secret-manager>"
  mailbox_product_id: 23
  gpt_product_without_refresh_token_id: 0   # set in production
  gpt_product_with_refresh_token_id: 0      # set in production
  disable_microsoft_refresh_calls: true     # set false only when delivery-time refresh should call Microsoft
```

Environment overrides use underscore form, e.g. `AUTOTEAM_MAILBOX_PRODUCT_ID`.

## Delivery-time mailbox refresh

When `disable_microsoft_refresh_calls` is `false`, auto-delivery for managed products refreshes the mailbox RT before marking the card used. Failed refresh marks the card `exception` and selects another available card when possible.