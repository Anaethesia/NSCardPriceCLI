package merchant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"

	"nscardprice/internal/game"
	"nscardprice/internal/httpx"
	"nscardprice/internal/parse"
)

const (
	hailuoDetailURL = "https://hailuo.dwzjd.com/api/product/detail/"
	hailuoListURL   = "https://hailuo.dwzjd.com/api/products"
	// hailuoHomeProductsURL returns every product with its sell price in one
	// response. 海螺 stopped returning data.storeInfo.price and the per-SKU
	// prices from data.productValue, so this catalog is the price source.
	hailuoHomeProductsURL = "https://hailuo.dwzjd.com/api/home/products"
)

type hailuo struct {
	client *httpx.Client

	// prices caches the catalog price map for the current run: Fetch runs once
	// per game and the catalog is a single multi-megabyte response.
	mu       sync.Mutex
	prices   map[string]hailuoProduct
	priceErr error
	loaded   bool
}

func newHailuo(c *httpx.Client) Merchant { return &hailuo{client: c} }

func (m *hailuo) Key() string  { return "hailuo" }
func (m *hailuo) Name() string { return "海螺" }

// hailuoMPReferer is the mini-program page frame 海螺 serves its own app from.
// It is sent together with a login token; without a token the API answers the
// same way with or without it.
const hailuoMPReferer = "https://servicewechat.com/wx7f7b845076caaf81/76/page-frame.html"

func hailuoHeaders() map[string]string {
	headers := map[string]string{
		"cb-lang":      "zh-CN",
		"appid":        "wx7f7b845076caaf81",
		"user-agent":   miniUserAgent,
		"xweb_xhr":     "1",
		"form-type":    "routine",
		"content-type": "application/json",
		"accept":       "*/*",
	}
	// 海螺 hides every sell price from anonymous callers. A mini-program token
	// may restore them (data.storeInfo.price / data.productValue[spec].price);
	// when it does, the SKU-aware pricing above already takes precedence.
	if token := strings.TrimSpace(os.Getenv("HAILUO_AUTHORIZATION")); token != "" {
		if !strings.HasPrefix(strings.ToLower(token), "bearer ") {
			token = "Bearer " + token
		}
		headers["authori-zation"] = token
		headers["referer"] = hailuoMPReferer
	}
	return headers
}

func (m *hailuo) Fetch(ctx context.Context, entry game.MerchantEntry) (Result, error) {
	res := newResult(m.Key(), m.Name())
	res.ItemID = entry.GameID

	body, err := m.client.Get(ctx, hailuoDetailURL+entry.GameID, hailuoHeaders(), nil)
	if err != nil {
		return res, err
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return res, err
	}

	status := stringify(parse.Get(payload, "status"))
	switch status {
	case "400533":
		res.Status = StatusUnavailable
		res.Note = "海螺 商品不存在: " + stringify(parse.Get(payload, "msg"))
		return res, nil
	case "", "0", "200":
	default:
		return res, fmt.Errorf("海螺 status=%s msg=%s game_id=%s", status, stringify(parse.Get(payload, "msg")), entry.GameID)
	}

	store, _ := parse.Get(payload, "data.storeInfo").(map[string]any)
	if store == nil {
		res.Status = StatusUnavailable
		res.Note = "海螺 data.storeInfo unavailable"
		return res, nil
	}
	if id := stringify(store["id"]); id != "" {
		res.ItemID = id
	}

	sell, sellOK := parse.AsMoney(store["price"])
	note := "recycle_price=data.storeInfo.price-data.storeInfo.out_diff"
	if stringify(store["out_recycle"]) == "0" {
		res.Status = StatusUnavailable
		res.Note = "海螺 out_recycle=0"
		if sellOK {
			res.SellPrice = f64ptr(sell)
		}
		return res, nil
	}
	sku := hailuoPickSKU(parse.Get(payload, "data.productValue"), entry.SkuID)
	if sku.HasSpecs && !sku.Recyclable {
		res.Status = StatusUnavailable
		res.Note = "海螺 所选规格不支持回收"
		if sellOK {
			res.SellPrice = f64ptr(sell)
		}
		return res, nil
	}
	if sku.Priced {
		sell, sellOK = sku.Price, true
	}
	// The detail endpoint no longer returns anything to price when 海螺 runs
	// consignment-only: data.storeInfo.price and every data.productValue price
	// are gone, so fall back to the catalog price and keep out_diff from detail.
	if !sellOK {
		product, ok, err := m.productPrice(ctx, entry.GameID)
		if err != nil {
			return res, fmt.Errorf("海螺 售价缺失且商品列表获取失败 game_id=%s: %w", entry.GameID, err)
		}
		if !ok {
			return res, fmt.Errorf("海螺 商品列表里没有 game_id=%s 的售价", entry.GameID)
		}
		// A configured sku_id means the agent asked for one specific edition.
		// The catalog only carries the cheapest spec's price, so it is only a
		// safe stand-in when every spec costs about the same (e.g. 皮卡丘/伊布).
		if entry.SkuID != "" && !hailuoSpecSpreadSafe(product) {
			return res, fmt.Errorf("海螺 不再返回规格售价，sku_id=%s 无法定价（商品规格价 %g~%g）", entry.SkuID, product.Price, product.MaxPrice)
		}
		sell, sellOK = product.Price, true
		if entry.SkuID != "" {
			note = "recycle_price≈data.home_products.price-data.storeInfo.out_diff（规格价缺失，按商品最低价估算）"
		} else {
			note = "recycle_price=data.home_products.price-data.storeInfo.out_diff"
		}
	}
	if sellOK {
		res.SellPrice = f64ptr(sell)
	}

	diff, diffOK := parse.AsMoney(store["out_diff"])
	if !diffOK {
		return res, fmt.Errorf("海螺 missing data.storeInfo.out_diff for game_id=%s", entry.GameID)
	}
	if !sellOK {
		return res, fmt.Errorf("海螺 missing sell price for game_id=%s (detail and data.home_products both empty)", entry.GameID)
	}
	recycle, ok := hailuoRecyclePrice(sell, diff)
	if !ok {
		res.Status = StatusUnavailable
		res.Note = "海螺 recycle_price<=0"
		return res, nil
	}
	res.RecyclePrice = f64ptr(recycle)
	res.Note = note
	return res, nil
}

// hailuoProduct is one row of 海螺's catalog. Price is the cheapest spec and
// MaxPrice the priciest one; both are product-level, no per-spec price is
// published any more.
type hailuoProduct struct {
	Price    float64
	MaxPrice float64
}

// hailuoSpecSpreadSafe reports whether the catalog price can stand in for a
// configured sku_id. When every spec costs roughly the same the cheapest price
// is representative; a wide spread means the cheap spec may be an accessory
// (Switch Sports: 9 元 绑腿) or another edition (紫+DLC: 本体 184 vs 同捆 500),
// so pricing it as the requested spec would be wrong.
func hailuoSpecSpreadSafe(p hailuoProduct) bool {
	if p.MaxPrice <= p.Price {
		return true
	}
	return p.MaxPrice-p.Price <= hailuoSpecPriceTolerance
}

// hailuoSpecPriceTolerance is the widest cheapest-to-priciest spread that is
// still treated as "single price" for a configured sku_id.
const hailuoSpecPriceTolerance = 20

// productPrice looks up one product in 海螺's catalog. The whole catalog is
// fetched once per run and shared by every Fetch call.
func (m *hailuo) productPrice(ctx context.Context, gameID string) (hailuoProduct, bool, error) {
	products, err := m.productPrices(ctx)
	if err != nil {
		return hailuoProduct{}, false, err
	}
	product, ok := products[gameID]
	return product, ok, nil
}

func (m *hailuo) productPrices(ctx context.Context) (map[string]hailuoProduct, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loaded {
		return m.prices, m.priceErr
	}
	m.loaded = true

	body, err := m.client.Get(ctx, hailuoHomeProductsURL, hailuoHeaders(), nil)
	if err != nil {
		m.priceErr = err
		return nil, err
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		m.priceErr = err
		return nil, err
	}
	rows := firstRows(payload, "data.list")
	if len(rows) == 0 {
		m.priceErr = fmt.Errorf("海螺 data.home_products.list is empty")
		return nil, m.priceErr
	}
	products := make(map[string]hailuoProduct, len(rows))
	for _, row := range rows {
		item, ok := row.(map[string]any)
		if !ok {
			continue
		}
		id := firstString(item, "id")
		price, ok := parse.AsMoney(item["price"])
		if id == "" || !ok || price <= 0 {
			continue
		}
		maxPrice, ok := parse.AsMoney(item["max_price"])
		if !ok || maxPrice < price {
			maxPrice = price
		}
		products[id] = hailuoProduct{Price: price, MaxPrice: maxPrice}
	}
	m.prices = products
	return products, nil
}

// hailuoRecyclePrice derives the recycle price from the sell price and the
// merchant's deduction. A non-positive result means 海螺 does not actually take
// the item, so callers must report it as unavailable rather than a negative or
// zero price.
func hailuoRecyclePrice(sell, diff float64) (float64, bool) {
	price := sell - diff
	return price, price > 0
}

// hailuoSKU is one selectable spec of a 海螺 product. 海螺 marks the spec it
// actually recycles with is_recycle=1. Its price used to sit in
// data.productValue[spec].price; the store now omits that key for most
// products, so Priced is false and callers fall back to the catalog price.
// HasSpecs reports whether data.productValue carried usable spec metadata, and
// Recyclable whether any spec is actually recyclable.
type hailuoSKU struct {
	Price      float64
	Priced     bool
	Recyclable bool
	HasSpecs   bool
}

// hailuoPickSKU picks the spec to price. preferred may be a data.productValue
// key, the numeric sku id, or the suk string stored in games.json. Without a
// preferred spec it uses the recyclable spec, preferring a used boxed one.
// A missing spec price is not a merchant refusal: it only means the caller must
// price the product from the catalog instead.
func hailuoPickSKU(productValue any, preferred string) hailuoSKU {
	values, ok := productValue.(map[string]any)
	if !ok || len(values) == 0 {
		return hailuoSKU{}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	hasRecycleFlag := false
	for _, key := range keys {
		v, ok := values[key].(map[string]any)
		if !ok {
			continue
		}
		if _, exists := v["is_recycle"]; exists {
			hasRecycleFlag = true
		}
	}

	if preferred != "" {
		for _, key := range keys {
			v, ok := values[key].(map[string]any)
			if !ok {
				continue
			}
			if key != preferred && stringify(v["id"]) != preferred && stringify(v["suk"]) != preferred {
				continue
			}
			sku := hailuoSKU{Recyclable: stringify(v["is_recycle"]) == "1", HasSpecs: true}
			if price, ok := parse.AsMoney(v["price"]); ok {
				sku.Price, sku.Priced = price, true
			}
			return sku
		}
	}

	var fallback *hailuoSKU
	for _, key := range keys {
		v, ok := values[key].(map[string]any)
		if !ok {
			continue
		}
		if stringify(v["is_recycle"]) != "1" {
			continue
		}
		sku := hailuoSKU{Recyclable: true, HasSpecs: true}
		if price, ok := parse.AsMoney(v["price"]); ok {
			sku.Price, sku.Priced = price, true
		}
		if strings.Contains(key, "二手") && (strings.Contains(key, "盒") || strings.Contains(key, "带盒")) {
			return sku
		}
		if fallback == nil {
			fallback = &sku
		}
	}
	if fallback != nil {
		return *fallback
	}
	if hasRecycleFlag {
		return hailuoSKU{HasSpecs: true}
	}
	return hailuoSKU{}
}

// hailuoPlatform maps 海螺's category ids to platforms. 1 is Switch, 41 is
// Switch 2; other categories (PS/Xbox/retro) are marked "其他" so IsNS rejects
// them even when their names carry no platform marker.
func hailuoPlatform(cateID string) string {
	parts := strings.Split(cateID, ",")
	for _, p := range parts {
		if strings.TrimSpace(p) == "41" {
			return "Nintendo Switch 2"
		}
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "1" {
			return "Nintendo Switch"
		}
	}
	return "其他"
}

// Catalog pages through 海螺's full product list.
func (m *hailuo) Catalog(ctx context.Context, limit int) ([]CatalogItem, error) {
	const pageSize = 50
	fetchPage := func(page int) ([]CatalogItem, error) {
		if err := waitCatalogPage(ctx); err != nil {
			return nil, err
		}
		params := url.Values{
			"cid":                {"0"},
			"sid":                {"0"},
			"keyword":            {""},
			"priceOrder":         {""},
			"salesOrder":         {""},
			"news":               {"0"},
			"best":               {"0"},
			"store_label_id":     {""},
			"page":               {stringify(page)},
			"limit":              {stringify(pageSize)},
			"coupon_category_id": {""},
			"productId":          {""},
		}
		body, err := m.client.Get(ctx, hailuoListURL, hailuoHeaders(), params)
		if err != nil {
			return nil, err
		}
		var payload any
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
		var items []CatalogItem
		for _, row := range firstRows(payload, "data") {
			m, ok := row.(map[string]any)
			if !ok {
				continue
			}
			id := firstString(m, "id", "productId")
			name := firstString(m, "store_name", "name", "title")
			if id == "" || name == "" {
				continue
			}
			items = append(items, CatalogItem{
				Name:     name,
				GameID:   id,
				Platform: hailuoPlatform(firstString(m, "cate_id")),
			})
		}
		return items, nil
	}
	return collectCatalog(fetchPage, limit)
}
