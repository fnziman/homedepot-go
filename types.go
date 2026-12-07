package homedepot

// OrderSummary is one entry from the /orderhistory response. The field set is
// deliberately small — this is only what's needed to (a) render a listing and
// (b) request full details later.
type OrderSummary struct {
	OrderOrigin    string   `json:"orderOrigin"` // "online", "instore", or a store label on Pro accounts
	OrderNumbers   []string `json:"orderNumbers"`
	SalesDate      string   `json:"salesDate"`
	StoreNumber    string   `json:"storeNumber"`
	StoreName      string   `json:"storeName"`
	TotalAmount    float64  `json:"totalAmount"`
	OrderStatus    string   `json:"orderStatus"`
	RegisterNumber string   `json:"registerNumber"` // in-store only
	TransactionID  string   `json:"transactionId"`  // in-store only
}

// OrderDetail is the response from /orderdetails for a single order. The
// commented-out fields are present in real responses but unused by itemize
// (kept in the JSON so nothing breaks if we start using them later).
type OrderDetail struct {
	OrderNumber       string             `json:"orderNumber"`
	CustomerAccountID string             `json:"customerAccountId"`
	UserID            string             `json:"userId"`
	OrderOrigin       string             `json:"orderOrigin"`
	StatusDescription string             `json:"statusDescription"`
	SalesDate         string             `json:"salesDate"`
	SubTotalAmount    float64            `json:"subTotalAmount"`
	TaxTotalAmount    float64            `json:"taxTotalAmount"`
	GrandTotalAmount  float64            `json:"grandTotalAmount"`
	ReturnTotal       float64            `json:"returnTotal"` // negative sum of returned amounts; 0 when nothing was returned
	ShippingCharge    float64            `json:"shippingCharge"`
	DeliveryCharge    float64            `json:"deliveryCharge"`
	StoreNumber       string             `json:"storeNumber"`
	StoreName         string             `json:"storeName"`
	FulfillmentGroups []FulfillmentGroup `json:"fulfillmentGroups"`
}

// AllLineItems flattens line items across every fulfillment group.
func (o OrderDetail) AllLineItems() []LineItem {
	var out []LineItem
	for _, g := range o.FulfillmentGroups {
		out = append(out, g.LineItems...)
	}
	return out
}

// FulfillmentGroup groups line items by fulfillment method (ship-to-home,
// BOPIS, etc.). We only care about the line items for categorization.
type FulfillmentGroup struct {
	LineItems []LineItem `json:"lineItems"`
}

// LineItem is a single purchased item.
//
// Notable API quirk: OriginalOrderedQty maps to the API field
// "orginalOrderedQuantity" — that spelling with the missing "i" is the
// upstream typo, not ours.
type LineItem struct {
	THDSKU             string  `json:"thdSku"`
	LineID             string  `json:"lineId"`
	SKUNumber          string  `json:"skuNumber"`
	ModelNumber        string  `json:"modelNumber"`
	BrandName          string  `json:"brandName"`
	Description        string  `json:"description"`
	UnitPrice          float64 `json:"unitPrice"`
	TotalPrice         float64 `json:"totalPrice"`
	ShippingCharge     float64 `json:"shippingCharge"`
	CurrentQuantity    float64 `json:"currentQuantity"`
	OriginalOrderedQty float64 `json:"orginalOrderedQuantity"` // sic — upstream typo
	CancelledQuantity  float64 `json:"cancelledQuantity"`
	// Returned* describe units returned after purchase. A returned unit
	// leaves CurrentQuantity and TotalPrice, so the original charge for the
	// line is TotalPrice + ReturnedTotalPrice.
	ReturnedQuantity   float64 `json:"returnedQuantity"`
	ReturnedUnitPrice  float64 `json:"returnedUnitPrice"`
	ReturnedTotalPrice float64 `json:"returnedTotalPrice"`
	IsGiftCard         bool    `json:"isGiftCard"`
	ImageURL           string  `json:"imageUrl"`
	UPCCode            string  `json:"upcCode"`
	StatusDescription  string  `json:"statusDescription"`
}

// PurchasedQuantity is CurrentQuantity minus CancelledQuantity, clamped at
// zero. Use this in preference to CurrentQuantity when computing what the
// customer actually paid for.
func (i LineItem) PurchasedQuantity() float64 {
	q := i.CurrentQuantity - i.CancelledQuantity
	if q < 0 {
		return 0
	}
	return q
}

// -- Internal request/response bodies ----------------------------------------

type orderHistoryRequest struct {
	OrderHistoryRequest orderHistoryRequestBody `json:"orderHistoryRequest"`
}

// orderHistoryRequestBody mirrors what homedepot.com sends. Pro (B2B)
// accounts reject requests that omit customerAccountId or the sort/search
// fields; consumer accounts accept them.
type orderHistoryRequestBody struct {
	CustomerAccountID string `json:"customerAccountId,omitempty"`
	PageSize          int    `json:"pageSize"`
	PageNumber        int    `json:"pageNumber"`
	StartDate         string `json:"startDate"`
	EndDate           string `json:"endDate"`
	SortBy            string `json:"sortBy"`
	SortOrder         string `json:"sortOrder"`
	SearchType        string `json:"searchType"`
	SearchValue       string `json:"searchValue"`
	Timezone          string `json:"timezone"`
}

type orderHistoryResponse struct {
	OrderCount int            `json:"orderCount"`
	Orders     []OrderSummary `json:"orders"`
}

type orderDetailsOnlineRequest struct {
	OrderDetailsRequest orderDetailsOnlineBody `json:"orderDetailsRequest"`
}

type orderDetailsOnlineBody struct {
	SearchType            string          `json:"searchType"`
	OrderNumber           string          `json:"orderNumber"`
	CustomerAccountID     string          `json:"customerAccountId,omitempty"`
	GroupAndSortBy        *groupAndSortBy `json:"groupAndSortBy,omitempty"`
	RequestOriginatedFrom string          `json:"requestOriginatedFrom"`
	Timezone              string          `json:"timezone"`
}

type orderDetailsInstoreRequest struct {
	OrderDetailsRequest orderDetailsInstoreBody `json:"orderDetailsRequest"`
}

type orderDetailsInstoreBody struct {
	SearchType            string         `json:"searchType"`
	RegisterNumber        string         `json:"registerNumber"`
	SalesDate             string         `json:"salesDate"`
	StoreNumber           string         `json:"storeNumber"`
	TransactionID         string         `json:"transactionId"`
	OrderNumber           string         `json:"orderNumber"`
	CustomerAccountID     string         `json:"customerAccountId"`
	GroupAndSortBy        groupAndSortBy `json:"groupAndSortBy"`
	RequestOriginatedFrom string         `json:"requestOriginatedFrom"`
	Timezone              string         `json:"timezone"`
}

type groupAndSortBy struct {
	GroupBy        string `json:"groupBy"`
	FilterResponse bool   `json:"filterResponse"`
}
