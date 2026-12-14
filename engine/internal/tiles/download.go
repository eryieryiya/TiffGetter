package tiles

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eryieryiya/tiffgetter-go/internal/contract"
)

// TileResult 是单张瓦片的下载结果。
type TileResult struct {
	OK         bool
	Content    []byte
	Kind       contract.FailureKind
	HTTPStatus *int
	Detail     string
	URL        string
}

// Success 构造成功结果。
//
// Args:
//
//	content: 瓦片字节。
//	url: 瓦片地址。
//
// Returns:
//
//	成功的 TileResult。
func Success(content []byte, url string) TileResult {
	return TileResult{OK: true, Content: content, URL: url}
}

// Failure 构造失败结果。
//
// Args:
//
//	kind: 失败分类。
//	detail: 失败说明。
//	url: 瓦片地址。
//	httpStatus: HTTP 状态，可为 nil。
//
// Returns:
//
//	失败的 TileResult。
func Failure(kind contract.FailureKind, detail string, url string, httpStatus *int) TileResult {
	return TileResult{OK: false, Kind: kind, Detail: detail, URL: url, HTTPStatus: httpStatus}
}

// NewHTTPClient 创建带 TLS 策略的 HTTP 客户端。
//
// Args:
//
//	verifyTLS: 是否校验 TLS 证书。
//
// Returns:
//
//	*http.Client，超时 60 秒。
func NewHTTPClient(verifyTLS bool) *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: !verifyTLS,
		},
	}
	return &http.Client{Transport: transport, Timeout: 60 * time.Second}
}

// Downloader 执行带重试与最小间隔的瓦片请求。
type Downloader struct {
	Client        *http.Client
	Headers       map[string]string
	MaxRetries    int
	Backoff       time.Duration
	RetryAfterCap time.Duration
	MinInterval   time.Duration

	mu       sync.Mutex
	lastCall time.Time
}

// NewDownloader 创建默认下载器。
//
// Args:
//
//	info: 数据源能力，用于 TLS 策略。
//
// Returns:
//
//	下载器，最大重试 3 次，退避 500ms。
func NewDownloader(info contract.SourceInfo) *Downloader {
	return &Downloader{
		Client:        NewHTTPClient(info.VerifyTLS),
		MaxRetries:    3,
		Backoff:       500 * time.Millisecond,
		RetryAfterCap: 30 * time.Second,
	}
}

// Fetch 请求并校验单张瓦片。
//
// Args:
//
//	ctx: 请求上下文。
//	url: 瓦片地址。
//
// Returns:
//
//	TileResult，连接错误与 429/5xx 会重试，403 不重试。
func (d *Downloader) Fetch(ctx context.Context, url string) TileResult {
	maxRetries := d.MaxRetries
	backoff := d.Backoff
	if backoff <= 0 {
		backoff = 500 * time.Millisecond
	}
	retryAfterCap := d.RetryAfterCap
	if retryAfterCap <= 0 {
		retryAfterCap = 30 * time.Second
	}
	var last TileResult
	waitedForRetry := false
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 && !waitedForRetry {
			if !sleepContext(ctx, backoffDuration(backoff, attempt)) {
				return Failure(contract.FailureCancelled, "任务已取消", url, nil)
			}
		}
		waitedForRetry = false
		if err := d.waitInterval(ctx); err != nil {
			return Failure(contract.FailureCancelled, "任务已取消", url, nil)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return Failure(contract.FailureInternal, err.Error(), url, nil)
		}
		for key, value := range d.Headers {
			request.Header.Set(key, value)
		}
		response, err := d.Client.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return Failure(contract.FailureCancelled, "任务已取消", url, nil)
			}
			kind := classifyError(err)
			last = Failure(kind, fmt.Sprintf("%T: %v", err, err), url, nil)
			if kind == contract.FailureNetwork || kind == contract.FailureTimeout || kind == contract.FailureTLS {
				continue
			}
			return last
		}
		status := response.StatusCode
		statusPtr := &status
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			if ctx.Err() != nil {
				return Failure(contract.FailureCancelled, "任务已取消", url, nil)
			}
			last = Failure(contract.FailureNetwork, readErr.Error(), url, statusPtr)
			continue
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return Failure(contract.FailureForbidden, fmt.Sprintf("HTTP %d", status), url, statusPtr)
		}
		if status == http.StatusTooManyRequests || status >= 500 {
			kind := contract.FailureRateLimited
			if status >= 500 {
				kind = contract.FailureServer
			}
			last = Failure(kind, fmt.Sprintf("HTTP %d", status), url, statusPtr)
			if attempt >= maxRetries {
				return last
			}
			if wait, ok := retryAfterDuration(response.Header.Get("Retry-After"), retryAfterCap); ok {
				if !sleepContext(ctx, wait) {
					return Failure(contract.FailureCancelled, "任务已取消", url, nil)
				}
				waitedForRetry = true
			}
			continue
		}
		if status != http.StatusOK {
			return Failure(contract.FailureHTTPError, fmt.Sprintf("HTTP %d", status), url, statusPtr)
		}
		if blocked := response.Header.Get("X-Blocked"); blocked != "" {
			return Failure(contract.FailureBlocked, "X-Blocked: "+blocked, url, statusPtr)
		}
		contentType := response.Header.Get("Content-Type")
		if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
			return Failure(contract.FailureInvalidContent, "Content-Type: "+contentType, url, statusPtr)
		}
		if len(body) <= 100 {
			return Failure(contract.FailureInvalidContent, fmt.Sprintf("内容长度 %d 字节", len(body)), url, statusPtr)
		}
		if !isImageMagic(body) {
			return Failure(contract.FailureInvalidContent, "文件头不是 PNG/JPEG/GIF", url, statusPtr)
		}
		return Success(body, url)
	}
	return last
}

// waitInterval 按最小请求间隔节流。
//
// Args:
//
//	ctx: 请求上下文。
//
// Returns:
//
//	取消错误或 nil。
func (d *Downloader) waitInterval(ctx context.Context) error {
	if d.MinInterval <= 0 {
		return nil
	}
	d.mu.Lock()
	elapsed := time.Since(d.lastCall)
	d.mu.Unlock()
	if !d.lastCall.IsZero() && elapsed < d.MinInterval {
		if !sleepContext(ctx, d.MinInterval-elapsed) {
			return ctx.Err()
		}
	}
	d.mu.Lock()
	d.lastCall = time.Now()
	d.mu.Unlock()
	return nil
}

// backoffDuration 返回指数退避时长。
//
// Args:
//
//	base: 基础退避。
//	attempt: 当前尝试序号，从 1 开始。
//
// Returns:
//
//	退避时长。
func backoffDuration(base time.Duration, attempt int) time.Duration {
	return base * time.Duration(1<<uint(attempt-1))
}

// retryAfterDuration 解析 Retry-After 响应头。
//
// Args:
//
//	value: 响应头值（秒）。
//	cap: 最大等待时长。
//
// Returns:
//
//	(等待时长, 是否解析成功)。
func retryAfterDuration(value string, cap time.Duration) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 0 {
		return 0, false
	}
	wait := time.Duration(seconds) * time.Second
	if wait > cap {
		wait = cap
	}
	return wait, true
}

// sleepContext 在上下文可用时等待指定时长。
//
// Args:
//
//	ctx: 请求上下文。
//	duration: 等待时长。
//
// Returns:
//
//	False 表示等待期间被取消。
func sleepContext(ctx context.Context, duration time.Duration) bool {
	if duration <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// isImageMagic 校验常见图片文件头。
//
// Args:
//
//	content: 响应字节。
//
// Returns:
//
//	True 表示 PNG、JPEG 或 GIF。
func isImageMagic(content []byte) bool {
	if len(content) >= 8 && content[0] == 0x89 && content[1] == 0x50 && content[2] == 0x4e && content[3] == 0x47 &&
		content[4] == 0x0d && content[5] == 0x0a && content[6] == 0x1a && content[7] == 0x0a {
		return true
	}
	if len(content) >= 3 && content[0] == 0xff && content[1] == 0xd8 && content[2] == 0xff {
		return true
	}
	if len(content) >= 6 && (string(content[:6]) == "GIF87a" || string(content[:6]) == "GIF89a") {
		return true
	}
	return false
}

// classifyError 把网络异常映射为失败分类。
//
// Args:
//
//	err: 请求异常。
//
// Returns:
//
//	失败分类。
func classifyError(err error) contract.FailureKind {
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return contract.FailureTLS
	}
	var recordErr tls.RecordHeaderError
	if errors.As(err, &recordErr) {
		return contract.FailureTLS
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return contract.FailureTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return contract.FailureTimeout
	}
	return contract.FailureNetwork
}
