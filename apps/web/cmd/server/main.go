// Command server 启动 TiffGetter-Web 的 Go 后端与静态前端服务。
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tg "github.com/eryieryiya/tiffgetter-go"
	"github.com/eryieryiya/tiffgetter-web/internal/server"
)

// main 运行 HTTP 服务并在退出时释放执行器。
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run 创建执行器、任务管理器与 HTTP 服务，并在信号到达时优雅退出。
//
// Returns:
//
//	启动或运行错误。
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := envOrDefault("TIFFGETTER_ADDR", "127.0.0.1:8080")
	outputRoot := envOrDefault("TIFFGETTER_OUTPUT_ROOT", filepath.Join("data", "output"))
	pythonPath := envOrDefault("TIFFGETTER_PYTHON", "python")
	contractPath := envOrDefault("TIFFGETTER_CONTRACT_PATH", filepath.Join("..", "TiffGetter-Contract"))
	distDir := envOrDefault("TIFFGETTER_WEB_DIST", filepath.Join("web", "dist"))

	outputAbsolute, err := filepath.Abs(outputRoot)
	if err != nil {
		return fmt.Errorf("解析输出根目录失败: %w", err)
	}
	executor, err := tg.NewExecutor(tg.Config{
		PythonPath:     pythonPath,
		ContractPath:   contractPath,
		OutputRoot:     outputAbsolute,
		SidecarEnabled: true,
	})
	if err != nil {
		return fmt.Errorf("创建执行器失败: %w", err)
	}
	defer executor.Close()
	manager := tg.NewManager(executor)
	defer manager.Close()

	apiHandler := tg.NewAPI(manager, tg.APIConfig{OutputRoot: outputAbsolute})
	handler := server.New(server.Config{
		OutputRoot:   outputAbsolute,
		PythonPath:   pythonPath,
		ContractPath: contractPath,
		DistDir:      distDir,
	}, apiHandler)
	serverHTTP := &http.Server{Addr: addr, Handler: handler}

	go func() {
		<-ctx.Done()
		manager.Close()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = serverHTTP.Shutdown(shutdownContext)
	}()

	fmt.Fprintf(os.Stderr, "TiffGetter Web 监听 http://%s\n", addr)
	if err := serverHTTP.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("启动 HTTP 服务失败: %w", err)
	}
	return nil
}

// envOrDefault 读取环境变量，空值时返回默认值。
//
// Args:
//
//	key: 环境变量名。
//	fallback: 默认值。
//
// Returns:
//
//	环境变量值或默认值。
func envOrDefault(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
