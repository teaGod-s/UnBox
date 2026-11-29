package crawler

import (
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

// resolveLazy runs a dr_py lazy rule and returns the resolved media URL.
// dr_py scripts use both `input = "..."` and `input = {url: "..."}`;
// the initial object also exposes split() for scripts written against the
// older string-shaped input convention.
func (e *Engine) resolveLazy(flag, id string) (string, error) {
	if e == nil || e.vm == nil {
		return "", fmt.Errorf("爬虫引擎未初始化")
	}
	rule, err := e.Rule()
	if err != nil {
		return "", err
	}
	script := strings.TrimSpace(rule.Lazy)
	if script == "" {
		return id, nil
	}
	if strings.HasPrefix(script, "js:") {
		script = strings.TrimSpace(strings.TrimPrefix(script, "js:"))
	}
	e.setFetchParams(rule)

	// drpy2 的 lazy 里 input 初始是「原始地址字符串」：脚本会直接
	// request(input)、input.split("?")、input.replace(...)。同时又有一批脚本
	// 读 input.url（FongMi 风格）。用字符串包装对象同时满足两者：
	// 它有 String 原型上的 split/replace，也挂了 url/flag 属性，
	// 传给 req() 时 String() 仍得到原始地址。
	input := e.vm.ToValue(id).ToObject(e.vm)
	_ = input.Set("url", id)
	_ = input.Set("flag", flag)
	_ = e.vm.Set("input", input)

	scopedInput, _, err := e.runRuleScript(script)
	if err != nil {
		return "", fmt.Errorf("lazy 规则执行失败: %w", err)
	}
	// 脚本里 `var input = ...` 只活在函数作用域，优先用返回值；否则读全局。
	value := scopedInput
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		value = e.vm.Get("input")
	}
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return "", fmt.Errorf("lazy 规则未返回播放地址")
	}
	if object := value.ToObject(e.vm); object != nil {
		if url := valueString(object.Get("url")); url != "" {
			return url, nil
		}
	}
	if result := value.String(); result != "" {
		return result, nil
	}
	return "", fmt.Errorf("lazy 规则未返回播放地址")
}
