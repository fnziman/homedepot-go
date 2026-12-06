package homedepot

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// Pro (B2B) accounts reject order-history requests without the customer
// account ID ("OMS_GLOBAL_ERROR_00002 Invalid customer account number") and
// without the search fields homedepot.com sends ("B2B_ORDER_HISTORY_ERR_8001
// Purchase History -- Invalid Request").
func TestListOrders_SendsAccountAndSearchFields(t *testing.T) {
	var got map[string]map[string]any
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write([]byte(`{"orderCount":0,"orders":[]}`))
	})
	defer srv.Close()

	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	if _, err := client.ListOrders(context.Background(), start, end); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	req := got["orderHistoryRequest"]
	want := map[string]any{
		"customerAccountId": "acct-000",
		"sortBy":            "salesDate",
		"sortOrder":         "desc",
		"searchType":        "ORDERS",
		"searchValue":       "",
	}
	for k, v := range want {
		if req[k] != v {
			t.Errorf("orderHistoryRequest.%s = %#v, want %#v", k, req[k], v)
		}
	}
}

// Pro accounts return storeNumber/registerNumber/transactionId as numbers and
// label in-store receipts with the store name instead of "instore".
func TestListOrders_ParsesProAccountSummaries(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"orderCount":2,"orders":[
			{"orderOrigin":"online","orderNumbers":["WN000001"],"salesDate":"2026-06-10","storeNumber":200,"registerNumber":8,"transactionId":5678,"totalAmount":123.45},
			{"orderOrigin":"#0000, Sample Store","orderNumbers":[],"salesDate":"2026-06-05","storeNumber":100,"registerNumber":7,"transactionId":1234,"totalAmount":678.9}
		]}`))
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
	if orders[0].StoreNumber != "200" || orders[0].RegisterNumber != "8" || orders[0].TransactionID != "5678" {
		t.Errorf("online numeric fields = %q/%q/%q, want 200/8/5678", orders[0].StoreNumber, orders[0].RegisterNumber, orders[0].TransactionID)
	}
	if orders[0].IsInstore() {
		t.Error("online order reported as in-store")
	}
	if orders[1].StoreNumber != "100" || orders[1].RegisterNumber != "7" || orders[1].TransactionID != "1234" {
		t.Errorf("in-store numeric fields = %q/%q/%q, want 100/7/1234", orders[1].StoreNumber, orders[1].RegisterNumber, orders[1].TransactionID)
	}
	if !orders[1].IsInstore() {
		t.Error("store-labelled receipt not reported as in-store")
	}
}

func TestOrderSummary_IsInstore(t *testing.T) {
	cases := []struct {
		name string
		s    OrderSummary
		want bool
	}{
		{"consumer instore", OrderSummary{OrderOrigin: "instore"}, true},
		{"online", OrderSummary{OrderOrigin: "online", StoreNumber: "1", RegisterNumber: "2", TransactionID: "3"}, false},
		{"pro store label", OrderSummary{OrderOrigin: "#0100, Sample Store", StoreNumber: "100", RegisterNumber: "9", TransactionID: "4321"}, true},
		{"store label missing txn", OrderSummary{OrderOrigin: "#0100, Sample Store", StoreNumber: "100", RegisterNumber: "9"}, false},
		{"unknown with order number", OrderSummary{OrderOrigin: "mars", OrderNumbers: []string{"X"}, StoreNumber: "1", RegisterNumber: "2", TransactionID: "3"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.IsInstore(); got != tc.want {
				t.Errorf("IsInstore() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGetOrder_Online_SendsCustomerAccountID(t *testing.T) {
	var gotBody orderDetailsOnlineRequest
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write(readFixture(t, "orderdetails_online.json"))
	})
	defer srv.Close()

	if _, err := client.GetOrder(context.Background(), OrderSummary{OrderOrigin: "online", OrderNumbers: []string{"WD-000-0001"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotBody.OrderDetailsRequest.CustomerAccountID != "acct-000" {
		t.Errorf("customerAccountId = %q, want acct-000", gotBody.OrderDetailsRequest.CustomerAccountID)
	}
	if g := gotBody.OrderDetailsRequest.GroupAndSortBy; g == nil || g.GroupBy != "fulfillmentType" || !g.FilterResponse {
		t.Errorf("groupAndSortBy = %+v, want fulfillmentType/filterResponse", g)
	}
}

func TestGetOrder_ProStoreLabel_UsesInstoreRequest(t *testing.T) {
	var gotBody orderDetailsInstoreRequest
	client, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write(readFixture(t, "orderdetails_instore.json"))
	})
	defer srv.Close()

	summary := OrderSummary{
		OrderOrigin:    "#0000, Sample Store",
		StoreNumber:    "100",
		RegisterNumber: "7",
		TransactionID:  "1234",
		SalesDate:      "2026-06-05T00:00:00Z",
	}
	if _, err := client.GetOrder(context.Background(), summary); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotBody.OrderDetailsRequest.SearchType != "instore" {
		t.Errorf("searchType = %q, want instore", gotBody.OrderDetailsRequest.SearchType)
	}
	if gotBody.OrderDetailsRequest.TransactionID != "1234" {
		t.Errorf("transactionId = %q, want 1234", gotBody.OrderDetailsRequest.TransactionID)
	}
}

// Pro order details return storeNumber and skuNumber as numbers.
func TestGetOrder_ParsesNumericDetailFields(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"orderNumber":"WN000001","storeNumber":200,"orderOrigin":"online","grandTotalAmount":123.45,
			"fulfillmentGroups":[{"lineItems":[{"skuNumber":1001234567,"description":"Sample Item"}]}]}`))
	})
	defer srv.Close()

	detail, err := client.GetOrder(context.Background(), OrderSummary{OrderOrigin: "online", OrderNumbers: []string{"WN000001"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.StoreNumber != "200" {
		t.Errorf("StoreNumber = %q, want 200", detail.StoreNumber)
	}
	items := detail.AllLineItems()
	if len(items) != 1 || items[0].SKUNumber != "1001234567" {
		t.Fatalf("SKUNumber = %+v, want 1001234567", items)
	}
	if items[0].Description != "Sample Item" {
		t.Errorf("Description = %q, want Sample Item (other fields must still decode)", items[0].Description)
	}
}

// A returned line reports totalPrice 0 and currentQuantity 0; what was
// originally charged moves to the returned* fields. Callers need them to
// price a fully returned order's original charge.
func TestGetOrder_ParsesReturnedLineFields(t *testing.T) {
	client, srv := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"orderNumber":"WN000002","orderOrigin":"Online","grandTotalAmount":0,"returnTotal":-220.17,
			"fulfillmentGroups":[{"lineItems":[{"skuNumber":1001,"description":"Sample Item","unitPrice":200,"totalPrice":0,
			"currentQuantity":0,"orginalOrderedQuantity":1,"returnedQuantity":1,"returnedUnitPrice":200,"returnedTotalPrice":200}]}]}`))
	})
	defer srv.Close()

	detail, err := client.GetOrder(context.Background(), OrderSummary{OrderOrigin: "online", OrderNumbers: []string{"WN000002"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.ReturnTotal != -220.17 {
		t.Errorf("ReturnTotal = %v, want -220.17", detail.ReturnTotal)
	}
	items := detail.AllLineItems()
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	it := items[0]
	if it.ReturnedQuantity != 1 || it.ReturnedUnitPrice != 200 || it.ReturnedTotalPrice != 200 {
		t.Errorf("returned fields = %v/%v/%v, want 1/200/200", it.ReturnedQuantity, it.ReturnedUnitPrice, it.ReturnedTotalPrice)
	}
}
