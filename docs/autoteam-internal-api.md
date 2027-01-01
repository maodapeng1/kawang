# auto-team internal API (Dujiao / kawang)

Authenticated service-to-service API for mailbox registration and GPT stock reclassification.

## Authentication

- Header: `Authorization: Bearer <AUTOTEAM_INTERNAL_API_SECRET>`
- Secret from configuration only (`autoteam.internal_api_secret` / env `AUTOTEAM_INTERNAL_API_SECRET`), never committed.
- Integration must be enabled: `autoteam.enabled: true`.

## Base path

`/api/v1/internal/autoteam`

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

Response `200`:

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
  "registration_holder": "job-uuid",
  "registration_hold_reason": "registration",
  "meta": { "email": "...", "gpt_password": "", "pickup_address": "" }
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

Move the **same unsold** card row to a GPT product and rewrite delivery `secret`.

Body:

```json
{
  "card_secret_id": 123,
  "holder": "job-uuid",
  "outcome": "registration_success",
  "gpt_password": "required-on-success",
  "gpt_refresh_token": "",
  "pickup_address": ""
}
```

`outcome` values:

| Value | Behavior |
|-------|----------|
| `registration_success` | Move to GPT without-RT product (or with-RT if `gpt_refresh_token` set) |
| `registration_failure` | Release registration hold; stays ordinary mailbox |
| `gpt_rt_obtained` | Move from GPT without-RT to with-RT when `gpt_refresh_token` is set |
| `reclassify_retry` | Retry a failed reclassify after `reclassify_pending` |

GPT delivery secret format: `email----gpt_password----mailbox_password----pickup_address`

Response `200`:

```json
{
  "ok": true,
  "report": { "missing_pickup_address": true }
}
```

Sold stock (`status=used`) always returns `409`.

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

## Pickup address gap

Dujiao does not generate pickup addresses. If `pickup_address` is omitted on reclassify, the GPT secret is still created with an empty fourth segment and `report.missing_pickup_address: true`.