package homedepot

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const dateLayout = "2006-01-02"

// ListOrders returns every order summary whose salesDate falls in the
// [start, end] range (inclusive). Walks year-by-year, mirroring the
// reference impl, with polite pauses between pages.
//
// Note: Home Depot's API only returns orders from approximately the last 24
// months, so requests older than that will yield nothing regardless.
func (c *Client) ListOrders(ctx context.Context, start, end time.Time) ([]OrderSummary, error) {
	if end.Before(start) {
		return nil, fmt.Errorf("ListOrders: end %s is before start %s", end.Format(dateLayout), start.Format(dateLayout))
	}
	var out []OrderSummary
	for yearStart := time.Date(start.Year(), 1, 1, 0, 0, 0, 0, time.UTC); !yearStart.After(end); yearStart = yearStart.AddDate(1, 0, 0) {
		yearEnd := time.Date(yearStart.Year(), 12, 31, 23, 59, 59, 0, time.UTC)
		chunkStart := yearStart
		chunkEnd := yearEnd
		if chunkStart.Before(start) {
			chunkStart = start
		}
		if chunkEnd.After(end) {
			chunkEnd = end
		}
		orders, err := c.listOrdersInRange(ctx, chunkStart, chunkEnd)
		if err != nil {
			return nil, err
		}
		out = append(out, orders...)
	}
	return out, nil
}

func (c *Client) listOrdersInRange(ctx context.Context, start, end time.Time) ([]OrderSummary, error) {
	var out []OrderSummary
	page := 1
	haveTotal := false
	total := 0
	for {
		resp, err := c.fetchHistoryPage(ctx, start, end, page, c.pageSize)
		if err != nil {
			return nil, err
		}
		if len(resp.Orders) == 0 {
			break
		}
		if !haveTotal {
			total = resp.OrderCount
			haveTotal = true
		}
		out = append(out, resp.Orders...)
		if haveTotal && len(out) >= total {
			break
		}
		page++
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pagePauseDelay):
		}
	}
	return out, nil
}

func (c *Client) fetchHistoryPage(ctx context.Context, start, end time.Time, page, pageSize int) (orderHistoryResponse, error) {
	body := orderHistoryRequest{
		OrderHistoryRequest: orderHistoryRequestBody{
			CustomerAccountID: c.creds.CustomerAccountID,
			PageSize:          pageSize,
			PageNumber:        page,
			StartDate:         start.Format(dateLayout),
			EndDate:           end.Format(dateLayout),
			SortBy:            "salesDate",
			SortOrder:         "desc",
			SearchType:        "ORDERS",
			Timezone:          c.timezone,
		},
	}
	path := fmt.Sprintf("/oms/customer/order/v1/user/%s/orderhistory", c.creds.UserID)
	raw, err := c.doPost(ctx, path, body)
	if err != nil {
		return orderHistoryResponse{}, err
	}
	var resp orderHistoryResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return orderHistoryResponse{}, fmt.Errorf("parse orderhistory response: %w", err)
	}
	c.logger.Debug("home depot orderhistory page",
		"page", page,
		"returned", len(resp.Orders),
		"total", resp.OrderCount)
	return resp, nil
}

// GetOrder fetches full detail for a single order summary. Routes to the
// online or in-store /orderdetails variant based on summary.OrderOrigin
// (see OrderSummary.IsInstore for Pro accounts' store-labelled receipts).
func (c *Client) GetOrder(ctx context.Context, summary OrderSummary) (OrderDetail, error) {
	switch {
	case summary.OrderOrigin == "online":
		return c.getOnlineOrder(ctx, summary)
	case summary.IsInstore():
		return c.getInstoreOrder(ctx, summary)
	default:
		return OrderDetail{}, fmt.Errorf("home depot GetOrder: unknown orderOrigin %q", summary.OrderOrigin)
	}
}

func (c *Client) getOnlineOrder(ctx context.Context, s OrderSummary) (OrderDetail, error) {
	orderNum := ""
	if len(s.OrderNumbers) > 0 {
		orderNum = s.OrderNumbers[0]
	}
	body := orderDetailsOnlineRequest{
		OrderDetailsRequest: orderDetailsOnlineBody{
			SearchType:            "online",
			OrderNumber:           orderNum,
			CustomerAccountID:     c.creds.CustomerAccountID,
			GroupAndSortBy:        &groupAndSortBy{GroupBy: "fulfillmentType", FilterResponse: true},
			RequestOriginatedFrom: "purchaseHistory",
			Timezone:              c.timezone,
		},
	}
	return c.postOrderDetails(ctx, body)
}

func (c *Client) getInstoreOrder(ctx context.Context, s OrderSummary) (OrderDetail, error) {
	body := orderDetailsInstoreRequest{
		OrderDetailsRequest: orderDetailsInstoreBody{
			SearchType:            "instore",
			RegisterNumber:        s.RegisterNumber,
			SalesDate:             truncateDate(s.SalesDate),
			StoreNumber:           s.StoreNumber,
			TransactionID:         s.TransactionID,
			OrderNumber:           "",
			CustomerAccountID:     c.creds.CustomerAccountID,
			GroupAndSortBy:        groupAndSortBy{GroupBy: "fulfillmentType", FilterResponse: true},
			RequestOriginatedFrom: "purchaseHistory",
			Timezone:              c.timezone,
		},
	}
	return c.postOrderDetails(ctx, body)
}

func (c *Client) postOrderDetails(ctx context.Context, body any) (OrderDetail, error) {
	path := fmt.Sprintf("/oms/customer/order/v1/user/%s/orderdetails", c.creds.UserID)
	raw, err := c.doPost(ctx, path, body)
	if err != nil {
		return OrderDetail{}, err
	}
	var detail OrderDetail
	if err := json.Unmarshal(raw, &detail); err != nil {
		return OrderDetail{}, fmt.Errorf("parse orderdetails response: %w", err)
	}
	return detail, nil
}

// truncateDate returns the first ten characters of s ("2026-06-15T…" →
// "2026-06-15"). Home Depot's in-store salesDate is a full ISO timestamp
// on the summary but the /orderdetails request expects date-only.
func truncateDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
