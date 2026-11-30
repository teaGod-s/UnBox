package crawler

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/dop251/goja"
)

func (e *Engine) installHelpers() {
	_ = e.vm.Set("log", func(call goja.FunctionCall) goja.Value {
		args := make([]any, len(call.Arguments))
		for i, a := range call.Arguments {
			args[i] = a.Export()
		}
		log.Print(args...)
		return goja.Undefined()
	})
	_ = e.vm.Set("print", func(call goja.FunctionCall) goja.Value {
		args := make([]any, len(call.Arguments))
		for i, a := range call.Arguments {
			args[i] = a.Export()
		}
		log.Print(args...)
		return goja.Undefined()
	})
	urlHelper := func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return e.vm.ToValue("")
		}
		if len(call.Arguments) == 1 {
			return e.vm.ToValue(call.Argument(0).String())
		}
		return e.vm.ToValue(joinURL(call.Argument(0).String(), call.Argument(1).String()))
	}
	_ = e.vm.Set("urljoin2", urlHelper)
	_ = e.vm.Set("buildUrl", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return urlHelper(call)
		}
		if _, ok := call.Argument(1).Export().(string); ok {
			return urlHelper(call)
		}
		base := call.Argument(0).String()
		params := call.Argument(1).ToObject(e.vm)
		values := params.Export()
		if m, ok := values.(map[string]any); ok {
			u, parseErr := url.Parse(base)
			if parseErr == nil {
				query := u.Query()
				for key, value := range m {
					query.Set(key, valueString(e.vm.ToValue(value)))
				}
				u.RawQuery = query.Encode()
				return e.vm.ToValue(u.String())
			}
		}
		return urlHelper(call)
	})
	_ = e.vm.Set("urlDeal", urlHelper)
	fetch := func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return e.vm.ToValue("")
		}
		opts := e.vm.NewObject()
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			opts = call.Argument(1).ToObject(e.vm)
		}
		value, err := e.Call("req", e.vm.ToValue(call.Argument(0).String()), opts)
		if err != nil {
			panic(e.vm.NewGoError(err))
		}
		return value.ToObject(e.vm).Get("content")
	}
	_ = e.vm.Set("fetch", fetch)
	_ = e.vm.Set("request", fetch)
	// jsp 是 drpy2 脚本的 jQuery 风格选择器 shim：极多脚本（某影视源、某影视源、
	// 某听书源等）在详情/解析里写 `pdfh=jsp.pdfh; pdfa=jsp.pdfa; pd=jsp.pd;`。
	// 三个函数都是 (html, selector) → 结果：pdfh 取第一个匹配值（字符串），
	// pdfa 返回全部匹配值（数组），pd 同 pdfh 取第一个。选择器语法与 evalRule
	// 完全一致（p:eq(3)、&&Text、&&Html、&&src、data-* 等）。
	_ = e.vm.Set("jsp", map[string]func(goja.FunctionCall) goja.Value{
		"pdfh": e.jspPick(false),
		"pd":   e.jspPick(false),
		"pdfa": e.jspPick(true),
	})
	// setResult 是 drpy2 的列表收尾原语（一级/搜索）：接收
	// [{url,title,img,pic_url,desc,...}]，组装成全局 VODS 并返回。
	// 缺了它（或错误地只写 VOD）时，脚本跑完 VODS 仍为空，分类/搜索列表一条都
	// 出不来——分享戏曲这类用 setResult 的站点整站「看不了」。
	// 兼容旧行为：脚本同时设置过 VOD 且其 vod_play_url 为空时，用同一批
	// title/url 兜底补播放地址（部分详情脚本依赖）。
	_ = e.vm.Set("setResult", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return e.vm.ToValue([]any{})
		}
		arr, ok := call.Argument(0).Export().([]any)
		if !ok {
			arr = []any{}
		}
		field := func(m map[string]any, keys ...string) string {
			for _, k := range keys {
				if v, exists := m[k]; exists && v != nil {
					if s := valueString(e.vm.ToValue(v)); s != "" {
						return s
					}
				}
			}
			return ""
		}
		vods := make([]any, 0, len(arr))
		var titles, urls []string
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			title, url := field(m, "title"), field(m, "url")
			vod := map[string]any{
				"vod_id":       url,
				"vod_name":     title,
				"vod_remarks":  field(m, "desc"),
				"vod_content":  field(m, "content"),
				"vod_pic":      field(m, "pic_url", "img"),
				"type_name":    field(m, "tname"),
				"vod_year":     field(m, "year"),
				"vod_actor":    field(m, "actor"),
				"vod_director": field(m, "director"),
				"vod_area":     field(m, "area"),
			}
			vods = append(vods, vod)
			titles = append(titles, title)
			urls = append(urls, url)
		}
		result := e.vm.ToValue(vods)
		_ = e.vm.Set("VODS", result)

		vodVal := e.vm.Get("VOD")
		if vodVal == nil || goja.IsUndefined(vodVal) || goja.IsNull(vodVal) {
			return result
		}
		vod := vodVal.ToObject(e.vm)
		// 已有播放地址则不覆盖（脚本通常手动 set 过 vod_play_url）。
		existing := vod.Get("vod_play_url")
		if existing != nil && !goja.IsUndefined(existing) && !goja.IsNull(existing) && strings.TrimSpace(existing.String()) != "" {
			return result
		}
		var parts []string
		for i := range urls {
			parts = append(parts, titles[i]+"$"+urls[i])
		}
		_ = vod.Set("vod_play_url", strings.Join(parts, "#"))
		_ = vod.Set("vod_play_from", "线路")
		return result
	})
	// setResult2 是 drpy2 的另一种列表收尾：入参是 {list:[...]} 整体结果对象，
	// 直接把 list 写进 VODS（分享豆瓣等脚本用它）。
	_ = e.vm.Set("setResult2", func(call goja.FunctionCall) goja.Value {
		list := goja.Value(e.vm.ToValue([]any{}))
		if len(call.Arguments) > 0 {
			if arg := call.Argument(0); arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
				if v := arg.ToObject(e.vm).Get("list"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
					list = v
				}
			}
		}
		_ = e.vm.Set("VODS", list)
		return list
	})

	// http(url, opts) 是 FongMi 脚本里的另一个取正文原语（等价于 fetch）：
	// 真实脚本会写 `this.content = http(url, {headers:{Referer: ...}})`。
	// 不改名注入，脚本会直接报 `ReferenceError: http is not defined`。
	_ = e.vm.Set("http", fetch)
	_ = e.vm.Set("fetch_params", e.vm.NewObject())

	// post(url, opts) 是 drpy2 的 POST 原语：等价于 req(url, {...opts, method:"POST"})。
	// 真实规则用 `post2 = (_url,_data) => post(_url,{data:_data,headers:...})` 直接
	// 传对象 data，缺少 post 会在规则执行时 ReferenceError。
	_ = e.vm.Set("post", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return e.vm.ToValue("")
		}
		opts := e.vm.NewObject()
		if len(call.Arguments) > 1 {
			if arg := call.Argument(1); !goja.IsUndefined(arg) && !goja.IsNull(arg) {
				opts = arg.ToObject(e.vm)
			}
		}
		_ = opts.Set("method", "POST")
		value, err := e.Call("req", e.vm.ToValue(call.Argument(0).String()), opts)
		if err != nil {
			panic(e.vm.NewGoError(err))
		}
		return value.ToObject(e.vm).Get("content")
	})

	// $js 是 drpy2 引擎暴露的规则书写辅助：$js.toString(() => {...}) 把函数体
	// 转成以 "js:" 开头的规则字符串。很多真实规则文件在顶层就用它（分享歌厅等），
	// 缺了会在加载阶段直接 ReferenceError: $js is not defined。
	if _, err := e.vm.RunString(`globalThis.$js = { toString(func) {
	let s = String(func);
	return s.replace(/^\(\)(\s+)?=>(\s+)?\{/, "js:").replace(/\}$/, "");
} };`); err != nil {
		log.Printf("crawler: 注入 $js 失败: %v", err)
	}
	_ = e.vm.Set("base64Encode", func(call goja.FunctionCall) goja.Value {
		return e.vm.ToValue(base64.StdEncoding.EncodeToString([]byte(call.Argument(0).String())))
	})
	_ = e.vm.Set("base64Decode", func(call goja.FunctionCall) goja.Value {
		b, _ := base64.StdEncoding.DecodeString(call.Argument(0).String())
		return e.vm.ToValue(string(b))
	})
	_ = e.vm.Set("md5", func(call goja.FunctionCall) goja.Value {
		h := md5.Sum([]byte(call.Argument(0).String()))
		return e.vm.ToValue(hex.EncodeToString(h[:]))
	})
	// md5X 是 FongMi 引擎脚本的全局 md5 别名（金牌影视等脚本
	// function md5Text(v){ return md5X(v) }），语义与 md5 完全一致。
	_ = e.vm.Set("md5X", func(call goja.FunctionCall) goja.Value {
		h := md5.Sum([]byte(call.Argument(0).String()))
		return e.vm.ToValue(hex.EncodeToString(h[:]))
	})
	_ = e.vm.Set("sleep", func(call goja.FunctionCall) goja.Value {
		time.Sleep(time.Duration(call.Argument(0).ToInteger()) * time.Millisecond)
		return goja.Undefined()
	})
	_ = e.vm.Set("cookie", func(call goja.FunctionCall) goja.Value {
		key := call.Argument(0).String()
		if len(call.Arguments) > 1 {
			e.cookies[key] = call.Argument(1).String()
			return goja.Undefined()
		}
		return e.vm.ToValue(e.cookies[key])
	})
	_ = e.vm.Set("header", func(call goja.FunctionCall) goja.Value {
		key := call.Argument(0).String()
		if len(call.Arguments) > 1 {
			e.headers[key] = call.Argument(1).String()
			return goja.Undefined()
		}
		return e.vm.ToValue(e.headers[key])
	})
	_ = e.vm.Set("join", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return e.vm.ToValue("")
		}
		var values []string
		_ = e.vm.ExportTo(call.Argument(0), &values)
		sep := ""
		if len(call.Arguments) > 1 {
			sep = call.Argument(1).String()
		}
		return e.vm.ToValue(strings.Join(values, sep))
	})
	// console shim：goja 无 console 全局，drpy2/ESM 脚本的 catch 日志会抛
	// ReferenceError 并中断动作；注入最小 console 映射到既有日志输出。
	// 参数按空格连接（浏览器 console 语义），不依赖 fmt.Sprint 的相邻字符串规则。
	console := e.vm.NewObject()
	logConsole := func(level string, call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, consoleArgString(a))
		}
		log.Print("[console." + level + "] " + strings.Join(parts, " "))
		return goja.Undefined()
	}
	for _, level := range []string{"log", "info", "warn", "error", "debug"} {
		level := level
		_ = console.Set(level, func(call goja.FunctionCall) goja.Value {
			return logConsole(level, call)
		})
	}
	// 其余 console 方法补 no-op，避免脚本因缺方法中断（时间/分组/断言等
	// 在同步运行时没有实际语义）。
	for _, name := range []string{
		"time", "timeEnd", "timeLog", "group", "groupCollapsed", "groupEnd",
		"trace", "assert", "table", "dir", "dirxml", "count", "countReset",
	} {
		_ = console.Set(name, func(call goja.FunctionCall) goja.Value {
			return goja.Undefined()
		})
	}
	_ = e.vm.Set("console", console)
	// setTimeout shim：goja 无定时器全局，drpy2 脚本常用 setTimeout 做日志/延迟
	// （如 lf_search3_min.js 的 10ms console.log）。这里同步执行回调，并把等待
	// 上限压在 1000ms，避免脚本把引擎卡死；不承载真正异步定时的语义。
	_ = e.vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return e.vm.ToValue(0)
		}
		ms := call.Argument(1).ToInteger()
		if ms > 0 {
			if ms > 1000 {
				ms = 1000
			}
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		if _, err := fn(goja.Undefined()); err != nil {
			log.Printf("[console.error] setTimeout 回调执行失败: %v", err)
		}
		return e.vm.ToValue(0)
	})
	// clearTimeout 为 no-op：同步 shim 的回调在返回前就已执行完，无待取消的定时器。
	_ = e.vm.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	installUAConstants(e)
}

// 常用 UA 常量。drpy2 引擎库在自身脚本顶部定义它们，而 UnBox 加载的是站点
// 规则（ext）而不是引擎库，规则里直接引用 PC_UA 就会报 ReferenceError。
// 取值与 drpy2.min.js 保持一致。
const (
	uaMobile = "Mozilla/5.0 (Linux; Android 11; Pixel 5) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) Chrome/90.0.4430.91 Mobile Safari/537.36"
	uaPC = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) Chrome/95.0.4638.54 Safari/537.36"
	uaUC = "Mozilla/5.0 (Linux; U; Android 9; zh-CN; MI 9 Build/PKQ1.181121.001) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/57.0.2987.108 " +
		"UCBrowser/12.5.5.1035 Mobile Safari/537.36"
	uaIOS = "Mozilla/5.0 (iPhone; CPU iPhone OS 13_2_3 like Mac OS X) " +
		"AppleWebKit/605.1.15 (KHTML, like Gecko) Version/13.0.3 Mobile/15E148 Safari/604.1"
)

// installUAConstants 注入 drpy2 约定的 UA 全局常量。
func installUAConstants(e *Engine) {
	for name, value := range map[string]string{
		"MOBILE_UA": uaMobile,
		"PC_UA":     uaPC,
		"UC_UA":     uaUC,
		"IOS_UA":    uaIOS,
		"UA":        "Mozilla/5.0",
	} {
		_ = e.vm.Set(name, e.vm.ToValue(value))
	}
}

// consoleArgString 把 console 参数转成文本；undefined/null 用 JS 拼写，
// 其余走 fmt.Sprint（对象显示为 Go 结构，仅用于日志排查）。
func consoleArgString(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	return fmt.Sprint(v.Export())
}

// jspPick 构造 jsp.pdfh/pdfa/pd 之一：all=true 时返回全部匹配值数组，
// 否则返回第一个匹配值（drpy2 语义：pdfh 取首个、pd 同取首个）。
//
// 参数 (html, selector)：selector 是 goquery/evalRule 语法，但 drpy2 习惯用
// 无括号的 `&&Text`/`&&Html`，以及裸属性名 `&&content`（读 meta 的 content
// 属性），evalRule 只认 Text()/Html()/href/src/data-*。这里把无括号形式归一化
// 成 evalRule 语法后再求值。HTML 用 DocumentFromReader 包一层（evalRule 期望
// Document）。找不到时 pdfh/pd 返回空串、pdfa 返回空数组。
func (e *Engine) jspPick(all bool) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		html, selector := "", ""
		if len(call.Arguments) > 0 {
			html = call.Argument(0).String()
		}
		if len(call.Arguments) > 1 {
			selector = call.Argument(1).String()
		}
		if strings.TrimSpace(selector) == "" {
			if all {
				return e.vm.ToValue([]string{})
			}
			return e.vm.ToValue("")
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
		if err != nil {
			if all {
				return e.vm.ToValue([]string{})
			}
			return e.vm.ToValue("")
		}
		// pdfa 在 drpy2 里返回的是「节点」（cheerio 选择集），脚本常写
		// pdfa(html, ".list&&li").forEach(it => pdfh(it, ".s&&Text"))。
		// 选择器最后一段是元素选择器时，返回节点外 HTML（可再交给 pdfh 解析）；
		// 最后一段是取值操作符（Text/attr/data-* 等）时仍返回取值数组。
		if all && !isExtractSegment(selector) {
			sel := doc.Selection
			for _, seg := range strings.Split(selector, "&&") {
				seg = strings.TrimSpace(seg)
				if seg == "" {
					continue
				}
				sel = findRuleSelection(sel, seg)
			}
			nodes := make([]string, 0, sel.Length())
			sel.Each(func(_ int, s *goquery.Selection) {
				h, _ := goquery.OuterHtml(s)
				nodes = append(nodes, h)
			})
			return e.vm.ToValue(nodes)
		}
		values := evalRule(doc, jspNormalizeSelector(selector))
		if all {
			return e.vm.ToValue(values)
		}
		if len(values) == 0 {
			return e.vm.ToValue("")
		}
		return e.vm.ToValue(values[0])
	}
}

// isExtractSegment 判断选择器最后一段是否是 drpy2 的取值操作符。
// 注意不把「裸属性名」算进来：pdfa(".list&&li") 里的 li 是元素选择器，
// 节点模式才能让脚本继续用 pdfh 取子字段。
func isExtractSegment(selector string) bool {
	parts := strings.Split(selector, "&&")
	last := strings.ToLower(strings.TrimSpace(parts[len(parts)-1]))
	switch last {
	case "text", "html", "text()", "html()", "href", "src", "trim", "ltrim", "rtrim":
		return true
	}
	for _, prefix := range []string{"attr(", "match(", "split(", "replace(", "substring(", "array("} {
		if strings.HasPrefix(last, prefix) {
			return true
		}
	}
	return isDataAttr(strings.TrimSpace(parts[len(parts)-1]))
}

// jspNormalizeSelector 把 drpy2 jsp 习惯的选择器语法归一化成 evalRule 能认的形式：
//   - &&Text → &&Text()、&&Html → &&Html()（evalRule 只认带括号）
//   - 最后一段是裸属性名（content、title 等 meta 属性）→ &&attr(name)
//
// 只有「最后一段」会按属性名解释——drpy2 语义里最后一段是取值操作符，前面都是
// 元素选择器（img/p 等标签必须保持标签语义）。href/src/data-* 已由 evalRule 原生支持。
func jspNormalizeSelector(sel string) string {
	parts := strings.Split(sel, "&&")
	if len(parts) == 0 {
		return sel
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	last := len(parts) - 1
	switch parts[last] {
	case "Text":
		parts[last] = "Text()"
	case "Html":
		parts[last] = "Html()"
	default:
		if isBareAttrName(parts[last]) {
			parts[last] = "attr(" + parts[last] + ")"
		}
	}
	return strings.Join(parts, "&&")
}

// isBareAttrName 判断一段选择器是否是裸属性名（如 content/title/alt/data-id）。
// 排除 evalRule 已支持的关键字（Text/Html/href/src）与带特殊语法的段（attr(...)、
// match(...)、split(...)、replace(...)、substring(...)、*:eq/lt 伪类、标签/类/ID
// 选择器、Stream data-* 已有单独处理）。
func isBareAttrName(seg string) bool {
	if seg == "" {
		return false
	}
	lower := strings.ToLower(seg)
	switch lower {
	case "text", "html", "href", "src", "trim", "ltrim", "rtrim":
		return false
	}
	if strings.HasPrefix(lower, "attr(") || strings.HasPrefix(lower, "match(") ||
		strings.HasPrefix(lower, "split(") || strings.HasPrefix(lower, "replace(") ||
		strings.HasPrefix(lower, "substring(") || strings.HasPrefix(lower, "array(") {
		return false
	}
	if isDataAttr(seg) {
		return false // evalRule 已原生支持裸 data-* 属性
	}
	// 纯 CSS 标识符（字母开头，只能含字母数字连字符下划线）才可能是属性名；
	// 含 . # [ ] : > 空格 等结构符的段是元素选择器，不是属性。
	for i, r := range seg {
		if i == 0 {
			if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '_') {
				return false
			}
			continue
		}
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' ||
			r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (e *Engine) setFetchParams(rule *Rule) {
	params := e.vm.NewObject()
	if rule != nil {
		if len(rule.Headers) > 0 {
			headers := e.vm.NewObject()
			for key, value := range rule.Headers {
				_ = headers.Set(key, value)
			}
			_ = params.Set("headers", headers)
		}
		if rule.Timeout > 0 {
			_ = params.Set("timeout", rule.Timeout)
		}
	}
	_ = e.vm.Set("fetch_params", params)
}
