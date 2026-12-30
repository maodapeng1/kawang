package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/logger"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

const (
	vip555aiAPIPrefix         = "/api/agent/v1"
	vip555aiHeaderAPIKey      = "X-Agent-API-Key"
	vip555aiPurchaseKeyPrefix = "purchase-"
	vip555aiMaxPurchaseCount  = 100
	vip555aiMinIdempotencyLen = 8
	vip555aiMaxIdempotencyLen = 128
)

var vip555aiIdempotencyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{7,127}$`)

// Vip555AIAdapter 对接 vip555ai.com Agent API v1（卡密采购）。
type Vip555AIAdapter struct {
	baseURL    string
	apiKey     string
	uploadsDir string
	client     *http.Client
}

type vip555aiEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	TraceID string          `json:"trace_id"`
}

type vip555aiCallResult struct {
	HTTPStatus int
	Envelope   vip555aiEnvelope
	RawBody    []byte
	JSONOK     bool
}

type vip555aiAccountData struct {
	AgentID          uint64 `json:"agent_id"`
	BalanceCents     int64  `json:"balance_cents"`
	CreditLimitCents int64  `json:"credit_limit_cents"`
	UsedCreditCents  int64  `json:"used_credit_cents"`
	AvailableCents   int64  `json:"available_cents"`
}

type vip555aiProduct struct {
	Code              string `json:"code"`
	ProductCode       string `json:"product_code"`
	Name              string `json:"name"`
	ProductName       string `json:"product_name"`
	DurationDays      int    `json:"duration_days"`
	PriceCents        int64  `json:"price_cents"`
	PriceYuan         string `json:"price_yuan"`
	PriceSet          bool   `json:"price_set"`
	PurchaseAvailable bool   `json:"purchase_available"`
	StockQuantity     int    `json:"stock_quantity"`
	StockStatus       string `json:"stock_status"`
	Status            *int   `json:"status"`
	Description       string `json:"description"`
	DisabledReason    string `json:"disabled_reason"`
}

type vip555aiProductsData struct {
	Agent struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	} `json:"agent"`
	List []vip555aiProduct `json:"list"`
}

type vip555aiPurchaseData struct {
	BatchID          uint64   `json:"batch_id"`
	ProductCode      string   `json:"product_code"`
	Count            int      `json:"count"`
	UnitPriceCents   int64    `json:"unit_price_cents"`
	TotalAmountCents int64    `json:"total_amount_cents"`
	Codes            []string `json:"codes"`
	IdempotencyKey   string   `json:"idempotency_key"`
}

type vip555aiBatchData struct {
	Batch struct {
		ID               uint64 `json:"id"`
		ProductCode      string `json:"product_code"`
		TotalCount       int    `json:"total_count"`
		UnitPriceCents   int64  `json:"unit_price_cents"`
		TotalAmountCents int64  `json:"total_amount_cents"`
	} `json:"batch"`
	Codes []struct {
		Code   string `json:"code"`
		Status string `json:"status"`
	} `json:"codes"`
	Count int `json:"count"`
}

// NewVip555AIAdapter 创建 vip555ai 适配器。API Key 取自解密后的 ApiSecret，不写入日志。
func NewVip555AIAdapter(conn *siteconnectiondomain.Connection, uploadsDir string) *Vip555AIAdapter {
	key := strings.TrimSpace(conn.ApiSecret)
	if key == "" {
		key = strings.TrimSpace(conn.ApiKey)
	}
	return &Vip555AIAdapter{
		baseURL:    strings.TrimRight(conn.BaseURL, "/"),
		apiKey:     key,
		uploadsDir: uploadsDir,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Ping 通过 GET /account 探测连接，失败时回退 GET /products。
func (a *Vip555AIAdapter) Ping(ctx context.Context) (*PingResult, error) {
	result, err := a.doJSON(ctx, http.MethodGet, vip555aiAPIPrefix+"/account", nil)
	if err == nil && result.HTTPStatus == http.StatusOK && result.JSONOK && result.Envelope.Code == 0 {
		var data vip555aiAccountData
		if len(result.Envelope.Data) > 0 {
			_ = json.Unmarshal(result.Envelope.Data, &data)
		}
		return &PingResult{
			SiteName:        "vip555ai",
			ProtocolVersion: "v1",
			UserID:          uint(data.AgentID),
			Balance:         centsToYuanString(data.AvailableCents),
			Currency:        "CNY",
			MemberLevel: map[string]interface{}{
				"agent_id":           data.AgentID,
				"balance_cents":      data.BalanceCents,
				"available_cents":    data.AvailableCents,
				"credit_limit_cents": data.CreditLimitCents,
			},
		}, nil
	}

	products, prodErr := a.doJSON(ctx, http.MethodGet, vip555aiAPIPrefix+"/products", nil)
	if prodErr != nil {
		if err != nil {
			return nil, err
		}
		return nil, prodErr
	}
	if products.HTTPStatus != http.StatusOK || !products.JSONOK || products.Envelope.Code != 0 {
		if err != nil {
			return nil, fmt.Errorf("vip555ai ping failed: %s", vip555aiSafeError(result, err))
		}
		return nil, fmt.Errorf("vip555ai ping failed: http=%d code=%d", products.HTTPStatus, products.Envelope.Code)
	}
	var data vip555aiProductsData
	_ = json.Unmarshal(products.Envelope.Data, &data)
	siteName := "vip555ai"
	if strings.TrimSpace(data.Agent.Name) != "" {
		siteName = data.Agent.Name
	}
	return &PingResult{
		SiteName:        siteName,
		ProtocolVersion: "v1",
		UserID:          uint(data.Agent.ID),
		Currency:        "CNY",
	}, nil
}

// ListCategories vip555ai 无分类接口。
func (a *Vip555AIAdapter) ListCategories(ctx context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Supported: false, Categories: []UpstreamCategory{}}, nil
}

// ListProducts 拉取当前代理可见商品。
func (a *Vip555AIAdapter) ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error) {
	items, err := a.fetchProducts(ctx)
	if err != nil {
		return nil, err
	}
	return &ProductListResult{
		Total:            len(items),
		Items:            items,
		IncludesInactive: true,
	}, nil
}

// GetProduct 按合成数字 ID 查找商品（由 product_code 稳定哈希得到）。
func (a *Vip555AIAdapter) GetProduct(ctx context.Context, productID uint) (*UpstreamProduct, error) {
	items, err := a.fetchProducts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].ID == productID {
			product := items[i]
			if !product.IsActive {
				return &product, nil
			}
			return &product, nil
		}
	}
	return nil, ErrUpstreamProductDeleted
}

// CreateOrder 按 product_code 购买卡密，并在结果不确定时用原幂等号查询恢复。
func (a *Vip555AIAdapter) CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	productCode := strings.TrimSpace(req.SKUCode)
	if productCode == "" {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "40000",
			ErrorMessage: "missing product_code",
			Terminal:     true,
		}, nil
	}
	count := req.Quantity
	if count < 1 {
		count = 1
	}
	if count > vip555aiMaxPurchaseCount {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "40000",
			ErrorMessage: "purchase count must be 1-100",
			Terminal:     true,
		}, nil
	}
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if !ValidVip555AIIdempotencyKey(idempotencyKey) {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "40000",
			ErrorMessage: "invalid idempotency_key",
			Terminal:     true,
		}, nil
	}

	if recovered, done := a.recoverPurchase(ctx, idempotencyKey); done {
		return recovered, nil
	}

	body := map[string]interface{}{
		"product_code":    productCode,
		"count":           count,
		"idempotency_key": idempotencyKey,
	}
	if remark := strings.TrimSpace(req.DownstreamOrderNo); remark != "" {
		if len(remark) > 255 {
			remark = remark[:255]
		}
		body["remark"] = remark
	}

	result, err := a.doJSON(ctx, http.MethodPost, vip555aiAPIPrefix+"/cards/purchase", body)
	if err != nil || result == nil || !result.JSONOK || result.HTTPStatus >= 500 || result.HTTPStatus == http.StatusTooManyRequests {
		if recovered, done := a.recoverPurchase(ctx, idempotencyKey); done {
			return recovered, nil
		}
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("vip555ai purchase result unknown: http=%d", statusOrZero(result))
	}

	if result.HTTPStatus == http.StatusConflict || result.Envelope.Code == 40900 {
		if recovered, done := a.recoverPurchase(ctx, idempotencyKey); done {
			return recovered, nil
		}
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "40900",
			ErrorMessage: vip555aiMessage(result, "purchase in progress"),
			TraceID:      result.Envelope.TraceID,
			Retryable:    true,
		}, nil
	}

	if result.HTTPStatus == http.StatusOK && result.Envelope.Code == 0 {
		return a.purchaseSuccessResp(result)
	}

	if recovered, done := a.recoverPurchase(ctx, idempotencyKey); done {
		return recovered, nil
	}

	return a.purchaseErrorResp(result), nil
}

// GetOrder 通过批次 ID 读取已购卡密，用于轮询兜底交付。
func (a *Vip555AIAdapter) GetOrder(ctx context.Context, orderID uint) (*UpstreamOrderDetail, error) {
	if orderID == 0 {
		return nil, fmt.Errorf("missing vip555ai batch id")
	}
	path := fmt.Sprintf("%s/card-batches/%d", vip555aiAPIPrefix, orderID)
	result, err := a.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if result.HTTPStatus != http.StatusOK || !result.JSONOK || result.Envelope.Code != 0 {
		return nil, fmt.Errorf("vip555ai get batch failed: http=%d code=%d", result.HTTPStatus, result.Envelope.Code)
	}
	var data vip555aiBatchData
	if err := json.Unmarshal(result.Envelope.Data, &data); err != nil {
		return nil, fmt.Errorf("vip555ai decode batch: %w", err)
	}
	codes := make([]string, 0, len(data.Codes))
	for _, item := range data.Codes {
		if strings.TrimSpace(item.Code) != "" {
			codes = append(codes, item.Code)
		}
	}
	now := time.Now()
	amountCents := data.Batch.TotalAmountCents
	return &UpstreamOrderDetail{
		OrderID:  uint(data.Batch.ID),
		OrderNo:  strconv.FormatUint(data.Batch.ID, 10),
		Status:   "delivered",
		Amount:   centsToYuanString(amountCents),
		Currency: "CNY",
		Fulfillment: &UpstreamFulfillment{
			Type:        "auto",
			Status:      "delivered",
			Payload:     strings.Join(codes, "\n"),
			DeliveredAt: &now,
		},
	}, nil
}

// CancelOrder vip555ai 购卡成功后不支持取消。
func (a *Vip555AIAdapter) CancelOrder(ctx context.Context, orderID uint) error {
	return fmt.Errorf("vip555ai does not support cancel")
}

// DownloadImage vip555ai 商品无图片资源。
func (a *Vip555AIAdapter) DownloadImage(ctx context.Context, imageURL string) (string, error) {
	return "", fmt.Errorf("vip555ai does not provide product images")
}

func (a *Vip555AIAdapter) fetchProducts(ctx context.Context) ([]UpstreamProduct, error) {
	result, err := a.doJSON(ctx, http.MethodGet, vip555aiAPIPrefix+"/products", nil)
	if err != nil {
		return nil, err
	}
	if result.HTTPStatus != http.StatusOK || !result.JSONOK || result.Envelope.Code != 0 {
		return nil, fmt.Errorf("vip555ai list products failed: http=%d code=%d message=%s", result.HTTPStatus, result.Envelope.Code, result.Envelope.Message)
	}
	var data vip555aiProductsData
	if len(result.Envelope.Data) > 0 {
		if err := json.Unmarshal(result.Envelope.Data, &data); err != nil {
			return nil, fmt.Errorf("vip555ai decode products: %w", err)
		}
	}
	items := make([]UpstreamProduct, 0, len(data.List))
	seen := make(map[uint]string, len(data.List))
	for _, raw := range data.List {
		product := mapVip555AIProduct(raw)
		if prev, ok := seen[product.ID]; ok && prev != product.Code {
			logger.Warnw("vip555ai_product_id_collision", "product_code", product.Code)
		}
		seen[product.ID] = product.Code
		items = append(items, product)
	}
	return items, nil
}

func mapVip555AIProduct(raw vip555aiProduct) UpstreamProduct {
	code := strings.TrimSpace(raw.ProductCode)
	if code == "" {
		code = strings.TrimSpace(raw.Code)
	}
	name := strings.TrimSpace(raw.ProductName)
	if name == "" {
		name = strings.TrimSpace(raw.Name)
	}
	if name == "" {
		name = code
	}
	priceYuan := centsToYuanString(raw.PriceCents)
	statusEnabled := raw.Status == nil || *raw.Status == 1
	purchasable := statusEnabled && raw.PurchaseAvailable && raw.PriceSet && raw.PriceCents > 0
	stockQty := raw.StockQuantity
	stockStatus := strings.TrimSpace(raw.StockStatus)
	if stockQty == -1 {
		stockStatus = "in_stock"
	} else if stockQty == 0 {
		stockStatus = "out_of_stock"
		purchasable = false
	} else if stockStatus == "" {
		stockStatus = "in_stock"
	}
	id := Vip555AIProductNumericID(code)
	sku := UpstreamSKU{
		ID:            id,
		SKUCode:       code,
		PriceAmount:   priceYuan,
		StockStatus:   stockStatus,
		StockQuantity: stockQty,
		IsActive:      purchasable,
	}
	return UpstreamProduct{
		ID:              id,
		Code:            code,
		Title:           jsonmap.JSON{"zh-CN": name, "en-US": name},
		Description:     jsonmap.JSON{"zh-CN": raw.Description, "en-US": raw.Description},
		PriceAmount:     priceYuan,
		Currency:        "CNY",
		FulfillmentType: "auto",
		IsActive:        purchasable,
		SKUs:            []UpstreamSKU{sku},
		UpdatedAt:       time.Now(),
	}
}

func (a *Vip555AIAdapter) recoverPurchase(ctx context.Context, idempotencyKey string) (*CreateUpstreamOrderResp, bool) {
	path := vip555aiAPIPrefix + "/requests/" + url.PathEscape(idempotencyKey)
	result, err := a.doJSON(ctx, http.MethodGet, path, nil)
	if err != nil || result == nil || !result.JSONOK {
		return nil, false
	}
	if result.HTTPStatus == http.StatusConflict || result.Envelope.Code == 40900 {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "40900",
			ErrorMessage: vip555aiMessage(result, "purchase in progress"),
			TraceID:      result.Envelope.TraceID,
			Retryable:    true,
		}, true
	}
	if result.HTTPStatus == http.StatusNotFound || result.Envelope.Code == 40400 {
		return nil, false
	}
	if result.HTTPStatus == http.StatusForbidden || result.Envelope.Code == 40300 {
		// 查询权限不足时不能据此判定购买失败，交由购买接口本身给出结论。
		return nil, false
	}
	if result.HTTPStatus == http.StatusOK && result.Envelope.Code == 0 {
		resp, convErr := a.purchaseSuccessResp(result)
		if convErr != nil {
			return nil, false
		}
		return resp, true
	}
	if result.Envelope.Code == 40000 || result.HTTPStatus == http.StatusBadRequest {
		return a.purchaseErrorResp(result), true
	}
	return nil, false
}

func (a *Vip555AIAdapter) purchaseSuccessResp(result *vip555aiCallResult) (*CreateUpstreamOrderResp, error) {
	var data vip555aiPurchaseData
	if err := json.Unmarshal(result.Envelope.Data, &data); err != nil {
		return nil, fmt.Errorf("vip555ai decode purchase: %w", err)
	}
	if len(data.Codes) == 0 {
		return nil, fmt.Errorf("vip555ai purchase succeeded without codes")
	}
	now := time.Now()
	amountCents := data.TotalAmountCents
	if amountCents <= 0 && data.UnitPriceCents > 0 && data.Count > 0 {
		amountCents = data.UnitPriceCents * int64(data.Count)
	}
	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderID:  uint(data.BatchID),
		OrderNo:  strconv.FormatUint(data.BatchID, 10),
		Status:   "delivered",
		Amount:   centsToYuanString(amountCents),
		Currency: "CNY",
		TraceID:  result.Envelope.TraceID,
		Fulfillment: &UpstreamFulfillment{
			Type:        "auto",
			Status:      "delivered",
			Payload:     strings.Join(data.Codes, "\n"),
			DeliveredAt: &now,
		},
	}, nil
}

func (a *Vip555AIAdapter) purchaseErrorResp(result *vip555aiCallResult) *CreateUpstreamOrderResp {
	code := result.Envelope.Code
	terminal := vip555aiTerminalCode(code) || result.HTTPStatus == http.StatusForbidden || result.HTTPStatus == http.StatusBadRequest
	retryable := !terminal
	if result.HTTPStatus == http.StatusTooManyRequests || result.HTTPStatus >= 500 || code == 40900 || code == 42900 || code == 50000 {
		terminal = false
		retryable = true
	}
	return &CreateUpstreamOrderResp{
		OK:           false,
		ErrorCode:    strconv.Itoa(code),
		ErrorMessage: vip555aiMessage(result, "purchase failed"),
		TraceID:      result.Envelope.TraceID,
		Retryable:    retryable,
		Terminal:     terminal,
	}
}

func (a *Vip555AIAdapter) doJSON(ctx context.Context, method, path string, body interface{}) (*vip555aiCallResult, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal request body: %w", err)
		}
	}

	reqURL := a.baseURL + path
	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set(vip555aiHeaderAPIKey, a.apiKey)
	if bodyBytes != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	out := &vip555aiCallResult{HTTPStatus: resp.StatusCode, RawBody: respBody}
	if err := json.Unmarshal(respBody, &out.Envelope); err != nil {
		logger.Warnw("vip555ai_non_json_response",
			"method", method, "path", path, "status", resp.StatusCode)
		return out, nil
	}
	out.JSONOK = true
	if resp.StatusCode != http.StatusOK || out.Envelope.Code != 0 {
		logger.Warnw("vip555ai_request_error",
			"method", method, "path", path,
			"status", resp.StatusCode, "code", out.Envelope.Code,
			"trace_id", out.Envelope.TraceID)
	}
	return out, nil
}

// Vip555AIProductNumericID 将字符串 product_code 稳定映射为非零 uint，兼容现有数字 ID 字段。
func Vip555AIProductNumericID(productCode string) uint {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(productCode)))
	id := uint(h.Sum32())
	if id == 0 {
		return 1
	}
	return id
}

// ValidVip555AIIdempotencyKey 校验 Agent API 幂等号格式。
func ValidVip555AIIdempotencyKey(key string) bool {
	if len(key) < vip555aiMinIdempotencyLen || len(key) > vip555aiMaxIdempotencyLen {
		return false
	}
	return vip555aiIdempotencyPattern.MatchString(key)
}

// BuildVip555AIPurchaseIdempotencyKey 生成确定性购买幂等号，重试必须复用同一值。
func BuildVip555AIPurchaseIdempotencyKey(procurementOrderID uint, localOrderNo string) string {
	sanitized := sanitizeVip555AIIdempotencyPart(localOrderNo)
	key := fmt.Sprintf("%s%d-%s", vip555aiPurchaseKeyPrefix, procurementOrderID, sanitized)
	if len(key) > vip555aiMaxIdempotencyLen {
		key = key[:vip555aiMaxIdempotencyLen]
	}
	if !ValidVip555AIIdempotencyKey(key) {
		key = fmt.Sprintf("%s%d-order", vip555aiPurchaseKeyPrefix, procurementOrderID)
	}
	return key
}

func sanitizeVip555AIIdempotencyPart(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "order"
	}
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == ':', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "order"
	}
	return out
}

func centsToYuanString(cents int64) string {
	return decimal.NewFromInt(cents).Div(decimal.NewFromInt(100)).StringFixed(2)
}

func vip555aiTerminalCode(code int) bool {
	switch code {
	case 40000, 40300, 100307:
		return true
	default:
		return false
	}
}

func vip555aiMessage(result *vip555aiCallResult, fallback string) string {
	if result == nil {
		return fallback
	}
	if strings.TrimSpace(result.Envelope.Message) != "" {
		return result.Envelope.Message
	}
	return fallback
}

func vip555aiSafeError(result *vip555aiCallResult, err error) string {
	if err != nil {
		return err.Error()
	}
	if result == nil {
		return "unknown"
	}
	return fmt.Sprintf("http=%d code=%d", result.HTTPStatus, result.Envelope.Code)
}

func statusOrZero(result *vip555aiCallResult) int {
	if result == nil {
		return 0
	}
	return result.HTTPStatus
}
