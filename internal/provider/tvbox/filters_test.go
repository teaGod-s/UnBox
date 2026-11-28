package tvbox

import (
	"testing"

	"github.com/unbox/unbox/internal/provider"
)

func TestFilterGroupsFromFilterDefNestedForm(t *testing.T) {
	// drpy2 filter_def 常见形态：{tid: {key: {name, options:[{n,v}], value}}}
	raw := map[string]any{
		"area": map[string]any{
			"name":    "地区",
			"options": []any{map[string]any{"n": "全部", "v": ""}, map[string]any{"n": "内地", "v": "内地"}},
			"value":   "",
		},
		"year": map[string]any{
			"name":    "年份",
			"options": []any{map[string]any{"n": "2023", "v": "2023"}},
		},
		"empty": map[string]any{"name": "空维度", "options": []any{}},
	}
	got := filterGroupsFromFilterDef(raw)
	if len(got) != 2 {
		t.Fatalf("空 options 的维度应剔除，实际 %d 组: %+v", len(got), got)
	}
	byKey := map[string]provider.FilterGroup{}
	for _, g := range got {
		byKey[g.Key] = g
	}
	if g := byKey["area"]; g.Name != "地区" || len(g.Options) != 2 || g.Options[1].Value != "内地" {
		t.Fatalf("area 组装错误: %+v", g)
	}
	if g := byKey["year"]; len(g.Options) != 1 || g.Options[0].Name != "2023" {
		t.Fatalf("year 组装错误: %+v", g)
	}
}

func TestFilterGroupsFromFilterDefScalarFormYieldsNothing(t *testing.T) {
	// 标量默认值形态（现 filterDefaults 处理的）没有可选列表，不暴露筛选
	raw := map[string]any{"area": "内地", "year": "2023"}
	if got := filterGroupsFromFilterDef(raw); len(got) != 0 {
		t.Fatalf("标量默认值不应产生筛选项: %+v", got)
	}
}

func TestFilterGroupsFromCMSFilter(t *testing.T) {
	got := filterGroupsFromCMSFilter([]byte(`{"area":{"name":"地区","options":[{"n":"全部","v":""},{"n":"内地","v":"内地"}]}}`))
	if len(got) != 1 || got[0].Key != "area" || got[0].Options[1].Name != "内地" {
		t.Fatalf("CMS filter 解析错误: %+v", got)
	}
	for _, junk := range []string{"", "null", "[]", "{}", "not json"} {
		if g := filterGroupsFromCMSFilter([]byte(junk)); len(g) != 0 {
			t.Fatalf("畸形 filter %q 应返回空，实际 %+v", junk, g)
		}
	}
}

// option 出现异常（数字 / 非字符串 n）时跳过该项，其余合法项保留，不 panic。
func TestFilterGroupsTolerantOfOddOptions(t *testing.T) {
	raw := map[string]any{
		"bad": map[string]any{
			"name":    "怪维度",
			"options": []any{42, "x", map[string]any{"v": "only-value"}, map[string]any{"n": 7}},
		},
	}
	got := filterGroupsFromFilterDef(raw)
	if len(got) != 1 {
		t.Fatalf("合法选项应保留，实际 %+v", got)
	}
	if opts := got[0].Options; len(opts) != 2 ||
		opts[0].Name != "x" || opts[0].Value != "x" ||
		opts[1].Name != "only-value" || opts[1].Value != "only-value" {
		t.Fatalf("畸形选项应跳过、其余保留，实际 %+v", opts)
	}
}

// maccms 常见形态：维度的 value 直接是选项数组。
func TestFilterGroupsFromDictDirectArray(t *testing.T) {
	raw := map[string]any{
		"area": []any{
			map[string]any{"n": "全部", "v": ""},
			map[string]any{"n": "内地", "v": "内地"},
		},
		"year": []any{"2023", "2024"},
	}
	got := filterGroupsFromDict(raw)
	if len(got) != 2 || got[0].Key != "area" || got[1].Key != "year" {
		t.Fatalf("直接数组形态解析错误: %+v", got)
	}
	if got[0].Name != "area" {
		t.Fatalf("缺维度名时应回退到 key，实际 %q", got[0].Name)
	}
	if len(got[1].Options) != 2 || got[1].Options[1].Value != "2024" {
		t.Fatalf("纯字符串选项解析错误: %+v", got[1].Options)
	}
}

// FongMi 条目字典写法：{name, value:[…]}。
func TestFilterGroupsFromDictValueArray(t *testing.T) {
	raw := map[string]any{
		"area": map[string]any{
			"name":  "地区",
			"value": []any{map[string]any{"n": "内地", "v": "内地"}},
		},
	}
	got := filterGroupsFromDict(raw)
	if len(got) != 1 || got[0].Name != "地区" || got[0].Options[0].Value != "内地" {
		t.Fatalf("value 数组形态解析错误: %+v", got)
	}
}

// Go map 遍历顺序随机，组装结果必须排序，否则前端每次重载筛选项顺序都会变。
func TestFilterGroupsDictOrderDeterministic(t *testing.T) {
	raw := map[string]any{
		"area": map[string]any{"name": "地区", "options": []any{map[string]any{"n": "全部", "v": ""}}},
		"year": map[string]any{"name": "年份", "options": []any{map[string]any{"n": "全部", "v": ""}}},
		"lang": map[string]any{"name": "语言", "options": []any{map[string]any{"n": "全部", "v": ""}}},
		"sort": map[string]any{"name": "排序", "options": []any{map[string]any{"n": "全部", "v": ""}}},
	}
	want := "area,lang,sort,year,"
	for i := 0; i < 20; i++ {
		got := ""
		for _, g := range filterGroupsFromDict(raw) {
			got += g.Key + ","
		}
		if got != want {
			t.Fatalf("第 %d 次顺序 = %q，期望 %q（必须确定）", i, got, want)
		}
	}
}

func TestFilterGroupsFromFongmi(t *testing.T) {
	entries := []any{
		map[string]any{"key": "area", "name": "地区", "value": []any{
			map[string]any{"n": "全部", "v": ""},
			map[string]any{"n": "欧美", "v": "欧美"},
		}},
		map[string]any{"key": "year", "name": "年份", "value": []any{}},
		map[string]any{"key": "nodim", "name": "无值", "value": []any{42}},
	}
	got := filterGroupsFromFongmi(entries)
	if len(got) != 1 || got[0].Key != "area" || got[0].Options[1].Name != "欧美" {
		t.Fatalf("FongMi 数组方言组装错误: %+v", got)
	}
}

func TestFilterGroupsFromCMSFilterArrayForm(t *testing.T) {
	got := filterGroupsFromCMSFilter([]byte(`[{"key":"area","name":"地区","value":[{"n":"全部","v":""},{"n":"内地","v":"内地"}]}]`))
	if len(got) != 1 || got[0].Key != "area" || got[0].Options[1].Value != "内地" {
		t.Fatalf("CMS 数组形态解析错误: %+v", got)
	}
}

// 规则里显式写出的空值 v:"" 必须保留为空值：它是「全部/不筛选」的提交值。
// 旧实现把空值与「没写 value 字段」混为一谈，回退成显示名「全部」，
// 于是筛选请求发出 rank=全部 / area=全部 这类非法值，站点直接拒绝
// （360kan 返回 rank参数错误 → 用户看到「筛选不管用」）。
func TestFilterOptionEmptyValueIsPreserved(t *testing.T) {
	entries := []any{
		map[string]any{"key": "by", "name": "排序", "value": []any{
			map[string]any{"n": "全部", "v": ""},
			map[string]any{"n": "最近热映", "v": "rankhot"},
		}},
	}
	got := filterGroupsFromFongmi(entries)
	if len(got) != 1 || len(got[0].Options) != 2 {
		t.Fatalf("组装异常: %+v", got)
	}
	if got[0].Options[0].Name != "全部" || got[0].Options[0].Value != "" {
		t.Fatalf("空值选项被改写: Name=%q Value=%q（应为 全部 / 空串）", got[0].Options[0].Name, got[0].Options[0].Value)
	}
	if got[0].Options[1].Value != "rankhot" {
		t.Fatalf("非空值选项错误: %+v", got[0].Options[1])
	}

	// 没写 v 字段的对象仍回退到显示名；纯字符串选项保持自身。
	dict := filterGroupsFromDict(map[string]any{
		"sort": []any{
			map[string]any{"n": "默认"},
			map[string]any{"n": "最新", "value": ""},
			"热度",
		},
	})
	if len(dict) != 1 || len(dict[0].Options) != 3 {
		t.Fatalf("字典形态组装异常: %+v", dict)
	}
	if dict[0].Options[0].Value != "默认" {
		t.Fatalf("缺 value 字段应回退显示名，got %q", dict[0].Options[0].Value)
	}
	if dict[0].Options[1].Value != "" {
		t.Fatalf("显式空 value 应保留空串，got %q", dict[0].Options[1].Value)
	}
	if dict[0].Options[2].Value != "热度" {
		t.Fatalf("纯字符串选项错误: %+v", dict[0].Options[2])
	}
}
