package crawler

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// drpy2 的 `$js.toString(fn)` 把箭头函数体拼成 "js:" 脚本；缺少该全局时
// 规则文件在加载阶段就抛 ReferenceError（分享歌厅等脚本的写法）。
func TestJSHelperStringifiesRuleBody(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		一级: $js.toString(() => {
			VODS = [{vod_id: "ok", vod_name: "甲"}]
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatalf("$js 未定义，规则加载失败: %v", err)
	}
	vods, err := e.VodCategory("1", 1)
	if err != nil || len(vods) != 1 || vods[0].VodID != "ok" {
		t.Fatalf("vods=%+v err=%v", vods, err)
	}
}

// 分类 js 规则：脚本读取 MY_CATE / MY_PAGE / MY_FL 并写回 VODS。
func TestJSRuleCategoryScopes(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		class_name: "歌手&曲库",
		class_url: "singer&song",
		一级: $js.toString(() => {
			VODS = [{vod_id: MY_CATE + "|" + MY_PAGE + "|" + (MY_FL.region || ""), vod_name: "甲"}]
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	vods, err := e.VodCategoryExtend("singer", 2, map[string]string{"region": "r1"})
	if err != nil || len(vods) != 1 || vods[0].VodID != "singer|2|r1" {
		t.Fatalf("vods=%+v err=%v（MY_CATE/MY_PAGE/MY_FL 未注入）", vods, err)
	}
}

// 搜索 js 规则：脚本读取 KEY 并写回 VODS。
func TestJSRuleSearchScopes(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		searchUrl: "/s?wd=**",
		搜索: $js.toString(() => {
			VODS = [{vod_id: KEY + "|" + MY_PAGE, vod_name: "乙"}]
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	vods, err := e.VodSearch("abc")
	if err != nil || len(vods) != 1 || vods[0].VodID != "abc|1" {
		t.Fatalf("vods=%+v err=%v（KEY 未注入）", vods, err)
	}
}

// 详情 js 规则：脚本读取 orId（完整 vod_id，可能带 @@ 附加信息）。
func TestJSRuleDetailOrId(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		二级: $js.toString(() => {
			let parts = orId.split("@@");
			VOD = {vod_id: parts[0], vod_name: parts[1]}
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	d, err := e.VodDetail("id-1@@片名@@http://pic")
	if err != nil || d.VodName != "片名" || d.VodID != "id-1" {
		t.Fatalf("detail=%+v err=%v（orId 未注入）", d, err)
	}
}

// post(url, {data: 对象}) 必须把对象序列化成 JSON 请求体（drpy2 request 语义），
// 否则 SQL 查询类脚本发出去的是 "[object Object]"。
func TestPostSerializesObjectData(t *testing.T) {
	var gotMethod, gotBody, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotCT = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		_, _ = w.Write([]byte("pong"))
	}))
	defer srv.Close()

	e := New()
	src := fmt.Sprintf(`var rule = {
		host: %q,
		一级: $js.toString(() => {
			let html = post(rule.host + "/p", {data: {params: [1], sql: "x"}, headers: {"Content-Type": "application/json"}});
			VODS = [{vod_id: html, vod_name: "p"}]
		}),
	}`, srv.URL)
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	vods, err := e.VodCategory("1", 1)
	if err != nil || len(vods) != 1 || vods[0].VodID != "pong" {
		t.Fatalf("vods=%+v err=%v", vods, err)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("method=%q, want POST", gotMethod)
	}
	if gotBody != `{"params":[1],"sql":"x"}` {
		t.Fatalf("body=%q（对象 data 必须序列化成 JSON）", gotBody)
	}
	if gotCT != "application/json" {
		t.Fatalf("content-type=%q", gotCT)
	}
}

// drpy2 允许把 filter 写成 base64(gzip(json)) 一行字符串（分享歌厅等脚本）。
// 只认对象时整个 rule 导出失败，站点连分类都加载不出来。
func TestRuleFilterStringForm(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(`{"1":[{"key":"area","name":"地区","value":[{"n":"全部","v":""},{"n":"内地","v":"大陆"}]}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())

	e := New()
	src := fmt.Sprintf(`var rule = {host:"http://example.test", filter: %q, class_name:"电影", class_url:"1"};`, encoded)
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	r, err := e.Rule()
	if err != nil {
		t.Fatalf("字符串形态 filter 导致 rule 导出失败: %v", err)
	}
	raw, ok := r.Filter["1"].([]any)
	if !ok || len(raw) != 1 {
		t.Fatalf("filter 未解码成对象: %+v", r.Filter)
	}
	entry, _ := raw[0].(map[string]any)
	if entry == nil || entry["key"] != "area" {
		t.Fatalf("filter 内容错误: %+v", entry)
	}
}
