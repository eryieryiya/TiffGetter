package tiles

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// imageBody 返回超过最小长度阈值且带 PNG 文件头的字节。
//
// Returns:
//
//	字节内容。
func imageBody() []byte {
	header := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	return append(header, bytes.Repeat([]byte{0x00}, 152)...)
}

// newTestDownloader 构造快速重试的下载器。
//
// Args:
//
//	server: 测试服务器。
//
// Returns:
//
//	*Downloader。
func newTestDownloader(server *httptest.Server) *Downloader {
	return &Downloader{
		Client:        server.Client(),
		MaxRetries:    3,
		Backoff:       time.Millisecond,
		RetryAfterCap: time.Second,
	}
}

// TestFetchSuccess 校验正常瓦片下载。
func TestFetchSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(imageBody())
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if !result.OK || len(result.Content) != len(imageBody()) {
		t.Fatalf("下载失败: %+v", result)
	}
}

// TestFetchForbiddenNoRetry 校验 403 不重试。
func TestFetchForbiddenNoRetry(t *testing.T) {
	var count int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&count, 1)
		writer.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.OK || result.Kind != contract.FailureForbidden {
		t.Fatalf("应为 forbidden: %+v", result)
	}
	if atomic.LoadInt32(&count) != 1 {
		t.Fatalf("403 不应重试: %d", count)
	}
	if result.HTTPStatus == nil || *result.HTTPStatus != 403 {
		t.Fatalf("HTTP 状态缺失")
	}
}

// TestFetchRetryAfter 校验 429 后按 Retry-After 重试成功。
func TestFetchRetryAfter(t *testing.T) {
	var count int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		current := atomic.AddInt32(&count, 1)
		if current == 1 {
			writer.Header().Set("Retry-After", "0")
			writer.WriteHeader(http.StatusTooManyRequests)
			return
		}
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(imageBody())
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if !result.OK {
		t.Fatalf("应在重试后成功: %+v", result)
	}
	if atomic.LoadInt32(&count) != 2 {
		t.Fatalf("重试次数错误: %d", count)
	}
}

// TestFetchServerErrorExhaustsRetries 校验 5xx 重试耗尽。
func TestFetchServerErrorExhaustsRetries(t *testing.T) {
	var count int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&count, 1)
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.OK || result.Kind != contract.FailureServer {
		t.Fatalf("应为 server: %+v", result)
	}
	if atomic.LoadInt32(&count) != 4 {
		t.Fatalf("应尝试 4 次: %d", count)
	}
}

// TestFetchHTTPErrorNoRetry 校验其他 4xx 不重试。
func TestFetchHTTPErrorNoRetry(t *testing.T) {
	var count int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&count, 1)
		writer.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.Kind != contract.FailureHTTPError {
		t.Fatalf("应为 http_error: %+v", result)
	}
	if atomic.LoadInt32(&count) != 1 {
		t.Fatalf("404 不应重试: %d", count)
	}
}

// TestFetchBlocked 校验 X-Blocked 响应。
func TestFetchBlocked(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Header().Set("X-Blocked", "1")
		writer.Write(imageBody())
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.Kind != contract.FailureBlocked {
		t.Fatalf("应为 blocked: %+v", result)
	}
}

// TestFetchInvalidContentType 校验非图片 Content-Type。
func TestFetchInvalidContentType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/html")
		writer.Write(imageBody())
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.Kind != contract.FailureInvalidContent {
		t.Fatalf("应为 invalid_content: %+v", result)
	}
}

// TestFetchInvalidMagic 校验图片文件头无效。
func TestFetchInvalidMagic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(bytes.Repeat([]byte("<html>"), 40))
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.Kind != contract.FailureInvalidContent {
		t.Fatalf("应为 invalid_content: %+v", result)
	}
}

// TestFetchTooShort 校验内容过短。
func TestFetchTooShort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Write([]byte{1, 2, 3})
	}))
	defer server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), server.URL)
	if result.Kind != contract.FailureInvalidContent {
		t.Fatalf("应为 invalid_content: %+v", result)
	}
}

// TestFetchConnectionError 校验连接失败重试后返回 network。
func TestFetchConnectionError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {}))
	url := server.URL
	server.Close()
	result := newTestDownloader(server).Fetch(context.Background(), url)
	if result.OK {
		t.Fatalf("连接失败不应成功")
	}
	if result.Kind != contract.FailureNetwork {
		t.Fatalf("应为 network: %+v", result)
	}
}

// TestFetchCancelled 校验上下文取消。
func TestFetchCancelled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(imageBody())
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := newTestDownloader(server).Fetch(ctx, server.URL)
	if result.Kind != contract.FailureCancelled {
		t.Fatalf("应为 cancelled: %+v", result)
	}
}

// TestClassifyError 校验 TLS 与超时分类。
func TestClassifyError(t *testing.T) {
	if classifyError(context.DeadlineExceeded) != contract.FailureTimeout {
		t.Fatalf("DeadlineExceeded 应映射为 timeout")
	}
	if classifyError(&timeoutError{}) != contract.FailureTimeout {
		t.Fatalf("net timeout 应映射为 timeout")
	}
	if classifyError(context.Canceled) != contract.FailureNetwork {
		t.Fatalf("普通错误应映射为 network")
	}
}

// timeoutError 模拟 net.Error 超时。
type timeoutError struct{}

// Error 返回错误文本。
func (e *timeoutError) Error() string { return "timeout" }

// Timeout 标记为超时。
func (e *timeoutError) Timeout() bool { return true }

// Temporary 标记为临时错误。
func (e *timeoutError) Temporary() bool { return true }

// TestRetryAfterDuration 校验 Retry-After 解析与上限。
func TestRetryAfterDuration(t *testing.T) {
	if wait, ok := retryAfterDuration("2", time.Second); !ok || wait != time.Second {
		t.Fatalf("上限截断错误: %v %v", wait, ok)
	}
	if wait, ok := retryAfterDuration("1", 30*time.Second); !ok || wait != time.Second {
		t.Fatalf("正常解析错误: %v %v", wait, ok)
	}
	if _, ok := retryAfterDuration("abc", time.Second); ok {
		t.Fatalf("非法值不应解析成功")
	}
	if _, ok := retryAfterDuration("", time.Second); ok {
		t.Fatalf("空值不应解析成功")
	}
}

// TestNewHTTPClientTLS 校验 TLS 策略设置。
func TestNewHTTPClientTLS(t *testing.T) {
	client := NewHTTPClient(false)
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil || !transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("应跳过 TLS 校验")
	}
	strict := NewHTTPClient(true)
	strictTransport := strict.Transport.(*http.Transport)
	if strictTransport.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("应校验 TLS")
	}
}

// TestBackoffDuration 校验指数退避。
func TestBackoffDuration(t *testing.T) {
	if backoffDuration(100*time.Millisecond, 1) != 100*time.Millisecond {
		t.Fatalf("第一次退避错误")
	}
	if backoffDuration(100*time.Millisecond, 3) != 400*time.Millisecond {
		t.Fatalf("第三次退避错误")
	}
}
