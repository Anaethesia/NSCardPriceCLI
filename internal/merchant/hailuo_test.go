package merchant

import "testing"

func hailuoTestSKU(id, suk string, price any, recycle string) map[string]any {
	sku := map[string]any{"id": id, "suk": suk, "price": price}
	if recycle != "" {
		sku["is_recycle"] = recycle
	}
	return sku
}

func TestHailuoPickSKU(t *testing.T) {
	tests := []struct {
		name         string
		productValue any
		preferred    string
		wantPrice    float64
		wantPriced   bool
		wantRecycled bool
		wantHasSpecs bool
	}{
		{
			name:         "missing productValue leaves pricing to the catalog",
			productValue: nil,
		},
		{
			name:         "empty productValue leaves pricing to the catalog",
			productValue: map[string]any{},
		},
		{
			name: "picks the only recyclable bundle spec",
			productValue: map[string]any{
				"简体中文,【塞尔达本体】二手盒装": hailuoTestSKU("61373", "简体中文,【塞尔达本体】二手盒装", 188, "0"),
				"简体中文,【塞尔达同捆】二手盒装": hailuoTestSKU("61374", "简体中文,【塞尔达同捆】二手盒装", 504, "1"),
				"简体中文,【塞尔达同捆】盒装未拆": hailuoTestSKU("61375", "简体中文,【塞尔达同捆】盒装未拆", 525, "0"),
			},
			wantPrice:    504,
			wantPriced:   true,
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "picks recyclable used boxed spec over accessory placeholder",
			productValue: map[string]any{
				"简体中文,二手盒装": hailuoTestSKU("57825", "简体中文,二手盒装", 164, "1"),
				"简体中文,全新绑腿": hailuoTestSKU("57829", "简体中文,全新绑腿", 9, "0"),
			},
			wantPrice:    164,
			wantPriced:   true,
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "preferred key selects an exact spec",
			productValue: map[string]any{
				"简体中文,【紫（二手盒装）】": hailuoTestSKU("61715", "简体中文,【紫（二手盒装）】", 193, "0"),
				"简体中文,【紫同捆】二手带盒": hailuoTestSKU("61719", "简体中文,【紫同捆】二手带盒", 464, "1"),
			},
			preferred:    "简体中文,【紫同捆】二手带盒",
			wantPrice:    464,
			wantPriced:   true,
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "preferred sku id selects an exact spec",
			productValue: map[string]any{
				"简体中文,【紫（二手盒装）】": hailuoTestSKU("61715", "简体中文,【紫（二手盒装）】", 193, "0"),
				"简体中文,【紫同捆】二手带盒": hailuoTestSKU("61719", "简体中文,【紫同捆】二手带盒", 464, "1"),
			},
			preferred:    "61719",
			wantPrice:    464,
			wantPriced:   true,
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "unknown preferred falls back to recyclable spec",
			productValue: map[string]any{
				"简体中文,【朱同捆】二手带盒": hailuoTestSKU("61877", "简体中文,【朱同捆】二手带盒", 449, "1"),
				"简体中文,【朱（二手盒装）】": hailuoTestSKU("61873", "简体中文,【朱（二手盒装）】", 179, "0"),
			},
			preferred:    "not-exist",
			wantPrice:    449,
			wantPriced:   true,
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "prefers used boxed among multiple recyclable specs",
			productValue: map[string]any{
				"简体中文,全新":   hailuoTestSKU("1", "简体中文,全新", 199, "1"),
				"简体中文,二手盒装": hailuoTestSKU("2", "简体中文,二手盒装", 164, "1"),
			},
			wantPrice:    164,
			wantPriced:   true,
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "no recyclable spec is unavailable",
			productValue: map[string]any{
				"简体中文,二手盒装": hailuoTestSKU("1", "简体中文,二手盒装", 164, "0"),
			},
			wantHasSpecs: true,
		},
		{
			name: "missing recycle flags leaves pricing to the catalog",
			productValue: map[string]any{
				"简体中文,二手盒装": hailuoTestSKU("1", "简体中文,二手盒装", 164, ""),
			},
		},
		{
			name: "specs without a price still report the recyclable spec",
			productValue: map[string]any{
				"简体中文,二手盒装": map[string]any{"id": "57825", "suk": "简体中文,二手盒装", "is_recycle": "1"},
				"简体中文,全新绑腿": map[string]any{"id": "57829", "suk": "简体中文,全新绑腿", "is_recycle": "0"},
			},
			wantRecycled: true,
			wantHasSpecs: true,
		},
		{
			name: "preferred spec without a price still reports recyclability",
			productValue: map[string]any{
				"简体中文,【紫同捆】二手带盒": map[string]any{"id": "61719", "is_recycle": "1"},
			},
			preferred:    "61719",
			wantRecycled: true,
			wantHasSpecs: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hailuoPickSKU(tt.productValue, tt.preferred)
			if got.Price != tt.wantPrice || got.Priced != tt.wantPriced || got.Recyclable != tt.wantRecycled || got.HasSpecs != tt.wantHasSpecs {
				t.Fatalf("hailuoPickSKU() = %+v, want price=%v priced=%v recyclable=%v hasSpecs=%v",
					got, tt.wantPrice, tt.wantPriced, tt.wantRecycled, tt.wantHasSpecs)
			}
		})
	}
}

func TestHailuoSpecSpreadSafe(t *testing.T) {
	tests := []struct {
		name    string
		product hailuoProduct
		want    bool
	}{
		{name: "single spec", product: hailuoProduct{Price: 192, MaxPrice: 192}, want: true},
		{name: "no max price", product: hailuoProduct{Price: 192}, want: true},
		{name: "near-identical specs (lets-go)", product: hailuoProduct{Price: 163, MaxPrice: 180}, want: true},
		{name: "spread on the tolerance", product: hailuoProduct{Price: 160, MaxPrice: 180}, want: true},
		{name: "spread above the tolerance", product: hailuoProduct{Price: 160, MaxPrice: 181}, want: false},
		{name: "accessory plus premium specs (switch sports)", product: hailuoProduct{Price: 9, MaxPrice: 210}, want: false},
		{name: "base game plus bundle specs (violet dlc)", product: hailuoProduct{Price: 184, MaxPrice: 500}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hailuoSpecSpreadSafe(tt.product); got != tt.want {
				t.Fatalf("hailuoSpecSpreadSafe(%+v) = %v, want %v", tt.product, got, tt.want)
			}
		})
	}
}

func TestHailuoRecyclePrice(t *testing.T) {
	tests := []struct {
		name   string
		sell   float64
		diff   float64
		want   float64
		wantOK bool
	}{
		{name: "normal deduction", sell: 165, diff: 10, want: 155, wantOK: true},
		{name: "zero deduction", sell: 165, diff: 0, want: 165, wantOK: true},
		{name: "negative result is unavailable", sell: 9, diff: 30, want: -21, wantOK: false},
		{name: "zero result is unavailable", sell: 30, diff: 30, want: 0, wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := hailuoRecyclePrice(tt.sell, tt.diff)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("hailuoRecyclePrice(%v, %v) = (%v, %v), want (%v, %v)", tt.sell, tt.diff, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
