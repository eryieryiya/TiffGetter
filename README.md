# TiffGetter-Go

TiffGetter 四项目重构中的 Go 采集执行器（方案 B：Go 采集内核 + Python sidecar）。
本阶段只实现采集内核与 CLI，HTTP API/SSE 与 Web UI 由后续项目补上。

模块：`github.com/eryieryiya/tiffgetter-go`

## 目录结构

```text
cmd/tiffgetter/        CLI 入口
internal/contract/     契约类型、请求校验、失败分类、退出码
internal/sources/      wayback、esri、bing、osm、google 数据源
internal/tiles/        瓦片坐标、下载重试、拼接、裁剪、dHash、临时目录
internal/executor/     单点/批量编排、去重、输出、metadata、diagnostics、清理
internal/geo/          Python sidecar 客户端（stdin/stdout JSON 行）
python/sidecar.py      调用 TiffGetter-Contract 的薄适配器
contract/v1/           与 TiffGetter-Contract 一致的 JSON Schema 镜像
testdata/              离线 fixture 与 golden
```

## 构建

```powershell
go build ./...
go build -o tiffgetter.exe ./cmd/tiffgetter
```

Go 1.25+，默认 `GOTOOLCHAIN=auto`、`GOPROXY=https://goproxy.cn,direct`。

## CLI

```powershell
# 查看数据源能力
.\tiffgetter.exe sources

# 执行抓取；--events 输出 JSON 行事件，最后一行始终是 FetchResult
.\tiffgetter.exe fetch --request request.json --events

# 覆盖输出根目录
.\tiffgetter.exe fetch --request request.json --output-root D:\out

# 解析 CSV/SHP 坐标（依赖 sidecar）
.\tiffgetter.exe parse-coords --file points.csv

# 扫描并清理残留；--temp-only 仅清理 temp_tiles_* 目录
.\tiffgetter.exe cleanup --root . --temp-only
.\tiffgetter.exe cleanup --root . --path .\temp_tiles_wayback_2024-08-15_1234
```

`fetch` 无论是否启用 `--events` 都会在 stdout 输出一行 `FetchResult` JSON；启用
`--events` 时其前面是若干 `Event` JSON 行，类型包括 `log`、`progress`、
`date_result`、`coordinate_result`、`run_summary`。

退出码：

| 退出码 | 含义 |
| --- | --- |
| 0 | 全部成功 |
| 2 | 参数或请求非法 |
| 3 | 部分成功/部分失败 |
| 4 | 全部失败或无可用结果 |
| 5 | 全部失败且失败分类均为 `interface_changed` |
| 6 | 被取消 |

`serve` 子命令留待后续阶段实现，当前会返回退出码 2。

## Python sidecar

`python/sidecar.py` 会把契约项目加入 `sys.path` 并运行
`tiffgetter.sidecar.serve`，协议为 stdin/stdout 上的 JSON 行。

可用环境变量：

- `TIFFGETTER_PYTHON`：Python 解释器路径，默认 `python`。
- `TIFFGETTER_CONTRACT_PATH`：TiffGetter-Contract 根目录，默认
  `D:\CodePool\TiffGetter-Contract`。

Go 客户端启动时会先调用 `health`，校验 `status=ok` 且 `schema_version=1.0`；
失败会返回明确错误。Sidecar 不可用时：

- `parse-coords` 返回退出码 2 并输出错误；
- `fetch` 的原生数据源仍可输出 PNG，但 `tif` 为 `null`，并输出降级提示；
- `google` 数据源返回 `interface_changed` 失败，不会静默返回空结果。

Sidecar 方法：`health`、`parse_coordinates`、`write_geotiff`、
`google.releases`、`google.download_release`。大对象一律通过临时文件路径传递，
不使用 base64。

## 测试

全部测试离线运行（httptest 或进程内 sidecar mock）。

```powershell
go test ./...
go vet ./...
gofmt -l .
```

竞态检测需要 CGO。Windows 本机若无 C 编译器，可在 WSL 中执行：

```powershell
wsl -d Ubuntu -- bash -lc "cd /mnt/d/CodePool/TiffGetter-Go && CGO_ENABLED=1 go test -race ./..."
```

## 与项目 A（Python）的一致性

- 瓦片坐标、buffer 半径、裁剪像素框、WGS84 边界反推公式一致。
- dHash 参数一致：`dHash 16`、整图阈值 `6`、中心瓦片预筛阈值 `4`；同源隔离，
  按日期升序处理并保留最早版本，`dedup=false` 全部保留。
- `metadata.json` 字段一致，并新增 `schema_version`、`diagnostics`、
  `metadata_source`、`metadata_fetched_at`。
- `created_at` 使用本地时间 `YYYY-MM-DDTHH:MM:SS±HH:MM`。

允许差异：

- PNG 编码字节不同（Go 标准库编码器 vs Pillow）。
- dHash 重采样实现不同（Go 区域平均 vs Pillow LANCZOS），只保证阈值语义一致。
- Go 版本对纯色图做整数灰度量化，保证相同尺寸/不同尺寸下哈希稳定。

## 本阶段未实现

- `serve` 子命令、HTTP API、SSE。
- Task 2.7/2.8：进程启动时自动扫描清理残留临时目录、取消/信号处理与
  sidecar 子进程生命周期治理。
