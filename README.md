# TiffGetter-Web

TiffGetter 四项目重构中的方案 D：全栈 Web Demo。Go 后端复用
`TiffGetter-Go`（方案 B）的 `/api/v1` 路由与采集执行器，前端使用
React + Vite + TypeScript + Leaflet，覆盖当前桌面版的单点、批量、清理、
结果下载、失败详情、主题与设置持久化功能。

> 这是本机 Demo，**没有认证和鉴权**，默认只监听 `127.0.0.1:8080`。
> 不要把服务暴露到公网或不可信网络。

## 目录结构

```text
cmd/server/             Go HTTP 服务入口
internal/server/        Web 适配层：静态文件、CORS、预检、输出子目录、清理包装
python/sidecar.py       TiffGetter-Contract 的 sidecar 薄适配器
web/                    React + Vite + TypeScript + Leaflet 前端
web/dist/               前端构建产物（由 bun run build 生成，不提交）
README.md
LICENSE
.gitignore
```

Go 模块通过本地 `replace` 引用方案 B：

```text
require github.com/eryieryiya/tiffgetter-go v0.0.0
replace github.com/eryieryiya/tiffgetter-go => ../TiffGetter-Go
```

只导入 B 的根包 `github.com/eryieryiya/tiffgetter-go`，不复制
`sources`、`tiles`、`executor` 实现。

## 环境要求

- Go 1.25+。
- Bun 1.3+（安装前端依赖与构建）。
- Python 3.10+，sidecar 依赖 `requests`、`Pillow`、`numpy`、`psutil`、
  `pyshp`、`pyproj`；`rasterio` 可选，缺失时仅输出 PNG。
- 同级目录存在：
  - `../TiffGetter-Go`（Go 采集内核）。
  - `../TiffGetter-Contract`（Python 契约与 sidecar）。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TIFFGETTER_ADDR` | `127.0.0.1:8080` | HTTP 监听地址；默认只绑定回环地址 |
| `TIFFGETTER_OUTPUT_ROOT` | `./data/output` | 输出根目录，会解析为绝对路径 |
| `TIFFGETTER_PYTHON` | `python` | Python 解释器路径或命令 |
| `TIFFGETTER_CONTRACT_PATH` | `../TiffGetter-Contract` | TiffGetter-Contract 根目录 |
| `TIFFGETTER_WEB_DIST` | `web/dist` | 前端构建产物目录 |

示例：

```powershell
$env:TIFFGETTER_OUTPUT_ROOT = "D:\tiffgetter-data"
$env:TIFFGETTER_PYTHON = "C:\Python313\python.exe"
.\tiffgetter-web.exe
```

## 开发

终端 1（项目根目录）：

```powershell
go run ./cmd/server
```

终端 2：

```powershell
cd web
bun install
bun run dev
```

浏览器打开 `http://127.0.0.1:5173`。Vite 将 `/api` 代理到
`http://127.0.0.1:8080`；后端仅为 `http://127.0.0.1:5173` 与
`http://localhost:5173` 追加开发 CORS 头。

sidecar 脚本按后端工作目录查找 `python/sidecar.py`，因此请从项目根目录
启动后端。

## 构建与运行

```powershell
cd web
bun run build

cd ..
go build -o tiffgetter-web.exe ./cmd/server
.\tiffgetter-web.exe
```

浏览器打开 `http://127.0.0.1:8080`。Go 服务会从 `web/dist` 提供静态文件，
并对非 `/api` 的 SPA 路由回退到 `index.html`。

超过 `1000` 条事件时，SSE 可回放最近 `1000` 条；断线重连使用
`Last-Event-ID` 或 `?from=`。

## HTTP API

除以下 Web 适配端点外，其余端点直接复用 `TiffGetter-Go`：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/health` | 健康检查 |
| GET | `/api/v1/sources` | 数据源能力 |
| POST | `/api/v1/coordinates/preview` | CSV / ZIP Shapefile 预览（multipart `file`） |
| GET | `/api/v1/coordinates/template` | 坐标 CSV 模板 |
| POST | `/api/v1/jobs` | 创建任务；第二个任务返回 `409` |
| GET | `/api/v1/jobs/{id}` | 任务快照 |
| GET | `/api/v1/jobs/{id}/events` | SSE 事件流 |
| POST | `/api/v1/jobs/{id}/cancel` | 取消任务 |
| GET | `/api/v1/jobs/{id}/files/{asset}` | 下载任务资产 |
| GET | `/api/v1/cleanup/scan` | 扫描输出根内残留 |
| POST | `/api/v1/cleanup` | 删除输出根内指定残留 |

Web 适配层额外提供：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/preflight` | 输出目录可写、Python/rasterio、契约目录、代理变量 |
| POST | `/api/v1/jobs` | 将相对输出子目录解析到 `TIFFGETTER_OUTPUT_ROOT` 下 |
| GET | `/api/v1/cleanup/scan` | 额外扫描输出根下的 release 目录 |
| POST | `/api/v1/cleanup` | 校验路径位于输出根内，拒绝使用中的临时目录 |

错误响应与 B 一致：

```json
{"error": {"code": "invalid_request", "message": "..."}}
```

## 输出根与上传边界

- 任务请求中的 `output.root` 只能是相对子目录，例如 `historical`、
  `batch/tokyo`。绝对路径、盘符路径、`..` 越界都会被拒绝。
- 实际写入路径为 `TIFFGETTER_OUTPUT_ROOT/<子目录>`；留空时写入输出根本身。
- 资产下载只允许任务结果中列出的 PNG/TIFF/metadata，且必须位于任务输出根内。
- 坐标上传限制 20 MB；ZIP 解压限制条目数、总大小，并拒绝绝对路径、盘符路径
  与 `..` 条目。
- SHP 必须打包为 ZIP（包含 `.shp/.shx/.dbf`，可选 `.prj`）。
- 清理只允许删除输出根内的残留；扫描结果中 `active=true` 的临时目录不可删除。
- 单任务运行：任务运行中再次提交返回 `409`。

## 前端功能

- 数据源栏：显示名、版权、实验性标记、使用边界提示、zoom/并发上限联动。
- 单点：lat/lon 校验、粘贴坐标、Leaflet 地图选点（Esri 卫星/矢量、点击标记、
  确认）、zoom、buffer 50..5000、日期范围、去重、输出子目录、开始/取消。
- 批量：CSV 或 ZIP Shapefile 上传、前 100 行预览、总数、CSV 模板下载、
  zoom、buffer、日期、去重、输出子目录、并发 1..16、OSM 二次确认、失败坐标列表。
- 清理：扫描、大小/时间/使用中、全选/反选、仅清临时、按勾选执行、使用中锁定。
- 共享：结果表（日期/名称、状态、失败原因、路径与 PNG/GeoTIFF/metadata 下载）、
  退出码横幅 0/2/3/4/5/6、失败详情（原因、detail、失败瓦片数、分类、示例 URL、复制）、
  SSE 日志/进度/预计总数/自动滚动、状态栏。
- 主题：8 套主题对、明暗切换、localStorage 持久化。
- 设置：最近输入、数据源、输出子目录、并发、去重、清理选项持久化。
- 预检：rasterio 缺失时提示仅 PNG；代理变量提示；输出目录不可写提示；
  Python 或契约目录缺失提示。

## 测试

```powershell
go test ./...

cd web
bun run typecheck
bun run build
```

后端测试使用 `httptest` 与临时目录，不访问真实数据源。真实下载、ZIP SHP
预览与清理操作只在手动验收时执行。

## 已知边界

- 无认证、无多租户、无云部署；只在本机回环地址使用。
- 不实现 AOI、COG 或发布流水线。
- 未安装 `rasterio` 时 `tif` 为 `null`，任务仍输出 PNG 与 metadata。
- 未安装 `pyshp`/`pyproj` 时 ZIP Shapefile 预览会返回明确错误，CSV 仍可用。

## 许可

MIT，见 `LICENSE`。
