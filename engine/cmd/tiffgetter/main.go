// Command tiffgetter 是 TiffGetter Go 采集执行器的命令行入口。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tg "github.com/eryieryiya/tiffgetter-go"
	"github.com/eryieryiya/tiffgetter-go/internal/contract"
	"github.com/eryieryiya/tiffgetter-go/internal/executor"
	"github.com/eryieryiya/tiffgetter-go/internal/geo"
	"github.com/eryieryiya/tiffgetter-go/internal/sources"
)

// main 解析命令行并以契约退出码结束进程。
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run 使用后台上下文分发 CLI 子命令。
//
// Args:
//
//	args: 不含程序名的参数。
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func run(args []string, stdout io.Writer, stderr io.Writer) int {
	return runContext(context.Background(), args, stdout, stderr)
}

// runContext 分发 CLI 子命令。
//
// Args:
//
//	ctx: 进程上下文，Ctrl+C 时取消。
//	args: 不含程序名的参数。
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func runContext(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return contract.ExitParamError
	}
	switch args[0] {
	case "sources":
		return runSources(stdout, stderr)
	case "fetch":
		return runFetchCommand(ctx, args[1:], stdout, stderr)
	case "parse-coords":
		return runParseCoords(args[1:], stdout, stderr)
	case "cleanup":
		return runCleanup(args[1:], stdout, stderr)
	case "serve":
		return runServe(ctx, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "未知命令: %s\n", args[0])
		printUsage(stderr)
		return contract.ExitParamError
	}
}

// printUsage 输出 CLI 用法。
//
// Args:
//
//	writer: 输出目标。
func printUsage(writer io.Writer) {
	fmt.Fprintln(writer, "用法:")
	fmt.Fprintln(writer, "  tiffgetter sources")
	fmt.Fprintln(writer, "  tiffgetter fetch --request request.json [--events] [--output-root DIR]")
	fmt.Fprintln(writer, "  tiffgetter parse-coords --file FILE")
	fmt.Fprintln(writer, "  tiffgetter cleanup --root DIR [--temp-only] [--path PATH ...]")
	fmt.Fprintln(writer, "  tiffgetter serve --addr 127.0.0.1:8080 --output-root DIR")
}

// runSources 输出全部数据源能力描述。
//
// Args:
//
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func runSources(stdout io.Writer, stderr io.Writer) int {
	data, err := json.MarshalIndent(sources.Registry(), "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "序列化数据源失败: %v\n", err)
		return contract.ExitParamError
	}
	fmt.Fprintln(stdout, string(data))
	return contract.ExitSuccess
}

// runFetchCommand 解析 fetch 参数并执行请求。
//
// Args:
//
//	ctx: 进程上下文，Ctrl+C 时取消。
//	args: fetch 之后的参数。
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func runFetchCommand(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	flags := flag.NewFlagSet("fetch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	requestPath := flags.String("request", "", "请求 JSON 文件路径")
	events := flags.Bool("events", false, "输出 JSON 行事件")
	outputRoot := flags.String("output-root", "", "输出根目录")
	if err := flags.Parse(args); err != nil {
		return contract.ExitParamError
	}
	if *requestPath == "" {
		fmt.Fprintln(stderr, "缺少 --request")
		return contract.ExitParamError
	}
	file, err := os.Open(*requestPath)
	if err != nil {
		fmt.Fprintf(stderr, "打开请求文件失败: %v\n", err)
		return contract.ExitParamError
	}
	defer file.Close()
	request, err := contract.DecodeRequest(file)
	if err != nil {
		fmt.Fprintf(stderr, "解析请求文件失败: %v\n", err)
		return contract.ExitParamError
	}
	if *outputRoot != "" {
		root := *outputRoot
		request.Output.Root = &root
	}
	client := startSidecar(stderr)
	if client != nil {
		defer client.Close()
	}
	return runFetch(ctx, request, *events, nil, client, stdout)
}

// runFetch 执行请求并输出事件与结果。
//
// Args:
//
//	ctx: 取消上下文；取消时输出 status=cancelled、exit_code=6 的结果。
//	request: 抓取请求。
//	events: 是否输出事件 JSON 行。
//	factory: 数据源工厂，nil 表示使用默认实现。
//	client: sidecar 客户端，可为 nil。
//	stdout: 标准输出。
//
// Returns:
//
//	退出码。
func runFetch(ctx context.Context, request *contract.FetchRequest, events bool, factory executor.SourceFactory, client *geo.Client, stdout io.Writer) int {
	var writeMu sync.Mutex
	var sink func(contract.Event)
	if events {
		sink = func(event contract.Event) {
			data, err := json.Marshal(event)
			if err != nil {
				return
			}
			writeMu.Lock()
			fmt.Fprintln(stdout, string(data))
			writeMu.Unlock()
		}
	}
	options := executor.Options{
		SourceFactory: factory,
		Geo:           client,
		EventSink:     sink,
	}
	ex := executor.New(options)
	result := ex.Run(ctx, request)
	data, err := json.Marshal(result)
	if err != nil {
		return contract.ExitParamError
	}
	writeMu.Lock()
	fmt.Fprintln(stdout, string(data))
	writeMu.Unlock()
	return result.ExitCode
}

// runServe 启动 HTTP API 服务并等待退出信号。
//
// Args:
//
//	ctx: 进程上下文，取消时优雅关闭服务。
//	args: serve 之后的参数。
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func runServe(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	addr := flags.String("addr", "127.0.0.1:8080", "HTTP 监听地址")
	outputRoot := flags.String("output-root", "", "输出根目录")
	if err := flags.Parse(args); err != nil {
		return contract.ExitParamError
	}
	if *outputRoot == "" {
		fmt.Fprintln(stderr, "缺少 --output-root")
		return contract.ExitParamError
	}
	ex, err := tg.NewExecutor(tg.Config{OutputRoot: *outputRoot, SidecarEnabled: true})
	if err != nil {
		fmt.Fprintf(stderr, "创建执行器失败: %v\n", err)
		return contract.ExitFailed
	}
	defer ex.Close()
	manager := tg.NewManager(ex)
	defer manager.Close()
	handler := tg.NewAPI(manager, tg.APIConfig{OutputRoot: *outputRoot})
	server := &http.Server{Addr: *addr, Handler: handler}
	go func() {
		<-ctx.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownContext)
	}()
	fmt.Fprintf(stderr, "TiffGetter API 监听 http://%s\n", *addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "启动 HTTP 服务失败: %v\n", err)
		return contract.ExitFailed
	}
	return contract.ExitSuccess
}

// startSidecar 启动 Python sidecar；失败时输出降级提示并返回 nil。
//
// Args:
//
//	stderr: 标准错误。
//
// Returns:
//
//	*geo.Client 或 nil。
func startSidecar(stderr io.Writer) *geo.Client {
	client, err := geo.Start(geo.Config{})
	if err != nil {
		fmt.Fprintf(stderr, "警告：Python sidecar 不可用（%v），本次 GeoTIFF/SHP/Google 功能不可用\n", err)
		return nil
	}
	return client
}

// runParseCoords 调用 sidecar 解析坐标文件。
//
// Args:
//
//	args: parse-coords 之后的参数。
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func runParseCoords(args []string, stdout io.Writer, stderr io.Writer) int {
	flags := flag.NewFlagSet("parse-coords", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("file", "", "CSV 或 SHP 文件路径")
	if err := flags.Parse(args); err != nil {
		return contract.ExitParamError
	}
	if *path == "" {
		fmt.Fprintln(stderr, "缺少 --file")
		return contract.ExitParamError
	}
	client, err := geo.Start(geo.Config{})
	if err != nil {
		fmt.Fprintf(stderr, "Python sidecar 不可用: %v\n", err)
		return contract.ExitParamError
	}
	defer client.Close()
	points, err := client.ParseCoordinates(context.Background(), *path)
	if err != nil {
		fmt.Fprintf(stderr, "解析坐标失败: %v\n", err)
		return contract.ExitParamError
	}
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(*path)), ".")
	preview := contract.CoordinatePreview{
		SchemaVersion: contract.SchemaVersion,
		Path:          *path,
		Format:        format,
		Total:         len(points),
		Points:        points,
	}
	data, err := json.Marshal(preview)
	if err != nil {
		fmt.Fprintf(stderr, "序列化坐标失败: %v\n", err)
		return contract.ExitParamError
	}
	fmt.Fprintln(stdout, string(data))
	return contract.ExitSuccess
}

// pathList 是可重复的 --path 参数。
type pathList []string

// String 返回参数文本。
//
// Returns:
//
//	以逗号连接的路径。
func (p *pathList) String() string {
	return strings.Join(*p, ",")
}

// Set 追加一个路径。
//
// Args:
//
//	value: 路径。
//
// Returns:
//
//	恒为 nil。
func (p *pathList) Set(value string) error {
	*p = append(*p, value)
	return nil
}

// runCleanup 扫描或删除残留路径。
//
// Args:
//
//	args: cleanup 之后的参数。
//	stdout: 标准输出。
//	stderr: 标准错误。
//
// Returns:
//
//	退出码。
func runCleanup(args []string, stdout io.Writer, stderr io.Writer) int {
	flags := flag.NewFlagSet("cleanup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", "", "扫描根目录")
	tempOnly := flags.Bool("temp-only", false, "仅清理临时瓦片目录")
	var paths pathList
	flags.Var(&paths, "path", "待删除路径，可重复")
	if err := flags.Parse(args); err != nil {
		return contract.ExitParamError
	}
	if *root == "" {
		fmt.Fprintln(stderr, "缺少 --root")
		return contract.ExitParamError
	}
	selected := []string(paths)
	if len(selected) == 0 {
		for _, residual := range executor.ScanResiduals(*root) {
			selected = append(selected, residual.Path)
		}
	}
	result := executor.Cleanup(selected, *tempOnly)
	data, err := json.Marshal(result)
	if err != nil {
		fmt.Fprintf(stderr, "序列化清理结果失败: %v\n", err)
		return contract.ExitParamError
	}
	fmt.Fprintln(stdout, string(data))
	return contract.ExitSuccess
}
