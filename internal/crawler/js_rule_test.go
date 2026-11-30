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

// drpy2 的二级可写成对象：字段用选择器（;分隔），tabs/lists 用 js 脚本。
// 好趣（分享直播）这类直播站依赖它产出线路与播放地址；只支持字符串形态时
// 详情为空，表现为「线路看不了」。
func TestDetailObjectFormWithTabsAndLists(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/detail" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<h1>央视一套</h1><img src="/p.jpg"><p>简介文字</p>`))
	}))
	defer srv.Close()

	e := New()
	src := fmt.Sprintf(`var rule = {
		host: %q,
		detailUrl: "/detail?id=fyid",
		二级: {
			title: "h1&&Text",
			img: "img&&src",
			content: "p&&Text",
			tabs: "js:TABS=['播放源']",
			lists: "js:let d=[];d.push('第1集$http://cdn.example.com/a.m3u8');LISTS=[d]",
		},
	}`, srv.URL)
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	d, err := e.VodDetail("42")
	if err != nil {
		t.Fatalf("对象形态二级执行失败: %v", err)
	}
	if d.VodName != "央视一套" || d.VodContent != "简介文字" {
		t.Fatalf("字段取值错误: %+v", d.Vod)
	}
	if d.VodPic != srv.URL+"/p.jpg" {
		t.Fatalf("封面未转绝对地址: %q", d.VodPic)
	}
	if d.VodPlayFrom != "播放源" || d.VodPlayURL != "第1集$http://cdn.example.com/a.m3u8" {
		t.Fatalf("线路/播放地址错误: from=%q url=%q", d.VodPlayFrom, d.VodPlayURL)
	}
}

// pdfa 在 drpy2 里返回节点：脚本常写 pdfa(html, ".list&&li").forEach(it => pdfh(it, ".s&&Text"))。
// 选择器最后一段是元素选择器时必须返回节点 HTML 而不是文本值。
func TestJSPPdfaReturnsNodesForElementSelector(t *testing.T) {
	e := New()
	src := `function probe() {
		let pdfa = jsp.pdfa;
		let pdfh = jsp.pdfh;
		return pdfa("<ul><li><span class='s'>甲</span></li><li><span class='s'>乙</span></li></ul>", "ul&&li")
			.map(function (it) { return pdfh(it, ".s&&Text") });
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	v, err := e.Call("probe")
	if err != nil {
		t.Fatalf("pdfa/pdfh 节点链路失败: %v", err)
	}
	got := v.Export()
	arr, ok := got.([]any)
	if !ok || len(arr) != 2 || arr[0] != "甲" || arr[1] != "乙" {
		t.Fatalf("节点链路结果错误: %#v", got)
	}
}

// lazy 的 input 初始是字符串地址：脚本可以直接用 String 原型方法。
func TestLazyInputSupportsStringMethods(t *testing.T) {
	e := New()
	if err := e.Load(`var rule={lazy:'js:input=input.replace("?x=1","")'}`); err != nil {
		t.Fatal(err)
	}
	got, err := e.resolveLazy("播放源", "https://example.test/a.m3u8?x=1")
	if err != nil || got != "https://example.test/a.m3u8" {
		t.Fatalf("got=%q err=%v（input 应支持字符串方法）", got, err)
	}
}

// setResult（drpy2 列表收尾原语）必须写全局 VODS：分享戏曲这类站点的
// 一级/搜索全靠它产出列表，只写 VOD 会让整个分类返回 0 条。
func TestSetResultFillsVODS(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		一级: $js.toString(() => {
			setResult([{url: "u1", title: "甲", desc: "备注", img: "p.jpg"}]);
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	vods, err := e.VodCategory("any", 1)
	if err != nil || len(vods) != 1 {
		t.Fatalf("vods=%+v err=%v（setResult 未写入 VODS）", vods, err)
	}
	if vods[0].VodID != "u1" || vods[0].VodName != "甲" || vods[0].VodRemarks != "备注" || vods[0].VodPic != "p.jpg" {
		t.Fatalf("字段映射错误: %+v", vods[0])
	}
}

// 一级 id 已自带 `分类$` 时不得重复前缀（否则详情 fyclass 变成 `分类$分类`）。
func TestPrefixClassIDSkipsAlreadyPrefixedID(t *testing.T) {
	rule := &Rule{DetailURL: "/d?cat=fyclass&id=fyid"}
	if got := prefixClassID("4", rule, "1$abc"); got != "1$abc" {
		t.Fatalf("got %q, want 1$abc（已带前缀不应重复）", got)
	}
	if got := prefixClassID("4", rule, "abc"); got != "4$abc" {
		t.Fatalf("got %q, want 4$abc", got)
	}
}

// 首次请求没有 Referer 时按 drpy2 语义补站点根；显式设置的 Referer 优先。
func TestFetchAddsSiteReferer(t *testing.T) {
	var gotReferer, gotCustom string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			gotReferer = r.Header.Get("Referer")
		case "/b":
			gotCustom = r.Header.Get("Referer")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	e := New()
	src := fmt.Sprintf(`
function probe() { return fetch(%q); }
function probe2() { return fetch(%q, {headers: {"Referer": "https://custom.example/"}}); }
`, srv.URL+"/a", srv.URL+"/b")
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Call("probe"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Call("probe2"); err != nil {
		t.Fatal(err)
	}
	if gotReferer != srv.URL {
		t.Fatalf("Referer=%q, want %q（缺省应补站点根）", gotReferer, srv.URL)
	}
	if gotCustom != "https://custom.example/" {
		t.Fatalf("显式 Referer 被覆盖: %q", gotCustom)
	}
}

// 全局 pdfa/pdfh（非 jsp.*）也必须是节点语义：分享双星等脚本直接写
// pdfa(html, ".list&&li") 再 pdfh(it, "a&&Text")。
func TestGlobalPdfaReturnsNodes(t *testing.T) {
	e := New()
	src := `function probe() {
		return pdfa("<ul><li><a href='/1'>甲</a></li><li><a href='/2'>乙</a></li></ul>", "ul&&li")
			.map(function (it) { return pdfh(it, "a&&Text") + "|" + pdfh(it, "a&&href") });
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	v, err := e.Call("probe")
	if err != nil {
		t.Fatal(err)
	}
	arr, ok := v.Export().([]any)
	if !ok || len(arr) != 2 || arr[0] != "甲|/1" || arr[1] != "乙|/2" {
		t.Fatalf("全局 pdfa 节点链路错误: %#v", v.Export())
	}
}

// drpy2 的 oheaders：init/pre 时把 rule.headers 深拷贝挂到全局，脚本用它设请求头。
func TestOHeadersFromRuleHeaders(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		headers: {"User-Agent": "UA-test"},
		一级: $js.toString(() => {
			VODS = [{ vod_id: oheaders["User-Agent"], vod_name: "甲" }];
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	if err := e.Init(); err != nil {
		t.Fatal(err)
	}
	vods, err := e.VodCategory("1", 1)
	if err != nil || len(vods) != 1 || vods[0].VodID != "UA-test" {
		t.Fatalf("vods=%+v err=%v（oheaders 未注入）", vods, err)
	}
}

// setResult2：入参是 {list:[...]}，直接把 list 写进 VODS。
func TestSetResult2FillsVODS(t *testing.T) {
	e := New()
	src := `var rule = {
		host: "http://example.test",
		一级: $js.toString(() => {
			setResult2({ list: [{ vod_id: "a1", vod_name: "甲" }, { vod_id: "a2", vod_name: "乙" }] });
		}),
	}`
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	vods, err := e.VodCategory("1", 1)
	if err != nil || len(vods) != 2 || vods[1].VodName != "乙" {
		t.Fatalf("vods=%+v err=%v（setResult2 未写入 VODS）", vods, err)
	}
}

// 脚本用 Host 头做域名伪装（豆瓣 frodo.douban.com 等）：Go 必须写 req.Host，
// 只放 Header 里不会发到线上。
func TestReqHonorsHostHeader(t *testing.T) {
	var gotHost string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	e := New()
	src := fmt.Sprintf(`function probe() { return fetch(%q, {headers: {"Host": "frodo.douban.com"}}); }`, srv.URL)
	if err := e.Load(src); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Call("probe"); err != nil {
		t.Fatal(err)
	}
	if gotHost != "frodo.douban.com" {
		t.Fatalf("Host=%q, want frodo.douban.com（Host 头未被应用到请求）", gotHost)
	}
}
