package homedepot

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func TestListOrders_SinglePage(t *testing.T) {
	fixture := readFixture(t, "orderhistory_page1.json")
	var callCount int32
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&callCount, 1)
		if !strings.HasSuffix(r.URL.Path, "/orderhistory") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	})
	defer srv.Close()

	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	orders, err := client.ListOrders(context.Background(), start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(orders) != 2 {
		t.Fatalf("expected 2 orders, got %d", len(orders))
	}
	if orders[0].OrderOrigin != "online" {
		t.Errorf("orders[0].OrderOrigin = %q, want online", orders[0].OrderOrigin)
	}
	if orders[1].OrderOrigin != "instore" {
		t.Errorf("orders[1].OrderOrigin = %q, want instore", orders[1].OrderOrigin)
	}
	// Single page fits — should stop after 1 call for the year that matters
	// (the year loop still asks for 2026, so at most 1 call).
	if got := atomic.LoadInt32(&callCount); got != 1 {
		t.Errorf("expected 1 API call, got %d", got)
	}
}

func TestListOrders_MultiPagePaginates(t *testing.T) {
	// Total orderCount=3, pageSize=2 → expect 2 pages then stop.
	page1 := `{"orderCount":3,"orders":[
		{"orderOrigin":"online","orderNumbers":["A1"],"totalAmount":10},
		{"orderOrigin":"online","orderNumbers":["A2"],"totalAmount":20}
	]}`
	page2 := `{"orderCount":3,"orders":[
		{"orderOrigin":"online","orderNumbers":["A3"],"totalAmount":30}
	]}`
	var page int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch atomic.AddInt32(&page, 1) {
		case 1:
			_, _ = io.WriteString(w, page1)
		case 2:
			_, _ = io.WriteString(w, page2)
		default:
			t.Errorf("unexpected extra page request")
			_, _ = io.WriteString(w, `{"orderCount":3,"orders":[]}`)
		}
	}))
	defer srv.Close()

	// pagePauseDelay is 200ms, so 2 calls = ~200ms total — acceptable.
	client := NewClientWithCredentials(testCreds, nil, Config{
		BaseURL:  srv.URL,
		PageSize: 2,
	})

	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	orders, err := client.ListOrders(context.Background(), start, end)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(orders) != 3 {
		t.Fatalf("expected 3 orders across 2 pages, got %d", len(orders))
	}
	if got := atomic.LoadInt32(&page); got != 2 {
		t.Errorf("expected exactly 2 API calls, got %d", got)
	}
}

func TestListOrders_EndBeforeStart_Errors(t *testing.T) {
	client := NewClientWithCredentials(testCreds, nil, Config{})
	start := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	_, err := client.ListOrders(context.Background(), start, end)
	if err == nil {
		t.Fatal("expected error for end-before-start")
	}
}

func TestGetOrder_Online_SendsCorrectBody(t *testing.T) {
	var gotBody orderDetailsOnlineRequest
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/orderdetails") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write(readFixture(t, "orderdetails_online.json"))
	})
	defer srv.Close()

	summary := OrderSummary{
		OrderOrigin:  "online",
		OrderNumbers: []string{"WD-000-0001"},
	}
	detail, err := client.GetOrder(context.Background(), summary)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotBody.OrderDetailsRequest.SearchType != "online" {
		t.Errorf("searchType = %q, want online", gotBody.OrderDetailsRequest.SearchType)
	}
	if gotBody.OrderDetailsRequest.OrderNumber != "WD-000-0001" {
		t.Errorf("orderNumber = %q, want WD-000-0001", gotBody.OrderDetailsRequest.OrderNumber)
	}
	if gotBody.OrderDetailsRequest.RequestOriginatedFrom != "purchaseHistory" {
		t.Errorf("requestOriginatedFrom = %q, want purchaseHistory", gotBody.OrderDetailsRequest.RequestOriginatedFrom)
	}

	// And the response parses.
	if detail.OrderNumber != "WD-000-0001" {
		t.Errorf("parsed OrderNumber = %q, want WD-000-0001", detail.OrderNumber)
	}
	items := detail.AllLineItems()
	if len(items) != 2 {
		t.Fatalf("expected 2 line items, got %d", len(items))
	}
	if items[0].Description != "Sample Hammer" {
		t.Errorf("items[0].Description = %q, want Sample Hammer", items[0].Description)
	}
	// Second item has partial cancellation: 2 ordered, 1 cancelled → 1 purchased.
	if got := items[1].PurchasedQuantity(); got != 1 {
		t.Errorf("PurchasedQuantity() = %v, want 1", got)
	}
	// OriginalOrderedQty picks up the sic'd JSON key.
	if items[1].OriginalOrderedQty != 2 {
		t.Errorf("OriginalOrderedQty = %v, want 2 (the sic'd upstream key)", items[1].OriginalOrderedQty)
	}
}

func TestGetOrder_Instore_SendsCorrectBody(t *testing.T) {
	var gotBody orderDetailsInstoreRequest
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write(readFixture(t, "orderdetails_instore.json"))
	})
	defer srv.Close()

	summary := OrderSummary{
		OrderOrigin:    "instore",
		RegisterNumber: "5",
		StoreNumber:    "0000",
		TransactionID:  "TXN-000-0001",
		SalesDate:      "2026-06-02T00:00:00Z",
	}
	detail, err := client.GetOrder(context.Background(), summary)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotBody.OrderDetailsRequest.SearchType != "instore" {
		t.Errorf("searchType = %q, want instore", gotBody.OrderDetailsRequest.SearchType)
	}
	if gotBody.OrderDetailsRequest.RegisterNumber != "5" {
		t.Errorf("registerNumber = %q, want 5", gotBody.OrderDetailsRequest.RegisterNumber)
	}
	if gotBody.OrderDetailsRequest.SalesDate != "2026-06-02" {
		t.Errorf("salesDate = %q, want 2026-06-02 (truncated)", gotBody.OrderDetailsRequest.SalesDate)
	}
	if gotBody.OrderDetailsRequest.CustomerAccountID != "acct-000" {
		t.Errorf("customerAccountId = %q, want acct-000", gotBody.OrderDetailsRequest.CustomerAccountID)
	}
	if gotBody.OrderDetailsRequest.GroupAndSortBy.GroupBy != "fulfillmentType" {
		t.Errorf("groupAndSortBy.groupBy = %q, want fulfillmentType", gotBody.OrderDetailsRequest.GroupAndSortBy.GroupBy)
	}

	if detail.OrderOrigin != "instore" {
		t.Errorf("parsed OrderOrigin = %q, want instore", detail.OrderOrigin)
	}
}

func TestGetOrder_UnknownOrigin_Errors(t *testing.T) {
	client := NewClientWithCredentials(testCreds, nil, Config{})
	_, err := client.GetOrder(context.Background(), OrderSummary{OrderOrigin: "mars-outpost"})
	if err == nil {
		t.Fatal("expected error for unknown origin")
	}
}

func TestHealthCheck_HappyPath(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"orderCount":0,"orders":[]}`)
	})
	defer srv.Close()

	if err := client.HealthCheck(context.Background()); err != nil {
		t.Errorf("HealthCheck failed: %v", err)
	}
}

func TestHealthCheck_AuthFailure(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `no`)
	})
	defer srv.Close()

	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("expected error from HealthCheck on 401")
	}
}

func TestLineItem_PurchasedQuantity_NegativeClampsToZero(t *testing.T) {
	// Defensive: if cancelledQuantity somehow exceeds currentQuantity we don't
	// want to return a negative "you paid for -1 hammers".
	item := LineItem{CurrentQuantity: 1, CancelledQuantity: 3}
	if got := item.PurchasedQuantity(); got != 0 {
		t.Errorf("PurchasedQuantity() = %v, want 0 (clamped)", got)
	}
}

func TestTruncateDate(t *testing.T) {
	cases := map[string]string{
		"2026-06-15T00:00:00Z": "2026-06-15",
		"2026-06-15":           "2026-06-15",
		"short":                "short",
	}
	for in, want := range cases {
		if got := truncateDate(in); got != want {
			t.Errorf("truncateDate(%q) = %q, want %q", in, got, want)
		}
	}
}
