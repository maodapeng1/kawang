package upstream

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
)

func TestVip555AIAdapterSendsAPIKeyHeaderAndNotQuery(t *testing.T) {
	var sawHeader, sawQuery bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-API-Key") == "test-agent-key" {
			sawHeader = true
		}
		if strings.Contains(r.URL.RawQuery, "test-agent-key") || strings.Contains(r.URL.RawQuery, "api_key") {
			sawQuery = true
		}
		writeVip555AIJSON(w, http.StatusOK, 0, "ok", map[string]any{
			"agent_id": 12, "balance_cents": 7500, "credit_limit_cents": 0,
			"used_credit_cents": 0, "available_cents": 7500,
		}, "trace-account")
	}))
	defer server.Close()

	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "test-agent-key", Protocol: "vip555ai",
	}, t.TempDir())
	result, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if !sawHeader {
		t.Fatal("expected X-Agent-API-Key header")
	}
	if sawQuery {
		t.Fatal("API key must not appear in query string")
	}
	if result.Balance != "75.00" || result.Currency != "CNY" {
		t.Fatalf("unexpected ping result: %+v", result)
	}
}

func TestVip555AIListProductsConvertsPriceStockAndAvailability(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/v1/products" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		writeVip555AIJSON(w, http.StatusOK, 0, "ok", map[string]any{
			"agent": map[string]any{"id": 12, "name": "demo"},
			"list": []map[string]any{
				{
					"product_code": "plus", "product_name": "ChatGPT Plus",
					"price_cents": 11800, "price_set": true, "purchase_available": true,
					"stock_quantity": -1, "stock_status": "in_stock", "status": 1,
				},
				{
					"product_code": "ph_plus", "product_name": "Plus card",
					"price_cents": 9900, "price_set": true, "purchase_available": false,
					"stock_quantity": 0, "stock_status": "out_of_stock", "status": 1,
				},
				{
					"product_code": "pro50x", "product_name": "Pro50X",
					"price_cents": 0, "price_set": false, "purchase_available": true,
					"stock_quantity": 3, "status": 1,
				},
			},
		}, "trace-products")
	}))
	defer server.Close()

	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
	}, t.TempDir())
	result, err := adapter.ListProducts(context.Background(), ListProductsOpts{IncludeInactive: true})
	if err != nil {
		t.Fatalf("list products: %v", err)
	}
	if result.Total != 3 {
		t.Fatalf("expected 3 products, got %d", result.Total)
	}

	byCode := map[string]UpstreamProduct{}
	for _, item := range result.Items {
		byCode[item.Code] = item
	}
	plus := byCode["plus"]
	if plus.PriceAmount != "118.00" {
		t.Fatalf("price_cents conversion: got %s", plus.PriceAmount)
	}
	if !plus.IsActive || plus.SKUs[0].StockQuantity != -1 {
		t.Fatalf("unlimited stock product should stay active: %+v", plus)
	}
	paused := byCode["ph_plus"]
	if paused.IsActive || paused.SKUs[0].StockQuantity != 0 {
		t.Fatalf("purchase_available=false / stock 0 should be inactive: %+v", paused)
	}
	unset := byCode["pro50x"]
	if unset.IsActive {
		t.Fatalf("price_set=false or price_cents<=0 must not be purchasable")
	}
}

func TestVip555AIPurchaseSuccessAndIdempotentRecovery(t *testing.T) {
	var purchaseCalls atomic.Int32
	var lastKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/agent/v1/requests/"):
			if purchaseCalls.Load() == 0 {
				writeVip555AIJSON(w, http.StatusNotFound, 40400, "not found", nil, "trace-miss")
				return
			}
			writeVip555AIJSON(w, http.StatusOK, 0, "ok", map[string]any{
				"batch_id": 301, "product_code": "plus", "count": 1,
				"total_amount_cents": 11800, "unit_price_cents": 11800,
				"codes": []string{"CARD-RECOVER-1"}, "idempotency_key": lastKey,
			}, "trace-recover")
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/v1/cards/purchase":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			lastKey, _ = payload["idempotency_key"].(string)
			n := purchaseCalls.Add(1)
			if n == 1 {
				writeVip555AIJSON(w, http.StatusOK, 0, "ok", map[string]any{
					"batch_id": 301, "product_code": "plus", "count": 1,
					"total_amount_cents": 11800, "unit_price_cents": 11800,
					"codes": []string{"CARD-OK-1"},
				}, "trace-buy")
				return
			}
			t.Errorf("duplicate purchase call %d", n)
			writeVip555AIJSON(w, http.StatusOK, 0, "ok", map[string]any{
				"batch_id": 999, "codes": []string{"SHOULD-NOT-BUY"},
			}, "trace-dup")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
	}, t.TempDir())
	key := "purchase-12-ORDER001"
	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUCode: "plus", Quantity: 1, IdempotencyKey: key, DownstreamOrderNo: "ORDER001",
	})
	if err != nil {
		t.Fatalf("purchase: %v", err)
	}
	if !resp.OK || resp.OrderID != 301 || resp.Amount != "118.00" || resp.TraceID != "trace-buy" {
		t.Fatalf("unexpected purchase resp: %+v", resp)
	}
	if resp.Fulfillment == nil || resp.Fulfillment.Payload != "CARD-OK-1" {
		t.Fatalf("expected fulfillment payload, got %+v", resp.Fulfillment)
	}

	recovered, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUCode: "plus", Quantity: 1, IdempotencyKey: key, DownstreamOrderNo: "ORDER001",
	})
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if recovered.Fulfillment == nil || recovered.Fulfillment.Payload != "CARD-RECOVER-1" {
		t.Fatalf("expected recovered codes, got %+v", recovered)
	}
	if purchaseCalls.Load() != 1 {
		t.Fatalf("retry must not purchase again, calls=%d", purchaseCalls.Load())
	}
}

func TestVip555AIPurchaseTimeoutThenRecoverWithoutSecondCharge(t *testing.T) {
	var purchaseCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/agent/v1/requests/"):
			if purchaseCalls.Load() == 0 {
				writeVip555AIJSON(w, http.StatusNotFound, 40400, "not found", nil, "t0")
				return
			}
			writeVip555AIJSON(w, http.StatusOK, 0, "ok", map[string]any{
				"batch_id": 88, "product_code": "plus", "count": 1,
				"total_amount_cents": 11800, "codes": []string{"CARD-AFTER-TIMEOUT"},
			}, "trace-timeout-recover")
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/v1/cards/purchase":
			purchaseCalls.Add(1)
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("hijack not supported")
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Fatalf("hijack: %v", err)
			}
			_ = conn.Close()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
	}, t.TempDir())
	adapter.client.Timeout = 0
	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUCode: "plus", Quantity: 1, IdempotencyKey: "purchase-timeout-001",
	})
	if err != nil {
		t.Fatalf("expected recovery after timeout, got err %v", err)
	}
	if resp.Fulfillment == nil || resp.Fulfillment.Payload != "CARD-AFTER-TIMEOUT" {
		t.Fatalf("expected recovered payload, got %+v", resp)
	}
	if purchaseCalls.Load() != 1 {
		t.Fatalf("timeout recovery must not repurchase, calls=%d", purchaseCalls.Load())
	}
}

func TestVip555AIPurchaseHTTP200BusinessCode100307IsTerminal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeVip555AIJSON(w, http.StatusNotFound, 40400, "not found", nil, "t")
			return
		}
		writeVip555AIJSON(w, http.StatusOK, 100307, "product paused", nil, "trace-pause")
	}))
	defer server.Close()

	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
	}, t.TempDir())
	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUCode: "plus", Quantity: 1, IdempotencyKey: "purchase-pause-001",
	})
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if resp.OK || !resp.Terminal || resp.ErrorCode != "100307" || resp.TraceID != "trace-pause" {
		t.Fatalf("expected terminal 100307, got %+v", resp)
	}
}

func TestVip555AIPurchaseTerminalAuthAndBalanceErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   int
	}{
		{"balance", http.StatusBadRequest, 40000},
		{"auth", http.StatusForbidden, 40300},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					writeVip555AIJSON(w, http.StatusNotFound, 40400, "not found", nil, "t")
					return
				}
				writeVip555AIJSON(w, tc.status, tc.code, "denied", nil, "trace-term")
			}))
			defer server.Close()
			adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
				BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
			}, t.TempDir())
			resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
				SKUCode: "plus", Quantity: 1, IdempotencyKey: "purchase-term-001",
			})
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if resp.OK || !resp.Terminal || resp.TraceID != "trace-term" {
				t.Fatalf("expected terminal error, got %+v", resp)
			}
		})
	}
}

func TestVip555AIPurchase409QueriesOriginalRequest(t *testing.T) {
	var purchaseCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/agent/v1/requests/"):
			if purchaseCalls.Load() == 0 {
				writeVip555AIJSON(w, http.StatusNotFound, 40400, "not found", nil, "t")
				return
			}
			writeVip555AIJSON(w, http.StatusConflict, 40900, "in progress", map[string]any{"status": "processing"}, "trace-409")
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/v1/cards/purchase":
			purchaseCalls.Add(1)
			writeVip555AIJSON(w, http.StatusConflict, 40900, "in progress", nil, "trace-409")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
	}, t.TempDir())
	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUCode: "plus", Quantity: 1, IdempotencyKey: "purchase-409-0001",
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.OK || !resp.Retryable || resp.ErrorCode != "40900" {
		t.Fatalf("expected retryable 40900, got %+v", resp)
	}
}

func TestVip555AINonJSONIsUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeVip555AIJSON(w, http.StatusNotFound, 40400, "not found", nil, "t")
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("gateway down"))
	}))
	defer server.Close()
	adapter := NewVip555AIAdapter(&siteconnectiondomain.Connection{
		BaseURL: server.URL, ApiSecret: "k", Protocol: "vip555ai",
	}, t.TempDir())
	_, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		SKUCode: "plus", Quantity: 1, IdempotencyKey: "purchase-nonjson-1",
	})
	if err == nil {
		t.Fatal("non-JSON 5xx must be treated as unknown/error, not success")
	}
}

func TestBuildVip555AIPurchaseIdempotencyKey(t *testing.T) {
	key := BuildVip555AIPurchaseIdempotencyKey(12, "ORD-001")
	if !ValidVip555AIIdempotencyKey(key) || !strings.HasPrefix(key, "purchase-") {
		t.Fatalf("invalid key %q", key)
	}
}

func TestDujiaoNextAdapterStillConstructed(t *testing.T) {
	adapter, err := NewAdapter(&siteconnectiondomain.Connection{
		BaseURL: "https://example.com", Protocol: "dujiao-next", ApiKey: "k", ApiSecret: "s",
	}, t.TempDir())
	if err != nil {
		t.Fatalf("dujiao-next adapter: %v", err)
	}
	if _, ok := adapter.(*DujiaoNextAdapter); !ok {
		t.Fatalf("expected DujiaoNextAdapter, got %T", adapter)
	}
}

func writeVip555AIJSON(w http.ResponseWriter, status, code int, message string, data any, traceID string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code": code, "message": message, "data": data, "trace_id": traceID,
	})
}
