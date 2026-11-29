package crawler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/dop251/goja"
)

// extractVods interprets a dr_py list rule. Inline json: rules are read from
// the loaded rule object; HTML selectors remain the fallback for muban rules.
// fyclass 是当前浏览的分类 id（分类页才有）；drpy2 会把它拼进列表 vod_id，
// 详情再用首段当 fyclass（见 prefixClassID）。搜索/首页传空串。
func (e *Engine) extractVods(kind string, html string, rule *Rule, fyclass string) ([]Vod, error) {
	inline := e.inlineRule(kind)
	if strings.HasPrefix(strings.TrimSpace(inline), "json:") {
		return extractJSONVodsClass(html, strings.TrimSpace(inline), fyclass, rule)
	}

	effective := Rule{}
	if rule != nil {
		effective = *rule
	}
	applyMubanList(&effective, kind, e.readMuban())
	return extractHTMLVodsClass(html, &effective, fyclass), nil
}

// prefixClassID 复刻 drpy2 分类列表的 `分类$链接` id 语义：有 detailUrl 时，
// 列表 id 首段要带当前分类，详情请求才能填对 fyclass。
// 搜索/首页不带前缀（drpy2 对应解析路径不拼 MY_CATE）。
// id 已自带 `分类$`（一级字段写成 cat+id）时不再重复前缀，
// 否则会变成 `分类$分类$id`，把详情 fyclass 撑错。
func prefixClassID(fyclass string, rule *Rule, id string) string {
	if fyclass == "" || id == "" || rule == nil || rule.DetailURL == "" {
		return id
	}
	if strings.Contains(id, "$") {
		return id
	}
	return fyclass + "$" + id
}

// runJSList 执行 drpy2 的列表 js 规则（一级 / 搜索 / 推荐）。
// drpy2 用函数内 eval 跑脚本，脚本从 MY_CATE / MY_PAGE / MY_FL / KEY / input
// 等全局读参数，把结果写进全局 VODS；这里按同样约定注入全局并回读 VODS。
func (e *Engine) runJSList(kind, script string, vars map[string]any) ([]Vod, error) {
	_ = e.vm.Set("VODS", goja.Undefined())
	for key, value := range vars {
		_ = e.vm.Set(key, e.vm.ToValue(value))
	}
	if _, _, err := e.runRuleScript(script); err != nil {
		return nil, fmt.Errorf("js %s规则执行失败: %w", kind, err)
	}
	return vodsFromValue(e.vm.Get("VODS"))
}

// vodsFromValue 把脚本产出的列表值（VODS）转成 []Vod。
func vodsFromValue(value goja.Value) ([]Vod, error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil, nil
	}
	b, err := json.Marshal(value.Export())
	if err != nil {
		return nil, fmt.Errorf("js 列表结果导出失败: %w", err)
	}
	if strings.TrimSpace(string(b)) == "null" {
		return nil, nil
	}
	var vods []Vod
	if err := json.Unmarshal(b, &vods); err != nil {
		return nil, fmt.Errorf("js 列表结果格式错误: %w", err)
	}
	return vods, nil
}

// filterExtendValues 保证 MY_FL 始终是对象：脚本直接读 MY_FL.region，
// undefined 会抛 "Cannot read property 'region' of undefined"。
func filterExtendValues(extend map[string]string) map[string]string {
	if extend == nil {
		return map[string]string{}
	}
	return extend
}

// extractDetail interprets a dr_py detail rule. Inline json:/js: rules take
// precedence; object-form 二级（字段选择器 + tabs/lists 脚本）次之；
// declaration/template selectors remain the fallback.
func (e *Engine) extractDetail(html string, rule *Rule, id string, target string) (*Detail, error) {
	inline := strings.TrimSpace(e.inlineRule("二级"))
	switch {
	case strings.HasPrefix(inline, "json:"):
		return extractJSONDetail(html, strings.TrimPrefix(inline, "json:"), id)
	case strings.HasPrefix(inline, "js:"):
		return e.extractJSDetail(html, strings.TrimPrefix(inline, "js:"), rule, id)
	}
	if obj := e.detailRuleObject(); obj != nil {
		return e.extractObjectDetail(html, obj, rule, id, target)
	}

	effective := Rule{}
	if rule != nil {
		effective = *rule
	}
	applyMubanDetail(&effective, e.readMuban())
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, fmt.Errorf("详情页面解析失败: %w", err)
	}
	detail := &Detail{Vod: Vod{VodID: flexID(id)}}
	detail.Vod.VodName = firstNonEmpty(firstRule(doc, effective.DetailNameSelector), firstRule(doc, effective.NameSelector))
	detail.Vod.VodPic = firstRule(doc, effective.PicSelector)
	detail.Vod.VodRemarks = firstRule(doc, effective.RemarksSelector)
	detail.Vod.TypeName = firstRule(doc, effective.TypeSelector)
	detail.VodContent = firstRule(doc, effective.DetailContentSelector)
	detail.VodYear = firstRule(doc, effective.DetailYearSelector)
	detail.VodArea = firstRule(doc, effective.DetailAreaSelector)
	detail.VodPlayFrom, detail.VodPlayURL = parsePlay(doc, &effective)
	return detail, nil
}

// detailRuleObject 返回对象形态的 rule.二级（FongMi 二级字典），非对象返回 nil。
// 这类规则把字段选择器与 tabs/lists 脚本放在一个对象里（好趣/分享直播等直播站）。
func (e *Engine) detailRuleObject() *goja.Object {
	if e == nil || e.vm == nil {
		return nil
	}
	value := e.vm.Get("rule")
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	ruleObj, ok := value.(*goja.Object)
	if !ok {
		return nil
	}
	detail := ruleObj.Get("二级")
	if detail == nil || goja.IsUndefined(detail) || goja.IsNull(detail) {
		return nil
	}
	obj, ok := detail.(*goja.Object)
	if !ok {
		return nil
	}
	return obj
}

// extractObjectDetail 执行对象形态的二级规则：
// 字段选择器（title/img/desc/content，按 `;` 分段取第一段，title 第二段是类型名），
// tabs/lists 可为 js 脚本：tabs 读全局 TABS（线路名数组），lists 读全局 LISTS
// （[["标题$地址", ...], ...]），按 drpy2 语义拼成 vod_play_from / vod_play_url。
func (e *Engine) extractObjectDetail(html string, obj *goja.Object, rule *Rule, id, target string) (*Detail, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, fmt.Errorf("详情页面解析失败: %w", err)
	}
	detail := &Detail{Vod: Vod{VodID: flexID(id)}}
	opt := func(key string) string {
		v := obj.Get(key)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return ""
		}
		// 对象/数组不是选择器（这类字段里还可能放 is_json 等标志）。
		if _, isObject := v.(*goja.Object); isObject {
			return ""
		}
		return strings.TrimSpace(v.String())
	}
	firstSel := func(spec string) string {
		return strings.TrimSpace(strings.Split(spec, ";")[0])
	}
	// FongMi 二级字段用 `&&Text` / `&&Html` 取值；evalRule 认的是 `Text()` 形态。
	normalize := func(sel string) string {
		parts := strings.Split(sel, "&&")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		last := len(parts) - 1
		switch parts[last] {
		case "Text":
			parts[last] = "Text()"
		case "Html":
			parts[last] = "Html()"
		}
		return strings.Join(parts, "&&")
	}

	if spec := opt("title"); spec != "" {
		parts := strings.Split(spec, ";")
		detail.VodName = strings.TrimSpace(firstRule(doc, normalize(strings.TrimSpace(parts[0]))))
		if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
			detail.TypeName = strings.TrimSpace(firstRule(doc, normalize(strings.TrimSpace(parts[1]))))
		}
	}
	if spec := opt("desc"); spec != "" {
		parts := strings.Split(spec, ";")
		if len(parts) > 0 {
			detail.VodRemarks = strings.TrimSpace(firstRule(doc, normalize(strings.TrimSpace(parts[0]))))
		}
		if len(parts) > 1 {
			detail.VodYear = strings.TrimSpace(firstRule(doc, normalize(strings.TrimSpace(parts[1]))))
		}
		if len(parts) > 2 {
			detail.VodArea = strings.TrimSpace(firstRule(doc, normalize(strings.TrimSpace(parts[2]))))
		}
	}
	if spec := opt("content"); spec != "" {
		detail.VodContent = strings.TrimSpace(firstRule(doc, normalize(firstSel(spec))))
	}
	if spec := opt("img"); spec != "" {
		if pic := strings.TrimSpace(firstRule(doc, normalize(firstSel(spec)))); pic != "" {
			host := ""
			if rule != nil {
				host = rule.Host
			}
			detail.VodPic = joinURL(host, pic)
		}
	}

	from := []string{"在线播放"}
	if tabs := opt("tabs"); strings.HasPrefix(tabs, "js:") {
		list, err := e.runJSValues(strings.TrimPrefix(tabs, "js:"), html, target, "TABS")
		if err != nil {
			return nil, fmt.Errorf("二级 tabs 脚本执行失败: %w", err)
		}
		if len(list) > 0 {
			from = list
		}
	}
	detail.VodPlayFrom = strings.Join(from, "$$$")

	if lists := opt("lists"); strings.HasPrefix(lists, "js:") {
		rows, err := e.runJSLISTS(strings.TrimPrefix(lists, "js:"), html, target)
		if err != nil {
			return nil, fmt.Errorf("二级 lists 脚本执行失败: %w", err)
		}
		joined := make([]string, 0, len(rows))
		for _, row := range rows {
			items := make([]string, 0, len(row))
			for _, item := range row {
				// drpy2 只保留 "标题$地址" 两段，多余 $ 截掉。
				segs := strings.Split(item, "$")
				if len(segs) > 2 {
					segs = segs[:2]
				}
				items = append(items, strings.Join(segs, "$"))
			}
			joined = append(joined, strings.Join(items, "#"))
		}
		detail.VodPlayURL = strings.Join(joined, "$$$")
	}
	return detail, nil
}

// runJSValues 执行脚本并把全局 name 读成字符串数组（tabs 线路名）。
func (e *Engine) runJSValues(script, html, input, name string) ([]string, error) {
	_ = e.vm.Set("input", input)
	_ = e.vm.Set("html", html)
	_ = e.vm.Set(name, goja.Undefined())
	if _, _, err := e.runRuleScript(script); err != nil {
		return nil, err
	}
	return stringSliceValue(e.vm.Get(name)), nil
}

// runJSLISTS 执行 lists 脚本并读取全局 LISTS（按线路分组的 "标题$地址"）。
func (e *Engine) runJSLISTS(script, html, input string) ([][]string, error) {
	_ = e.vm.Set("input", input)
	_ = e.vm.Set("html", html)
	_ = e.vm.Set("play_url", "")
	_ = e.vm.Set("LISTS", goja.Undefined())
	if _, _, err := e.runRuleScript(script); err != nil {
		return nil, err
	}
	value := e.vm.Get("LISTS")
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil, nil
	}
	exported, ok := value.Export().([]any)
	if !ok {
		return nil, nil
	}
	rows := make([][]string, 0, len(exported))
	for _, row := range exported {
		items, ok := row.([]any)
		if !ok {
			continue
		}
		line := make([]string, 0, len(items))
		for _, item := range items {
			if s, ok := item.(string); ok {
				line = append(line, s)
			}
		}
		rows = append(rows, line)
	}
	return rows, nil
}

// stringSliceValue 把 goja 值转成字符串数组。
func stringSliceValue(value goja.Value) []string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	exported, ok := value.Export().([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(exported))
	for _, item := range exported {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func extractJSONDetail(raw, rule, id string) (*Detail, error) {
	parts := strings.Split(strings.TrimSpace(rule), ";")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
		return nil, fmt.Errorf("json 详情规则格式错误")
	}
	if looksLikeHTML([]byte(raw)) {
		return nil, fmt.Errorf("json 详情响应解析失败: 站点返回了网页而不是 JSON（开头: %s）", responseHead(raw))
	}
	var document any
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		return nil, fmt.Errorf("json 详情响应解析失败: %w", err)
	}
	value, ok := navigateJSON(document, parts[0])
	if !ok {
		return nil, fmt.Errorf("json 详情路径不存在: %s（响应开头: %s）", parts[0], responseHead(raw))
	}
	obj, ok := value.(map[string]any)
	if !ok {
		if items, isArray := value.([]any); isArray && len(items) > 0 {
			obj, ok = items[0].(map[string]any)
		}
	}
	if !ok {
		return nil, fmt.Errorf("json 详情路径不是对象: %s", parts[0])
	}
	detail := &Detail{Vod: Vod{VodID: flexID(id)}}
	for _, field := range parts[1:] {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		setDetailField(detail, field, evalJSONExpr(obj, field))
	}
	return detail, nil
}

func (e *Engine) extractJSDetail(html, script string, rule *Rule, id string) (*Detail, error) {
	if e == nil || e.vm == nil {
		return nil, fmt.Errorf("爬虫引擎未初始化")
	}
	_ = e.vm.Set("input", html)
	// orId 是 drpy2 detailParse 注入的「原始 vod_id」（可能带 @@片名@@封面 附加段），
	// 大量二级脚本用 orId.split("@@") 取值，缺了会 ReferenceError。
	_ = e.vm.Set("orId", id)
	vod := e.vm.NewObject()
	_ = vod.Set("vod_id", id)
	_ = e.vm.Set("VOD", vod)
	e.setFetchParams(rule)
	host := ""
	if rule != nil {
		host = rule.Host
	}
	_ = e.vm.Set("urljoin2", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return e.vm.ToValue("")
		}
		base := host
		path := call.Argument(0).String()
		if len(call.Arguments) > 1 {
			base = call.Argument(0).String()
			path = call.Argument(1).String()
		}
		return e.vm.ToValue(joinURL(base, path))
	})
	_, scopedVOD, err := e.runRuleScript(script)
	if err != nil {
		return nil, fmt.Errorf("js 详情规则执行失败: %w", err)
	}
	// 脚本里 `var VOD = {...}` 只活在函数作用域，优先用返回值；否则读全局。
	if scopedVOD != nil && !goja.IsUndefined(scopedVOD) && !goja.IsNull(scopedVOD) {
		_ = e.vm.Set("VOD", scopedVOD)
	}
	detail, err := exportDetail(e.vm.Get("VOD"))
	if err != nil {
		return nil, err
	}
	if detail.VodID == "" {
		detail.VodID = flexID(id)
	}
	return detail, nil
}

func setDetailField(detail *Detail, field, value string) {
	switch canonicalDetailField(field) {
	case "title", "name", "vod_name":
		detail.VodName = value
	case "id", "url", "vod_id":
		detail.VodID = flexID(value)
	case "cover", "pic", "image", "vod_pic":
		detail.VodPic = value
	case "description", "desc", "content", "vod_content":
		detail.VodContent = value
	case "year", "vod_year":
		detail.VodYear = value
	case "area", "vod_area":
		detail.VodArea = value
	case "cat_name", "type_name", "type":
		detail.TypeName = value
	case "remarks", "remark", "vod_remarks":
		detail.VodRemarks = value
	case "play_from", "vod_play_from":
		detail.VodPlayFrom = value
	case "play_url", "vod_play_url":
		detail.VodPlayURL = value
	}
}

func canonicalDetailField(expr string) string {
	for part := range strings.SplitSeq(expr, "+") {
		for candidate := range strings.SplitSeq(part, "||") {
			name := strings.ToLower(strings.TrimSpace(candidate))
			switch name {
			case "title", "name", "vod_name", "id", "url", "vod_id", "cover", "pic", "image", "vod_pic", "description", "desc", "content", "vod_content", "year", "vod_year", "area", "vod_area", "cat_name", "type_name", "type", "remarks", "remark", "vod_remarks", "play_from", "vod_play_from", "play_url", "vod_play_url":
				return name
			}
		}
	}
	return strings.ToLower(strings.TrimSpace(expr))
}

func applyMubanDetail(rule *Rule, values map[string]any) {
	if rule == nil {
		return
	}
	for key, raw := range values {
		if !strings.Contains(key, ".二级.") {
			continue
		}
		field := ""
		if _, after, ok := strings.CutLast(key, "."); ok {
			field = after
		}
		value := jsonScalarString(raw)
		switch strings.ToLower(strings.TrimSpace(field)) {
		case "title", "name":
			rule.DetailNameSelector = value
		case "desc", "description", "content":
			rule.DetailContentSelector = value
		case "pic", "cover", "image":
			rule.PicSelector = value
		case "year":
			rule.DetailYearSelector = value
		case "area":
			rule.DetailAreaSelector = value
		case "type", "type_name":
			rule.TypeSelector = value
		case "remarks", "remark":
			rule.RemarksSelector = value
		case "play", "play_selector":
			rule.PlaySelector = value
		case "play_name", "play_name_selector":
			rule.PlayNameSelector = value
		case "play_url", "play_url_selector":
			rule.PlayURLSelector = value
		}
	}
}

func (e *Engine) inlineRule(kind string) string {
	if e == nil || e.vm == nil {
		return ""
	}
	value := e.vm.Get("rule")
	if value == nil {
		return ""
	}
	obj := value.ToObject(e.vm)
	inline := obj.Get(kind)
	if inline == nil || goja.IsUndefined(inline) || goja.IsNull(inline) {
		return ""
	}
	// 脚本可能把规则字段设为对象（如 `搜索: muban.首图2.搜索2`，值是 Go 侧
	// NewDynamicObject）。对象不是内联规则；且这类对象没有 Object.prototype，
	// 对它调 String() 会 panic（Could not convert *goja.dynamicObject to
	// primitive），全站搜索时直接闪退。这里安全回退为空串，走 HTML/muban 路径。
	if _, isObject := inline.(*goja.Object); isObject {
		return ""
	}
	return inline.String()
}

// extractJSONVods 解析 json: 列表规则（无分类上下文，搜索/首页用）。
func extractJSONVods(raw, rule string) ([]Vod, error) {
	return extractJSONVodsClass(raw, rule, "", nil)
}

// extractJSONVodsClass 解析 json: 列表规则；fyclass 为当前分类（分类页非空），
// 非空且规则有 detailUrl 时给 id 字段拼 `分类$` 前缀（drpy2 语义）。
func extractJSONVodsClass(raw, rule string, fyclass string, ruleObj *Rule) ([]Vod, error) {
	parts := strings.Split(strings.TrimSpace(strings.TrimPrefix(rule, "json:")), ";")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
		return nil, fmt.Errorf("json 列表规则格式错误")
	}
	if looksLikeHTML([]byte(raw)) {
		return nil, fmt.Errorf("json 列表响应解析失败: 站点返回了网页而不是 JSON（开头: %s）", responseHead(raw))
	}
	var document any
	if err := json.Unmarshal(stripJSONP([]byte(raw)), &document); err != nil {
		return nil, fmt.Errorf("json 列表响应解析失败: %w", err)
	}
	value, ok := navigateJSON(document, parts[0])
	if !ok {
		// 站点会间歇性返回「外层结构在、列表键整个缺失」的空响应
		//（某影视源就时不时回 {"longData":{}}）：这不是规则写错，
		// 按「没有结果」处理，别把一次空响应报成搜索失败。
		if jsonParentExists(document, parts[0]) {
			return nil, nil
		}
		return nil, fmt.Errorf("json 列表路径不存在: %s（响应开头: %s）", parts[0], responseHead(raw))
	}
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("json 列表路径不是数组: %s（响应开头: %s）", parts[0], responseHead(raw))
	}

	vods := make([]Vod, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		var vod Vod
		for _, field := range parts[1:] {
			name := strings.TrimSpace(field)
			if name == "" {
				continue
			}
			value := evalJSONExpr(obj, name)
			// 链接/id 字段：drpy2 用 links.join("$") 连接 `a+b`，
			// 详情再按 "$" 拆成 fyclass + 真实 id（见 splitDetailID）。
			if isJSONIDField(name) {
				value = evalJSONIDExpr(obj, name)
				value = prefixClassID(fyclass, ruleObj, value)
			}
			setVodField(&vod, field, value)
		}
		if vod.VodID != "" || vod.VodName != "" {
			vods = append(vods, vod)
		}
	}
	return vods, nil
}

// stripJSONP 剥离 JSONP 外壳（`callback({...})` → `{...}`），原样返回非 JSONP。
//
// 某公版影像源等站点的 `.jsonp` 接口返回 `_callback({...})` 包裹体：
// 直接 json.Unmarshal 报 "invalid character '_'"，但参考 TVBox 引擎会剥掉
// callback 名与首尾括号再按 json 规则取字段。仅当整串以 `名字(` 开头且以 `)` 结尾、
// 中间是可解析 JSON 时才剥；纯 JSON（`{`/`[` 开头）与网页原样放行。
func stripJSONP(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 || trimmed[0] == '{' || trimmed[0] == '[' {
		return raw
	}
	open := bytes.IndexByte(trimmed, '(')
	if open <= 0 {
		return raw
	}
	// 尾部剥掉可选分号（某公版影像源真实响应 `_callback({...});`），保留右括号。
	end := bytes.LastIndexByte(trimmed, ')')
	if end <= open {
		return raw
	}
	inner := bytes.TrimSpace(trimmed[open+1 : end])
	if len(inner) == 0 || (inner[0] != '{' && inner[0] != '[') {
		return raw
	}
	// 只有内层能解析成 JSON 时才剥，避免把含糊串误改坏。
	if json.Valid(inner) {
		return inner
	}
	return raw
}

// responseHead 截取响应开头一小段，附在「路径不存在」类错误里。
//
// 这类错误绝大多数是因为站点返回了错误 JSON（如 {"code":500,"msg":"参数错误"}）
// 或干脆返回了网页；不带片段时只能靠猜。
func responseHead(raw string) string {
	const max = 120
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > max {
		return trimmed[:max] + "…"
	}
	return trimmed
}

// jsonParentExists 判断列表路径的上一级是否解析得出来。
// 用来区分「规则路径写错」（上级也不存在）和「站点返回了空列表」（只有叶子缺失）。
func jsonParentExists(document any, path string) bool {
	before, _, ok := strings.CutLast(path, ".")
	if !ok || before == "" {
		return false
	}
	_, ok = navigateJSON(document, before)
	return ok
}

func navigateJSON(value any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return value, true
	}
	for segment := range strings.SplitSeq(path, ".") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		obj, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = obj[segment]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func evalJSONExpr(obj map[string]any, expr string) string {
	parts := strings.Split(expr, "+")
	var out strings.Builder
	for _, part := range parts {
		value := ""
		for candidate := range strings.SplitSeq(part, "||") {
			if v, ok := navigateJSON(obj, strings.TrimSpace(candidate)); ok {
				value = jsonScalarString(v)
				if value != "" {
					break
				}
			}
		}
		out.WriteString(value)
	}
	return out.String()
}

// isJSONIDField 判断规则字段是不是「链接/id」。drpy2 按位置（第 5 段）判断，
// 这里按字段名判断：本引擎同时支持非标准排序与别名，按名字更稳。
func isJSONIDField(expr string) bool {
	switch canonicalVodField(expr) {
	case "id", "url", "vod_id", "cat_id", "en_id", "play_part_id", "playpartid", "vid":
		return true
	}
	return false
}

// evalJSONIDExpr 复刻 drpy2 的 id 字段：`a+b` 按 "$" 连接（links.join("$")），
// 而不是裸拼接。详情那一步再把 "$" 前一段当分类、后一段当真实 id。
// 某影视源这类规则靠它把搜索结果各自的分类带进详情请求。
func evalJSONIDExpr(obj map[string]any, expr string) string {
	parts := strings.Split(expr, "+")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		values = append(values, evalJSONExpr(obj, part))
	}
	return strings.Join(values, "$")
}

func jsonScalarString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		// JSON 整数 id（如 3331822）经 json.Unmarshal 会解析成 float64，
		// 不能直接 %v——大整数会输出科学计数法（3.331822e+06），详情 URL
		// 直接失效（某听书源实际线上根因）。整数按十进制输出，真小数保留。
		if v == math.Trunc(v) && !math.IsInf(v, 0) && math.Abs(v) <= 1<<53 {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return fmt.Sprintf("%t", v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func setVodField(vod *Vod, field, value string) {
	field = canonicalVodField(field)
	switch field {
	case "title", "name", "vod_name":
		vod.VodName = value
	case "titletxt", "titlealias":
		vod.VodName = value
	case "cover", "pic", "image", "vod_pic", "cover_pic", "coverpic":
		vod.VodPic = value
	case "id", "url", "vod_id":
		vod.VodID = flexID(value)
	case "cat_id", "en_id", "play_part_id", "playpartid", "vid":
		vod.VodID = flexID(value)
	case "description", "desc", "content", "vod_content":
		vod.VodContent = value
	case "cat_name", "type_name", "type":
		vod.TypeName = value
	case "remarks", "remark", "vod_remarks":
		vod.VodRemarks = value
	}
}

func canonicalVodField(expr string) string {
	for part := range strings.SplitSeq(expr, "+") {
		for candidate := range strings.SplitSeq(part, "||") {
			name := strings.ToLower(strings.TrimSpace(candidate))
			switch name {
			case "title", "name", "vod_name", "titletxt", "titlealias", "cover", "pic", "image", "vod_pic", "cover_pic", "coverpic", "id", "url", "vod_id", "cat_id", "en_id", "play_part_id", "playpartid", "vid", "description", "desc", "content", "vod_content", "cat_name", "type_name", "type", "remarks", "remark", "vod_remarks":
				return name
			}
		}
	}
	return strings.ToLower(strings.TrimSpace(expr))
}

func extractHTMLVods(html string, rule *Rule) []Vod {
	return extractHTMLVodsClass(html, rule, "")
}

// extractHTMLVodsClass 解析 HTML 列表；fyclass 非空且规则有 detailUrl 时，
// id 同样拼 `分类$` 前缀（drpy2 的 HTML 分类解析也这样做）。
func extractHTMLVodsClass(html string, rule *Rule, fyclass string) []Vod {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil
	}
	selector := rule.VodSelector
	if selector == "" {
		selector = ".item, .module-item, .stui-vodlist__box"
	}
	vods := make([]Vod, 0)
	doc.Find(selector).Each(func(_ int, item *goquery.Selection) {
		itemDoc := itemToDocument(item)
		id := firstRule(itemDoc, rule.IDSelector)
		name := firstRule(itemDoc, rule.NameSelector)
		pic := firstRule(itemDoc, rule.PicSelector)
		remarks := firstRule(itemDoc, rule.RemarksSelector)
		typeName := firstRule(itemDoc, rule.TypeSelector)
		if id == "" {
			id, _ = item.Find("a").First().Attr("href")
		}
		id = prefixClassID(fyclass, rule, id)
		if name == "" {
			name = strings.TrimSpace(item.Text())
		}
		if id != "" || name != "" {
			vods = append(vods, Vod{VodID: flexID(id), VodName: name, VodPic: pic, TypeName: typeName, VodRemarks: remarks})
		}
	})
	return vods
}

func applyMubanList(rule *Rule, kind string, values map[string]any) {
	if rule == nil {
		return
	}
	for key, raw := range values {
		if strings.Contains(key, "."+kind+".") {
			field := ""
			if _, after, ok := strings.CutLast(key, "."); ok {
				field = after
			}
			applyMubanField(rule, field, raw)
			continue
		}
		if !strings.HasSuffix(key, "."+kind) {
			continue
		}
		obj, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for field, value := range obj {
			applyMubanField(rule, field, value)
		}
	}
}

func applyMubanField(rule *Rule, field string, raw any) {
	value := jsonScalarString(raw)
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "vod", "vod_selector", "selector", "list":
		rule.VodSelector = value
	case "name", "title", "name_selector":
		rule.NameSelector = value
	case "pic", "cover", "pic_selector":
		rule.PicSelector = value
	case "id", "id_selector":
		rule.IDSelector = value
	case "type", "type_selector":
		rule.TypeSelector = value
	case "remarks", "remark", "remarks_selector":
		rule.RemarksSelector = value
	}
}
