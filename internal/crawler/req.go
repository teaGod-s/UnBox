package crawler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/unbox/unbox/internal/httpx"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const crawlerUA = "okhttp/3.12.11"

type reqOpts struct {
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Data    string            `json:"data"`
	Timeout int64             `json:"timeout"`
}

// installReq 把 req(url, opts) 注入 vm。opts.data 为字符串时作 body。
func (e *Engine) installReq(hc *http.Client) {
	if hc == nil {
		hc = httpx.NewClient(30 * time.Second)
	}
	e.hc = hc
	// 提前取包级 url.Parse：闭包里局部变量 url 会遮蔽 net/url 包名。
	parseURL := url.Parse
	_ = e.vm.Set("req", func(call goja.FunctionCall) goja.Value {
		rawURL := call.Argument(0).String()
		url := e.resolveRequestURL(rawURL)
		var o reqOpts
		if !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			obj := call.Argument(1).ToObject(e.vm)
			o.Method = valueString(obj.Get("method"))
			// data/body 可能是字符串，也可能是对象（drpy2 的 post 常传
			// {data:{params,sql}}）：对象按 JSON 序列化，否则脚本发出去的是
			// "[object Object]"，SQL 类接口直接失败。
			o.Data = bodyString(obj.Get("data"))
			if o.Data == "" {
				o.Data = bodyString(obj.Get("body"))
			}
			if value := obj.Get("timeout"); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				o.Timeout = value.ToInteger()
			}
			if hv := obj.Get("headers"); hv != nil && !goja.IsUndefined(hv) && !goja.IsNull(hv) {
				var headers map[string]string
				if err := e.vm.ExportTo(hv, &headers); err == nil {
					o.Headers = headers
				}
			}
		}
		method := strings.ToUpper(o.Method)
		if method == "" {
			method = http.MethodGet
		}
		var body io.Reader
		if o.Data != "" {
			body = strings.NewReader(o.Data)
		}
		req, err := http.NewRequestWithContext(e.activeCtx(), method, url, body)
		if err != nil {
			panic(e.vm.NewGoError(fmt.Errorf("req 构造请求失败: %w", err)))
		}
		for k, v := range e.headers {
			req.Header.Set(k, v)
		}
		for k, v := range o.Headers {
			req.Header.Set(k, v)
		}
		if req.Header.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", crawlerUA)
		}
		// 脚本常用 Host 头做域名伪装（豆瓣 frodo.douban.com 等）。Go 的
		// http.Request 不认 Header["Host"]，必须写到 req.Host 才会发到线上。
		if host := req.Header.Get("Host"); host != "" {
			req.Host = host
			req.Header.Del("Host")
		}
		// drpy2 的 request() 会自动补 Referer=站点根（getHome）：不少站点
		// 首个请求没有 Referer 会返回指纹校验页/空壳（分享双星等），
		// 表现为分类列表 0 条。规则/脚本显式设置的 Referer 优先。
		if req.Header.Get("Referer") == "" {
			if u, perr := parseURL(url); perr == nil && u.Host != "" {
				req.Header.Set("Referer", u.Scheme+"://"+u.Host)
			}
		}
		if len(e.cookies) > 0 && req.Header.Get("Cookie") == "" {
			parts := make([]string, 0, len(e.cookies))
			for k, v := range e.cookies {
				parts = append(parts, k+"="+v)
			}
			req.Header.Set("Cookie", strings.Join(parts, "; "))
		}
		client := hc
		if o.Timeout > 0 {
			copyClient := *hc
			copyClient.Timeout = time.Duration(o.Timeout) * time.Millisecond
			client = &copyClient
		}
		resp, b, err := httpx.DoReadAll(client, req, 16<<20)
		if err != nil {
			panic(e.vm.NewGoError(fmt.Errorf("req 请求失败: %w", explainRequestError(url, err))))
		}
		defer resp.Body.Close()
		out := e.vm.NewObject()
		_ = out.Set("content", decodeBody(b, resp.Header.Get("Content-Type")))
		_ = out.Set("statusCode", resp.StatusCode)
		if resp.Request != nil && resp.Request.URL != nil {
			_ = out.Set("finalUrl", resp.Request.URL.String())
		} else {
			_ = out.Set("finalUrl", url)
		}
		headers := e.vm.NewObject()
		for k, values := range resp.Header {
			// set-cookie 必须保留成数组：真实脚本会写
			// `result.headers['set-cookie'].map(...)`，合并成字符串会报
			// `Cannot read property 'map' of undefined or null`。
			if strings.EqualFold(k, "set-cookie") {
				_ = headers.Set(k, e.vm.ToValue(values))
				_ = headers.Set(strings.ToLower(k), e.vm.ToValue(values))
				continue
			}
			joined := strings.Join(values, ", ")
			// 同时给出原始大小写与全小写键：脚本两种写法都有
			// （'Content-Type' 与 'content-type'）。
			_ = headers.Set(k, joined)
			_ = headers.Set(strings.ToLower(k), joined)
		}
		_ = out.Set("headers", headers)
		for _, c := range resp.Cookies() {
			e.cookies[c.Name] = c.Value
		}
		return out
	})
}

// explainRequestError 为「连接到本机端口被拒」补上可定位的说明。
//
// 部分 TVBox 脚本会拼出 http://127.0.0.1:<port>/proxy/<url> 这类地址，它们
// 指向 TVBox 客户端自带的本地代理/文件服务；UnBox 没有这个服务，裸的
// `connect: connection refused` 会让用户以为是自己网络的问题。
func explainRequestError(rawURL string, err error) error {
	u, parseErr := url.Parse(rawURL)
	if parseErr != nil || err == nil {
		return err
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return err
	}
	if !strings.Contains(err.Error(), "connection refused") {
		return err
	}
	return fmt.Errorf("%w（%s 指向 TVBox 客户端的本地代理/文件服务，UnBox 未运行该服务）", err, u.Host)
}

func decodeBody(b []byte, contentType string) string {
	contentType = strings.ToLower(contentType)
	gbk := strings.Contains(contentType, "gbk") || strings.Contains(contentType, "gb2312")
	utf8Declared := strings.Contains(contentType, "utf-8") || strings.Contains(contentType, "utf8")
	if !gbk && (utf8Declared || utf8.Valid(b)) {
		return string(b)
	}
	decoded, _, err := transform.String(simplifiedchinese.GBK.NewDecoder(), string(b))
	if err != nil {
		return string(b)
	}
	return decoded
}

func valueString(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	return value.String()
}

// bodyString 把请求体选项转成文本：字符串原样，对象/数组按 JSON 序列化。
func bodyString(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	if s, ok := value.Export().(string); ok {
		return s
	}
	b, err := json.Marshal(value.Export())
	if err != nil {
		return value.String()
	}
	return string(b)
}
