# MaLiang · 截图转代码

MaLiang 可以把界面截图转成可编辑的前端代码。上传一张截图，选好目标技术栈，就能在浏览器里对比生成结果，继续用文字修改，最后把代码和资源下载为 ZIP。

项目基于 [abi/screenshot-to-code](https://github.com/abi/screenshot-to-code)，这一版提供简体中文界面和可在本机运行的 Go 后端。模型推理由你配置的服务商完成，使用真实模型时，相关截图与提示词会发送给该服务商，并可能产生费用。

## 第一次运行

准备 Go 1.26 或更高版本、Node.js 22 和 pnpm 10.32.1。以下命令从仓库根目录开始。

**1. 配置模型。** 复制示例文件并填写一个有额度的模型密钥。如果已有配置，请保留原文件。只浏览界面可以跳过这一步。

```sh
cp -n .env.example backend/.env
```

| 配置项 | 用途 |
| --- | --- |
| `OPENAI_API_KEY`、`ANTHROPIC_API_KEY`、`GEMINI_API_KEY` | 生成代码，至少填写一项，也可在页面设置里填写 |
| `GEMINI_API_KEY` | 视频输入与从截图中提取素材 |
| `REPLICATE_API_KEY` | 可选的图像生成与编辑，在服务端配置 |
| `OPENAI_BASE_URL` | 可选的 OpenAI 兼容服务地址，需使用该服务对应的密钥 |

**2. 启动后端。** 修改服务端密钥后需要重启。

```sh
cd backend
go mod download
go run ./cmd/dev --host 127.0.0.1 --port 7001
```

**3. 打开另一个终端**，从仓库根目录启动前端。

```sh
cd frontend
pnpm install --frozen-lockfile
pnpm dev --host 127.0.0.1 --port 5173 --strictPort
```

打开 [本机应用](http://127.0.0.1:5173/)，上传界面截图并选择输出格式。无需调用模型也可以访问[服务能力接口](http://127.0.0.1:5173/api/capabilities)检查前后端是否连通。`screenshot_preview` 表示后端能否使用浏览器生成预览。

## 输入与输出

- **输入**支持截图、文字描述、已有代码和录屏。试用时可先选只有一个按钮或表单的截图，方便核对布局。
- **输出**支持 HTML + CSS、HTML + Tailwind、React + Tailwind 和 Bootstrap。Vue + Tailwind、Ionic + Tailwind 在界面中标为测试版。
- **修改与导出**可以在候选方案之间切换，选中一个版本继续修改，然后下载项目 ZIP。
- **可选依赖**包括用于截图预览的 Chrome 或 Chromium，以及用于解码 HEIF 图片的 `heif-dec` 或 `heif-convert`。

## 使用 Docker Compose

在仓库根目录准备 `.env`，填写与本地运行相同的模型密钥，再启动容器。前端仍使用 5173 端口。Compose 默认会发布前后端端口，请在受信任的本机或网络运行。在公网部署前应配置访问控制。

```sh
cp -n .env.example .env
docker compose up -d --build
# 查看运行日志
docker compose logs -f
# 停止并移除容器
docker compose down
```

需要保留设计系统、历史记录或上传素材时，请先为相应目录配置持久化卷，详见[后端数据目录说明](backend/README.md#data)。

## 项目结构与验证

| 路径 | 内容 |
| --- | --- |
| [frontend](frontend/) | React、TypeScript 和 Vite 前端 |
| [backend](backend/) | Go HTTP / WebSocket 服务、模型接入、存储与评测命令 |
| [backend/testdata/parity](backend/testdata/parity/) | 用于验证迁移行为的测试样本 |
| [TESTING.md](TESTING.md) | 单元测试、竞态检测和浏览器端到端测试 |
| [Evaluation.md](Evaluation.md) | 模型输出对比和评测工具 |

```sh
(cd backend && go build ./... && go vet ./... && go test ./...)
(cd frontend && pnpm test --runInBand && pnpm build)
```

遇到连接错误时，先检查服务能力接口。如果改了后端端口，启动前端时将 `PROXY_CODEGEN_BACKEND` 设为对应地址，例如 `http://127.0.0.1:7002`。如果界面能打开但无法生成，检查模型密钥、服务地址和账户额度。请勿把真实密钥写入 README、截图或 Git 提交。

## 许可证

项目沿用 [MIT License](LICENSE)，保留原作者 Abi Raja 的版权声明。容器使用的 Moby seccomp 配置另附 [Apache License 2.0](backend/docker/LICENSE.moby-profiles)。
