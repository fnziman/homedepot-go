# homedepot-go

Go client for Home Depot's customer order-history API — the same internal endpoints the [homedepot.com purchase-history page](https://www.homedepot.com/myaccount/purchase-history) calls under the hood. Authentication is cookie replay from a logged-in browser session.

> ⚠️ Unofficial. Home Depot doesn't publish this API. Endpoint drift is possible and support is best-effort.

## Install

```bash
go get github.com/fnziman/homedepot-go
```

## Quick start

```go
package main

import (
    "context"
    "fmt"
    "log/slog"
    "os"
    "time"

    "github.com/fnziman/homedepot-go"
)

func main() {
    logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
    client, err := homedepot.NewClient(homedepot.Config{
        Logger: logger,
        // CookieFile: "/custom/path/cookies.json", // optional; defaults to ~/.homedepot-api/cookies.json
    })
    if err != nil {
        panic(err)
    }

    ctx := context.Background()
    if err := client.HealthCheck(ctx); err != nil {
        panic(fmt.Errorf("auth: %w", err))
    }

    end := time.Now()
    start := end.AddDate(0, 0, -30)
    orders, err := client.ListOrders(ctx, start, end)
    if err != nil {
        panic(err)
    }
    for _, o := range orders {
        detail, err := client.GetOrder(ctx, o)
        if err != nil {
            fmt.Printf("skip %v: %v\n", o.OrderNumbers, err)
            continue
        }
        for _, item := range detail.AllLineItems() {
            fmt.Printf("  %s x%.0f  $%.2f\n", item.Description, item.PurchasedQuantity(), item.TotalPrice)
        }
    }
}
```

## Exporting cookies

The client authenticates against the same session your browser holds. You need to export your homedepot.com cookies into a JSON file (default location: `~/.homedepot-api/cookies.json`).

### Recommended: DevTools snippet

1. Log in at [homedepot.com](https://www.homedepot.com).
2. Open DevTools (`Cmd+Option+I` on Mac, `F12` on Windows/Linux) and select the **Console** tab.
3. Paste and run:

   ```js
   copy(JSON.stringify(document.cookie.split('; ').map(c => {
     const i = c.indexOf('=');
     return { name: c.slice(0, i), value: c.slice(i + 1) };
   }), null, 2));
   console.log('Cookies copied to clipboard.');
   ```

4. Save the clipboard contents to `~/.homedepot-api/cookies.json`:

   ```bash
   mkdir -p ~/.homedepot-api
   pbpaste > ~/.homedepot-api/cookies.json   # macOS
   ```

   The file must contain a `THD_CUSTOMER` entry — that's the cookie the client decodes for auth.

### Alternative: browser extension

If the DevTools snippet doesn't capture enough cookies (some anti-bot cookies are HTTP-only and won't appear in `document.cookie`), use an extension like [EditThisCookie](https://www.editthiscookie.com/) to export cookies for `.homedepot.com` and reshape into the same `[{name, value}, ...]` JSON format.

The client accepts either shape:

```json
[{"name": "THD_CUSTOMER", "value": "..."}, ...]
```

or

```json
{"cookies": [{"name": "THD_CUSTOMER", "value": "..."}, ...]}
```

## What you can call

| Method | Purpose |
|---|---|
| `NewClient(Config)` | Load cookies from `Config.CookieFile` (default `~/.homedepot-api/cookies.json`) and construct a client. |
| `NewClientWithCredentials(creds, cookies, Config)` | Advanced: build a client from already-loaded credentials + cookies (e.g. when they come from a secret manager or an env var). |
| `client.HealthCheck(ctx)` | Confirms auth works. Small `/orderhistory` call. |
| `client.ListOrders(ctx, start, end)` | All order summaries in the range. Walks year-by-year, paginates. |
| `client.GetOrder(ctx, summary)` | Full detail (line items, tax, totals) for a summary. Routes to online or in-store based on `summary.OrderOrigin`. |

`Config` fields (all optional): `CookieFile string`, `Logger *slog.Logger`, `HTTPClient *http.Client`, `BaseURL string`, `Timezone string`, `PageSize int`.

## Errors and what they mean

| Error | Meaning | Fix |
|---|---|---|
| `ErrMissingCustomerCookie` | Cookie jar has no `THD_CUSTOMER`. You exported while logged out. | Log in, re-export. |
| `*AuthError` (401 or plain 403) | The session cookie expired, or an MFA step-up invalidated it. | Re-export cookies from a fresh logged-in session. |
| `ErrRateLimited` (429, or 403 with `rate limit` in body) | Home Depot throttled you. | Back off and retry — the client already paces itself between pages. |
| `*APIError` (any other non-2xx) | Server-side error or schema change. | Inspect `.Body`; if the field set has moved, file an issue. |

## Known limitations

- **24-month history cap** — Home Depot's API only returns orders from roughly the last 24 months regardless of `startDate`. Older orders are not accessible via this API.
- **No programmatic login** — homedepot.com uses Akamai anti-bot protection that blocks headless browsers. Cookie replay works; automated login does not. Every ~30 days (or on any MFA step-up) you'll need to re-export cookies.
- **Two response schemas** — Online orders (`orderOrigin: "online"`) and in-store purchases (`orderOrigin: "instore"`) return the same top-level shape but with different key populations. `GetOrder` handles the routing; `OrderDetail.AllLineItems()` flattens both.
- **Pro (B2B) accounts** — Order history and online order details require `customerAccountId` (from the `THD_CUSTOMER` cookie), which the client always sends. Pro responses return store, register, transaction, and SKU numbers as JSON numbers (decoded into the same string fields) and label in-store receipts with the store name (e.g. `"#0100, Sample Store"`) instead of `"instore"`; use `OrderSummary.IsInstore()` rather than comparing `OrderOrigin`.
- **`orginalOrderedQuantity` typo** — the upstream JSON key really is spelled that way (missing the "i"). We expose it as `LineItem.OriginalOrderedQty`.

## Development

```bash
go test ./... -race -cover
golangci-lint run ./...
```

Test fixtures under `testdata/` are hand-crafted — no real cookies, tokens, addresses, emails, phone numbers, payment info, or personal purchase history. If you contribute new fixtures, scrub the same way.

## Acknowledgements

The API schema, auth flow, and endpoint mapping were reverse-engineered by [joshellissh/homedepot-history](https://github.com/joshellissh/homedepot-history) (MIT). This library ports that work to Go with an idiomatic client surface.

## License

MIT — see [LICENSE](./LICENSE).
