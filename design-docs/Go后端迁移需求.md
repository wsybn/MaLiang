# 自托管后端从 Python 完整迁移到 Go

## Goal

- 用 Go 接替当前自托管后端的服务、工具和评测命令。用户可以用现有 React 前端生成、修改和导出页面，继续访问以往的素材与评测结果。自托管后端可以在未安装 Python、Poetry 和 Uvicorn 的环境中构建、启动和运行。

## Requirements

1. **兼容前端和其他调用方。** 覆盖当前注册的 34 个 HTTP 方法与路径组合、WebSocket `/generate-code` 和静态素材路径 `/local-assets`。保持请求字段和默认值、响应字段、状态码、前端使用的错误信息、内容类型、下载响应头及跨域行为。接口清单见下表。
2. **生成和继续编辑。** 接受截图、文字、录屏及现有六种输出技术栈。保持多模态提示词的文本、消息角色、素材顺序、设计规范和选中元素指令。保留历史消息、当前代码快照、候选页面引用的处理规则，包括旧客户端省略字段时的默认值。
3. **模型和运行过程。** 保留 OpenAI、Anthropic、Gemini 和当前工作区的 DeepSeek 兼容接入。按输入模式、创建或修改、可用密钥、Base URL 选择和排列模型。实现各提供商的请求转换、流式响应、工具结果回传、用量记录、定价及预算终止规则。每个候选独立维护代码、工具事件和完成状态。
4. **九种 Agent 工具及配套服务。** 覆盖创建和编辑文件、读取候选代码、生成和编辑图片、去背景、提取素材、保存上传素材、截图预览。保留各工具的名称、参数和是否可用的判断，处理单项或批量结果及错误。网址截图沿用 ScreenshotOne 的请求约定，生成页面的桌面和移动预览使用本地 Chromium；保留已有图片服务的调用行为。
5. **数据与评测。** 延续设计规范、上传及提取的素材、运行索引、模型用量与成本、事件日志、提示词报告、评测集、评测会话及已有输出文件的读写方式。保留评测比较、差量运行、流式进度、清理，以及批量生成评测、Replicate 生图评测、素材提取基准三个命令行入口的能力。
6. **构建和交付。** 本地、Docker Compose、仓库测试及已有开发启动入口均能使用 Go 后端。保留已有端口、环境配置、目录覆盖、启动器寻找可用端口的行为，以及浏览器对后端的直接连接和 Vite 代理访问。交付后自托管服务及上述命令独立运行。

下表按 Python 注册的 HTTP 路由分组。方法、子路径和参数以对应源码为准。

| HTTP 路由组 | 方法与路径组合数 | 核对入口 |
|---|---:|---|
| 首页、能力查询、网址截图、项目导出 | 4 | [首页](../backend/routes/home.py)、[能力](../backend/routes/capabilities.py)、[截图](../backend/routes/screenshot.py)、[导出](../backend/routes/export.py) |
| 设计规范的查询、新建、修改、删除 | 4 | [design_systems.py](../backend/routes/design_systems.py) |
| 评测输入、执行、进度、结果、比较和输出目录 | 8 | [evals.py](../backend/routes/evals.py) |
| 评测集和会话，包括矩阵、排序和备注 | 10 | [eval_sets.py](../backend/routes/eval_sets.py) |
| Agent 运行记录、产物、素材和清理 | 5 | [agent_runs.py](../backend/routes/agent_runs.py) |
| 提示词报告列表、内容和清理 | 3 | [prompt_reports.py](../backend/routes/prompt_reports.py) |

## Constraints

- **参考版本。** 以 2026-11-26 工作区的 Python 源码、测试及配套前端为基准，包含未提交的 DeepSeek 适配和中文界面。仓库 HEAD 为 `f2e5bbd`。当时 `git diff --no-ext-diff --no-color HEAD -- backend` 的 SHA-256 为 `a244bfc350f5982190d9be0ab70b1f746a9476d672f4d3c6c1abe49099b1631c`。如源码行为和现有测试相互矛盾，记录具体输入及差异，待确认后再决定目标行为。
- **等价口径。** 对相同输入和固定的上游模型、图像或截图服务响应，比较两端的模型请求、事件、错误、最终代码、资源内容及持久化结果。并发候选之间可交错到达；同一候选内有因果关系的事件须保持顺序。时间、耗时、随机 ID 比较格式与引用关系。ZIP 比较解压内容及有效引用。真实模型生成的文案和页面可能随调用变化。
- **运行边界。** 后端生产逻辑由 Go 执行。Chromium 和图像解码所需的系统依赖可以继续使用。范围限当前自托管仓库，前端现有业务协议和中文界面作为兼容目标；独立托管 SaaS 仓库另有实现。
- **旧数据与配置。** 在现有目录配置下直接读取原数据。涉及修改、清理、数据库升级的验证使用历史数据副本。仓库已有未提交工作属于迁移基线。

## Edge Cases

- 缺少模型密钥、可用密钥组合不同、录屏缺少 Gemini、DeepSeek 官方地址和自定义网关匹配或仅路径不同，以及输入为空、类型错误、可选字段省略。
- 继续编辑时同时提供历史和快照、仅有快照、两者均无；旧客户端没有生图或素材提取开关。保留 Python 对历史的优先级及各分支的错误或默认值。
- 候选并发、一个候选失败、全部失败、空输出、工具失败、流中断、用户取消、已关闭连接再次发送；调试模式控制候选模型信息。客户端取消码为 4333，应用错误关闭码为 4332。
- 需要继续调用工具时刚好达到或超过预算、最后一轮超预算但已完成、模型价格未知。按当前每候选 3 美元阈值及 Python 的判断时点处理。
- Chromium 可用或缺失、图像方向标记、HEIF 输入、损坏或超限素材、批量素材部分缺失、反向代理下的素材 URL、导出时远程资源取回失败。
- 空数据目录、旧版 SQLite 结构、已有日志与素材、重启后读取、重复清理、批量评测跳过已有结果。清理报告和清理运行记录分别覆盖各自的数据范围。

## Acceptance Criteria

- **AC1　独立运行。** 在未安装 Python、Poetry 和 Uvicorn 的环境中，本地与 Docker Compose 都能构建并启动 Go 后端。访问后端首页和能力接口，再用现有前端完成一次固定上游响应的生成。验证默认端口 7001、配置端口及启动器的占用回退。自托管安装、启动、测试和评测入口均指向可用的 Go 实现。
- **AC2　接口协议。** 按上表逐个对照 34 个 HTTP 方法与路径组合的成功及适用的错误场景，对照状态码、内容类型、关键响应头和响应结构。另验证已有素材 URL 可读取、缺失素材的响应和跨域访问。
- **AC3　输入与提示词。** 对照三种输入模式、六种技术栈、设计规范、选中元素指令、历史编辑及快照编辑。固定样例生成相同的模型消息文本、角色和多模态内容顺序；缺失上下文、无效配置和旧客户端默认值符合 Python 行为。
- **AC4　模型、用量与预算。** 对照全部密钥组合、创建和修改、录屏、DeepSeek 官方与自定义地址，候选模型及顺序一致。对各提供商回放固定流，核对实际发出的请求、工具结果、Token 归类和成本。以需要继续的 3 美元、超过 3 美元、已完成的最后一轮及未知价格覆盖预算边界。
- **AC5　实时生成。** 图片或文字首次生成 4 个候选，修改和录屏各 2 个。用成功、部分失败、全部失败、调试开关、用户取消及断连样例，对照事件名、字段、关闭码和现有前端的最终显示。候选索引与工具事件 ID 配对正确；一个候选失败时，其余成功候选的最终代码仍可用。
- **AC6　工具、截图与导出。** 对九种工具逐项核对可用条件、成功结果及适用的失败和批量场景。以固定素材验证裁剪范围、方向、HEIF 解码、保存及公开 URL。用固定网页检查网址截图与桌面、移动预览；另在启动时无法运行 Chromium 的环境中，核对能力接口与模型可调用的工具列表。ZIP 解压后的入口、素材文件及引用与 Python 结果一致。
- **AC7　历史数据续用。** 在 Python 产生的数据副本上启动 Go，读取设计规范、运行记录、报告、素材、评测会话及输出。新建或修改一条记录并重启后，新旧数据均可查询，旧页面素材仍可打开。对照旧结构升级、清理及索引一致性。
- **AC8　评测与命令。** 以相同输入和固定上游结果运行批量生成、图片生成评测和素材提取基准，对照输出文件、报告、计数与错误。通过原评测页面核对会话、矩阵、排序、备注、输入比较及差量跳过。按行解析 `/run_evals_stream` 的 NDJSON，事件次序和完成计数符合基准。素材提取基准维持原有 `--live` 开关行为。
- **AC9　回归与端到端。** 原 Python 测试覆盖的每项有效行为可追溯到对应 Go 测试或跨实现对照样例。Go 构建及测试通过，现有前端能完成“截图生成 → 修改候选 → 导出 ZIP”。分别记录固定回放与真实第三方服务经实测的范围；某项无法执行时标明缺口。

**Spec 确认状态**　2026-11-26 用户回复“spec”进入需求阶段，随后回复“plan”，确认以以上 AC1–AC9 进入计划阶段。

## Plan

沿用一个 `backend/`、一个 Go module 和现有前端连接地址。下文列举计划新增或修改的主要文件，路径相对于仓库根目录。各 Task 的“完成后如何验证”是待执行的方法；正式验收在用户确认进入 Verify 后进行。

### Task 1　保存 Python 参考版本和对照样例

- 修改哪个文件：在本文件记录原用例与 Go 用例对应关系；在 `backend/testdata/parity/` 保存路由清单、固定请求与预期结果、模型流片段、合成素材及旧数据样本。参考来源为 `backend/tests/test_*.py`、`backend/codegen/test_utils.py`、各路由及当前前端协议。
- 修改什么逻辑：在改动原实现前，按本稿的提交号及差异摘要核对版本。在仓库外的本地工作区保存可恢复的源码与测试副本，包含未提交的 DeepSeek 代码和测试；归档仅收录源码、配置模板、锁文件及测试。用旧实现、合成输入和受控上游生成预期值。为并发事件定义按候选和事件关联核对的方法，为 ZIP 定义解包核对的方法。将原用例对应到具体 Go 测试或跨实现样例。
- 为什么需要修改：AC2–AC9 均以此版本为准。只按 Git 提交重建会丢失工作区的 DeepSeek 行为。仓库有 40 个 `test_*.py` 文件，其中 `backend/codegen/test_utils.py` 在默认 pytest 收集目录之外。
- 是否依赖其他 Task：无。
- 完成后如何验证：核对参考副本和原工作区受控文件的摘要；在隔离数据目录用原实现复取样例，对照 34 个 HTTP 组合、1 个 WebSocket 和静态挂载，检查 40 个测试文件中每项有效行为的去向。Python 参考测试从 Poetry 环境运行，显式包含 `codegen/test_utils.py`。

### Task 2　建立 Go 服务和配置入口

- 修改哪个文件：新增 `backend/go.mod`、`backend/go.sum`、`backend/cmd/server/main.go`、`backend/internal/config/config.go`、`backend/internal/httpapi/server.go`，参考 `main.py`、`start.py`、`config.py` 和首页路由。
- 修改什么逻辑：用标准库 `net/http` 注册实际处理器，先接入首页和跨域处理，后续 Task 各自接上对应路由。保留 .env 和环境变量读取顺序、请求内配置优先级、调试开关、数据目录、固定端口和开发启动器的端口回退。支持本地启动及 Compose 的监听地址。实施时落实可用 Go 工具链并锁定依赖版本。
- 为什么需要修改：AC1、AC2。前端直连、开发代理及 Compose 都依赖稳定的地址、响应类型和配置语义。
- 是否依赖其他 Task：Task 1。
- 完成后如何验证：从 `backend/` 构建服务，核对 7001、自定义端口、开发回退、固定端口占用及候选端口耗尽。对照首页响应、预检请求和配置优先级；测试使用临时目录和虚拟密钥。

### Task 3　移植输入、提示词、模型与成本

- 修改哪个文件：新增 `backend/internal/generation/request.go`、`prompt.go`、`models.go`，`backend/internal/providers/{openai,anthropic,gemini}.go` 和 `backend/internal/costs/pricing.go` 及对应测试。参考 `prompts/`、`llm.py`、`routes/model_choice_sets.py`、`agent/providers/`、`costs/`。
- 修改什么逻辑：逐项移植三种输入、六种技术栈和两条编辑分支，保留提示词正文、角色与素材顺序。迁移模型枚举、选择顺序、推理配置、提供商请求与流解析、工具结果和 Token 定价。三个提供商各使用其 Go 客户端；DeepSeek 沿用项目已有的 OpenAI Responses 兼容路径及网关判定。用可注入的 HTTP 传输回放上游响应。
- 为什么需要修改：AC3、AC4。即使最终 HTML 相似，提示词、提供商参数、工具结果或计费项改变也会改变后续编辑和模型行为。
- 是否依赖其他 Task：Task 1、2。
- 完成后如何验证：将 Python 和 Go 针对同一样例发出的上游请求逐字段对照，覆盖模型密钥组合、历史优先、快照回退、DeepSeek 网关匹配及近似地址、多图和录屏。回放三种提供商的工具流、增量文本与用量信息，对照模型顺序及成本。

### Task 4　移植工具、图像、截图和导出

- 修改哪个文件：新增 `backend/internal/agent/tools.go`、`backend/internal/assets/{store,extract,images}.go`、`backend/internal/preview/chromium.go`、`backend/internal/httpapi/{capabilities,screenshot,export}.go` 及对应测试。参考 `agent/tools/`、`uploaded_assets/`、`asset_extraction.py`、`image_generation/`、`preview_screenshot/`、`babel_cdn.py`、`codegen/utils.py` 与导出路由。
- 修改什么逻辑：迁移九种工具及其对模型公开的名称、描述、参数、启用条件、结果摘要和多模态附件。复用原文件状态、素材 ID 和 URL 规则，保留 Replicate 调用、Gemini 定位、裁剪和上传素材转存。Go 通过 chromedp 驱动本地 Chromium，通过 libheif 的原生解码工具处理 HEIF，保留方向校正；网址截图沿用 ScreenshotOne。导出使用 HTML 解析和 ZIP 打包，保留原有 URL 筛选、重定向、数量与大小限制、资源重写和部分失败行为。[chromedp](https://github.com/chromedp/chromedp) · [libheif 解码工具](https://github.com/strukturag/libheif#example-programs)
- 为什么需要修改：AC2、AC5、AC6。工具的中间结果会回到模型；素材 URL 还会进入预览、旧页面和下载包。
- 是否依赖其他 Task：Task 1–3。
- 完成后如何验证：逐工具核对成功、出错、批量部分失败和禁用时的结果。用合成素材对照裁剪、EXIF、HEIF、顺序及保存 URL，通过反向代理核对素材 URL 所用的主机和协议。检查 Chromium 可用与不可用时的能力、真实桌面与移动 PNG。验证这 3 个 HTTP 组合和静态素材，解压 ZIP 核对入口与资源。

### Task 5　兼容历史数据和运行记录

- 修改哪个文件：新增 `backend/internal/storage/{index,runs,reports,design_systems}.go` 及 `backend/internal/httpapi/{design_systems,agent_runs,prompt_reports}.go` 和对应测试。参考 `fs_logging/`、设计规范/运行记录/报告路由、`evals/sessions.py` 中共用的 SQLite 结构。
- 修改什么逻辑：用 `database/sql` 和 SQLite 驱动打开原索引，沿用表、索引、旧结构升级、超时和事务语义。保持设计规范 JSON、事件 JSONL、运行输出 HTML、素材快照和报告结构，迁移日志开关、用量汇总和两类清理。移植 4 个设计规范、5 个运行记录及 3 个报告接口。评测会话操作在 Task 7 复用同一索引。[SQLite 驱动文档](https://pkg.go.dev/modernc.org/sqlite)
- 为什么需要修改：AC2、AC4、AC7。旧记录同时引用数据库行和磁盘文件，两者都需要兼容。
- 是否依赖其他 Task：Task 1–4。
- 完成后如何验证：在 Python 生成的当前和旧版数据副本上分别创建、查询、修改、清理、重启；检查 12 个 HTTP 组合、索引和文件是否一致。覆盖重复结束、并发写入、日志开关关闭及缺失数据。用户的实际数据目录不参与写入测试。

### Task 6　接通 Agent 循环和生成 WebSocket

- 修改哪个文件：新增 `backend/internal/agent/engine.go`、`backend/internal/generation/run.go`、`backend/internal/httpapi/generate.go` 及对应测试。在服务入口注册 `/generate-code`，以 `routes/generate_code.py`、`agent/engine.py` 和 `frontend/src/generateCode.ts` 对照。
- 修改什么逻辑：每个候选独立运行模型会话、文件状态、工具循环和预算判断，所有候选共享连接的串行写入器。复用前三项业务模块处理模型增量、工具事件、候选数和调试信息；绑定事件 ID，按原实现区分候选错误、全局错误、断连及正常结束。预算判定保留“仍需调用工具且已知累计成本超过 3 美元”的时点。WebSocket 使用成熟的 Go 实现。[Gorilla WebSocket](https://github.com/gorilla/websocket)
- 为什么需要修改：AC4、AC5。候选可以交错输出，但一次连接的多个写入、错误和关闭必须与前端约定一致。
- 是否依赖其他 Task：Task 2–5。
- 完成后如何验证：用真实 WebSocket 连接回放固定模型流。核对创建 4 个候选、修改或录屏 2 个、单个/全部失败、空输出、取消、断连、调试与关闭码。分别比较每个候选内部的顺序和工具配对；以恰好 3 美元、超额、最后一轮已完成、未知价格覆盖预算边界，并用 `go test -race` 检查并发路径。

### Task 7　迁移评测路由和三个命令

- 修改哪个文件：新增 `backend/internal/evals/{runner,sets,sessions,benchmark}.go`、`backend/internal/httpapi/{evals,eval_sets}.go`、`backend/cmd/{run-evals,image-evals,asset-benchmark}/main.go` 及对应测试。参考两组评测路由、`evals/`、`run_evals.py` 和 `run_image_generation_evals.py`。
- 修改什么逻辑：HTTP 和命令行共享同一个生成器、存储及素材处理实现。迁移图片和文本评测集、会话矩阵、排序与备注、输入比较、差量跳过、重试策略、运行文件和 NDJSON 进度。保留三个命令原有参数、默认值、输出和错误，素材提取基准继续要求 `--live` 才进入真实请求路径。
- 为什么需要修改：AC2、AC7、AC8。18 个评测 HTTP 组合和三个命令行入口都是当前自托管后端的独立调用方。
- 是否依赖其他 Task：Task 3–6。
- 完成后如何验证：用固定上游及隔离目录比较 18 个 HTTP 组合、三个命令的参数和产物、样例矩阵、输入差异及重复运行的跳过数。让客户端边运行边逐行读 `/run_evals_stream`，确认进度实际逐条到达。外部服务回放和真实调用的证据分别记录。

### Task 8　切换开发与交付入口，完成回归覆盖

- 修改哪个文件：修改 `backend/Dockerfile`、`docker-compose.yml`、根 `package.json`、`scripts/cursor-cloud-install.sh`、`.zed/tasks.json`、`.claude/launch.json`，更新 `README.md`、`backend/README.md`、`TESTING.md`、`Evaluation.md`、项目 `AGENTS.md` 的自托管命令。新增 `frontend/src/tests/go-backend.test.ts` 及必要的测试启动入口。在 `backend/` 逐文件退役已由 Go 接替的 Python 服务源码、测试和 Poetry/Pyright/pytest 配置。
- 修改什么逻辑：将本地、编辑器、仓库测试和容器入口指向 Go；保留原入口区分的严格端口、开发回退及开发时自动重载。后端镜像包含 Chromium 与 HEIF 解码依赖，支持从无 Python 环境构建和运行。只切换共享安装脚本中的自托管分支。原 QA 的模拟保留，补一条浏览器到 Go 的集成测试：只固定外部模型响应，生成 WebSocket 与 ZIP 请求经过真实 Go 服务。在可恢复参考副本、Go 替代项及测试映射齐备后，逐文件移除旧实现。保留现有 `.env`、用户数据、前端修改和基线副本，供 Verify/Review 对照。
- 为什么需要修改：AC1、AC9。已有前端 QA 会模拟生成 WebSocket 和导出响应；仅通过该套件无法证明部署入口、真实连接和 ZIP 产物可用。
- 是否依赖其他 Task：Task 1–7。
- 完成后如何验证：在 Verify 阶段从 `backend/` 执行 Go 类型/构建检查、`go vet ./...`、`go test ./...` 和竞态测试；运行前端现有检查及回归，再对实际服务验证“上传截图 → 修改候选 → 下载并解压 ZIP”。分别验证本地直连、Vite 代理和干净的 Compose 构建。用旧数据副本复核读写，并检查运行及三个命令均无需 Python。检查既有前端/README 改动的差异归属，汇总 AC1–AC9 的证据和未验证项。

**实施与验证条件**　本次只读环境检查中，当前终端的 PATH 未找到 `go` 和 `docker`。实施需要可用的 Go 工具链，Compose 实测另需可用的 Docker 引擎。本阶段未安装工具、编写代码、运行测试或切换服务。

**Plan 确认状态**　2026-11-26 用户回复“下一阶段”，确认按 Task 1–8 进入 Implement。

## Implement 记录

### Task 1　Python 参考版本与 HTML 提取行为

- 已将 143 个受版本管理的后端文件按当前工作区内容归档，包含未提交的 DeepSeek 适配；解包后逐文件比对字节一致。[Python 参考版本](../../STC-Go迁移-Python基线/python-backend-f2e5bbd-a244bfc3.zip)
- 从解包的参考版本读取实际注册项，记录了 34 个 HTTP 方法和路径组合、生成 WebSocket、静态挂载。测试样例保存了 HTML 提取函数的 7 组输入、Python 实际输出及旧测试预期。[路由清单](../backend/testdata/parity/routes.json) · [HTML 样例](../backend/testdata/parity/html-extraction.json)
- 以项目 Poetry 环境在隔离目录运行 `python -m pytest -o addopts= -q --tb=short tests codegen/test_utils.py`。共 303 项，301 项通过，2 项失败，均来自默认收集目录之外的 `codegen/test_utils.py`。[Python 基线运行记录](../../STC-Go迁移-Python基线/python-baseline.log)

| 原测试 | 当前 Python 输出 | 原测试预期 |
|---|---|---|
| `test_doctype_text` | 保留输入文档开头的 `<!DOCTYPE html>` | 去掉文档声明 |
| `test_markdown_tags` | 把该用例中用 Markdown 围栏包裹的 HTML 片段提取为 `<head></head>` | 原样保留围栏和片段 |

这两个分支会影响创建文件和从模型最终文本提取页面代码。2026-11-26 用户确认两项均以当前 Python 实际输出作为 Go 验收预期。原断言保留在对照样例中，便于追溯。Implement 继续，Verify 待单独确认。

### 已确认的模型网关调整

2026-11-26 用户确认细化 Task 2–3 与 AC4。服务端密钥只随请求发往服务端选定的模型地址（缺省为官方地址）或显式配置的可信网关。前端仍可同时提供自定义地址和自己的密钥。地址匹配包含主机、端口和路径；测试使用虚拟密钥。这个例外优先于对 Python 版配置回退行为的通用等价要求。

### 已确认的运行快照素材范围

2026-11-26 用户重新选择后，Task 4–5 与 AC7 的运行快照素材来源为本地素材目录、公网图片及服务端明确配置的可信内网图床。本地文件按素材目录约束解析。服务端通过 `SNAPSHOT_TRUSTED_IMAGE_ORIGINS` 设置逗号分隔的完整来源，匹配协议、主机和端口。缺省只允许本地素材与公网图片，远程图片逐次检查解析地址与重定向目标。抓取失败沿用已有清单和页面的部分成功行为。此配置仅用于运行快照，模型网关密钥仍遵循前一项规则。

### Task 7　已确认的批量评测命令参数

在解包的 Python 基线中准备空的评测输入目录并执行 `python run_evals.py`，进程以状态码 1 退出，报错 `ValueError: No stack was provided`。入口直接调用无参数的 `run_image_evals()`，没有参数解析；文档所说的 `STACK` 和 `MODEL` 变量也未在该脚本中定义。HTTP 调用方会传入模型和技术栈。

2026-11-26 用户回复“同意增加”，确认 Task 7 与 AC8 增加 `--stack` 和 `--model`。显式指定两项后运行批量评测；无参数时报 `No stack was provided`，只指定技术栈时报 `No model was provided`。不设置默认付费模型。Verify 待单独确认。

2026-11-26 用户确认历史评测可以存放在默认结果目录之外。Task 7 的结果列表、单目录查看与多目录比较共用服务端允许的目录：`EVALS_DIR/results` 及 `EVALS_EXTRA_RESULTS_DIRS` 明确列出的历史目录。额外目录只读；新评测始终写入默认结果目录。路径列表使用操作系统的分隔符（macOS/Linux 为冒号，Windows 为分号）。

### Task 8　已确认的前端容器构建调整

Compose 从 `./frontend` 构建前端镜像。`frontend/Dockerfile` 第 7 行要求复制 `yarn.lock`，但构建目录中没有该文件。仓库提供的是 `frontend/pnpm-lock.yaml`，前端包声明使用 `pnpm@10.32.1`。这是源码核对结果，尚未执行 Compose 验证。

建议在 Task 8 的文件清单中增加 `frontend/Dockerfile`，让镜像使用项目指定的 pnpm 版本，以 `--frozen-lockfile` 安装依赖并用 pnpm 启动 Vite。该项用于 AC1 的整套 Compose 启动及 AC9 的浏览器联调。2026-11-26 用户回复“可以”，确认在 Implement 中调整该文件。

### Task 2–8　实施交付记录

| 范围 | Go 实现和交付产物 |
|---|---|
| 服务和开发入口 | `backend/cmd/server` 负责 HTTP、WebSocket 和端口绑定。`backend/cmd/dev` 负责监听源文件变更、重编译和终止子进程。容器、编辑器和仓库脚本已切换入口。|
| 生成和工具 | `internal/generation` 组装六种技术栈的提示词、选择模型并组织候选。`internal/providers` 处理模型请求、流式事件及多轮工具结果。`internal/agent` 执行九种工具，`internal/costs` 计算用量与成本。|
| 素材、截图和 ZIP | `internal/assets` 处理临时素材、提升、裁剪、外部图片服务及快照来源限制。`internal/preview` 调用 Chromium。`internal/httpapi` 实现 ScreenshotOne 和 ZIP 导出，图片取回失败时保留原引用。|
| 历史数据与评测 | `internal/storage` 读写原有 SQLite、JSON、JSONL 及素材文件。`internal/evals` 实现评测集、会话矩阵、差量运行、结果目录和进度流。`cmd/run-evals`、`cmd/image-evals`、`cmd/asset-benchmark` 提供三个命令行入口。|
| 浏览器和部署 | 新的浏览器用例经 Vite 代理访问 Go 服务，只回放外部模型响应。后端镜像构建 Go 二进制并提供 Chromium 和 HEIF 解码器。前端镜像按项目锁文件安装 pnpm 依赖。|

**退役记录。** 原后端 135 个受版本管理的 Python 源码及测试文件、4 个 Poetry/Pyright/pytest 配置文件已逐个与工作区外的 ZIP 比对字节后移除。上文历史 Python 链接的路径仍对应 ZIP 中的同名文件。备用的 SaaS 安装分支保留原工具链。当前工作区的环境文件、素材、评测及 Python 虚拟环境均予以保留。[Python 源码归档](../../STC-Go迁移-Python基线/python-backend-f2e5bbd-a244bfc3.zip)

**测试追溯。** 清单按 40 个原测试模块和 303 个完整用例 ID 记录 Go 入口，含参数化用例。Go 表驱动测试可承接多项旧断言。HTML 两项按已确认的当前 Python 输出比较。Python 特有的线程及异步调度断言在 Go 中通过相应输入输出、候选并发与取消行为审查。[用例对应表](../backend/testdata/parity/coverage.json) · [HTTP 对照数据](../backend/testdata/parity/http.json) · [浏览器用例](../frontend/src/tests/go-backend.test.ts)

**阶段状态。** 已使用 Go 1.26.11 完成实施期间的开发编译。Go 测试、竞态检查、前端与容器联调、真实第三方调用和 AC1–AC9 的验收均待 Verify，独立审查待 Review。[逐文件实施清单](../../STC-Go迁移-Python基线/Go后端实施文件清单.md) · [完整实施差异](../../STC-Go迁移-Python基线/Go后端实施.patch)

## Verify　2026-11-26

用户回复“下一阶段”后进入 Verify。总结果为 **FAIL**。以 Implement 交付的工作区为对象，使用 Go 1.26.11、真实 Go 服务、本机 Chrome、Vite、隔离数据和固定上游响应。实施清单的 266 个路径在本次记录追加前均与实施结束状态一致。[验证证据包](../../STC-Go迁移-Python基线/Go后端Verify-20261126.zip)

| 验收项 | 结果 | 验证依据及缺口 |
|---|---|---|
| AC1　独立运行 | NOT RUN（部分通过） | 独立 Go 二进制在只含 Go 产物的 PATH 下启动，默认 7001 端口的首页和能力接口均返回 200，实际浏览器接收了 4 个创建候选。指定端口、占用回退及 Linux ARM64 静态构建通过。宿主机有 Python，未在全新无 Python 的系统上实测；本机没有 Docker Compose 命令，Podman 虚拟机处于停止状态，容器构建及启动未执行。 |
| AC2　接口协议 | FAIL | 47 组 Python HTTP 对照全部通过，涵盖 34 种方法与路径及静态素材；CORS 和 ZIP 检查通过。额外 14 组普通请求校验对照中，12 组一致、2 组不一致，详见 F1、F2。 |
| AC3　输入与提示词 | PASS | 30 组 Python 消息对照覆盖三种输入和六种技术栈，历史编辑、快照及请求兼容性检查通过。两项旧 HTML 断言按已确认的 Python 实际输出比较。 |
| AC4　模型、用量与预算 | PASS | 96 组模型选择、58 个模型配置及对应请求回放通过；覆盖 DeepSeek、网关密钥目的地、工具多轮消息、用量与四种预算边界。 |
| AC5　实时生成 | FAIL（浏览器编辑环节） | Go WebSocket 创建和修改、部分及全部失败、断连、调试、工具事件配对等用例通过。真实浏览器首次生成收到 4 个候选，点击提交修改时发生 F3，该链路中修改后的两个候选与最终显示未取得证据。 |
| AC6　工具、截图与导出 | PASS（固定回放及本机渲染） | 工具启用矩阵、文件与图片工具、失败或部分成功、EXIF 和 HEIF、真实 Chromium 桌面及移动预览、ScreenshotOne 请求回放、ZIP 内容和素材引用检查通过。浏览器修改后的 ZIP 下载另见 AC9。 |
| AC7　历史数据续用 | PASS | 由原 Python 生成历史数据，复制到独立目录后，11 组 Go 响应与 Python 的状态码、内容类型及解析后的 JSON 或文件字节一致。共 21 项对照和读写检查通过，涵盖新旧设计规范、会话、原运行记录与素材重启后可读。另通过旧 SQLite 升级、清理和额外结果目录用例。 |
| AC8　评测与命令 | PASS（固定回放） | 真实评测页面完成 5 项操作，涵盖历史会话与矩阵、备注、模型排序、输入对比、增量跳过。Go 用例确认 NDJSON 逐行进度。实测三个命令的参数或启动保护及批量生成产物，另以回放检查图片评测产物和提取基准报告。 |
| AC9　回归与端到端 | FAIL | 原 303 个用例 ID 对应的 Go 测试入口全部执行通过。前端已有 46 个单元测试和 48 个浏览器 QA 通过。新增端到端用例在 F3 中断，未执行修改后的 ZIP 下载与解压断言。 |

### 失败证据

| 编号 | 复现条件 | 预期 | 实际 |
|---|---|---|---|
| F1 | 向 `POST /api/design-systems` 发送尾随逗号的原始 JSON `{"name":"screen",}` | 与 Python 相同，422，`detail[0].ctx.error` 为 `Expecting property name enclosed in double quotes` | Go 同为 422，字段为 `invalid character '}' looking for beginning of object key string`。两端均定位到 `body, 17`。 |
| F2 | 向 `POST /run_evals` 发送 `{"models":[],"stack":"html_css","diff_mode":null}` | Python 返回 422、`bool_type`、`Input should be a valid boolean` | Go 返回 422、`bool_parsing`、`Input should be a valid boolean, unable to interpret input`。 |
| F3 | 运行 `frontend/src/tests/go-backend.test.ts`。使用真实 Go、Vite、Chrome 和本机 Responses API 回放，上传固定截图，生成后输入 `EDIT_REPLAY_BADGE` 并点击修改按钮 | 提交修改，收到两个完成事件，下载 ZIP 并核对修改后的 HTML 和图片字节 | 已通过四个首次生成候选的断言。测试第 120 行点击 `.update-btn` 时 Puppeteer 报 `Node is either not clickable or not an Element`。其后断言未执行。尚未判定问题位置在测试、页面交互或其他环节。 |

### 检查结果

| 检查 | 结果与命令 |
|---|---|
| Type Check | PASS。后端 `go build -mod=readonly ./...`，前端 `tsc --noEmit --pretty false`。 |
| Lint | Go 的 `go vet -mod=readonly ./...` 通过。全前端 ESLint 未通过，19 个错误、6 个警告，涉及文件均在迁移差异之外，数量与既有记录一致。环境中的 pnpm 尝试重装依赖并在非 TTY 下中止，实际使用当前项目已安装的 ESLint、TypeScript、Jest 与 Vite。 |
| Existing Tests | Go 的 `go test -count=1 ./...` 通过，54 个顶层测试，含子测试 183 项。Jest 默认运行 46 项通过；单独运行原浏览器 QA 有 48 项通过、2 项托管模式条款用例跳过。 |
| 与本次需求相关的测试 | 真实 Go 浏览器用例 1 项失败。HTTP 扩展对照 12/14，历史数据 21/21，评测页面 5/5，评测命令检查 8/8。真实付费模型、图片和截图服务均未调用。 |
| Edge Cases | `go test -race -cover -count=1 ./...` 通过，含子测试 183 项。另对输入校验、浏览器操作保留 F1–F3。沙箱最初拒绝回环监听，经授权在本机回环重新运行后，以后一次结果为准。 |
| Build | Go 原生五个命令、四个 Linux ARM64 静态可执行文件及自托管前端生产构建通过。Docker Compose 未运行。 |

下一阶段为 **Root Cause / 最小修复方案**，待用户确认后分析 F1–F3。独立 Review 待修复和复验通过后另行确认。

## Root Cause / 最小修复方案　2026-11-26

用户回复“rc”后进入本阶段。分析依据为 Verify 留下的实际响应和浏览器日志、归档的 Python 代码、当前 Go 和 React 源码，以及在原浏览器用例点击前采集的布局数据。[Verify 原始证据](../../STC-Go迁移-Python基线/Go后端Verify-20261126.zip) · [F3 点击前布局](../../STC-Go迁移-Python基线/Go后端RC-F3-点击前布局.json)

### Root Cause

| 编号 | 已定位的原因 | 直接证据 |
|---|---|---|
| F1 | FastAPI 将 Python JSON 解码器的 `e.msg` 放入 `detail[0].ctx.error`。Go 的 `objectBody` 直接填入 `syntax.Error()`，因此两端在对象尾逗号后遇到右花括号时返回各自解析器的文案。 | 同一原始请求体在两端均返回 422、`json_invalid`、位置 `["body",17]`，差异仅在 `ctx.error`。[Go 响应组装](../backend/internal/httpapi/validation.go) |
| F2 | Python 评测模型的 `diff_mode: bool = False` 允许省略字段，显式传入 `null` 触发 `bool_type`。`readBody` 的布尔分支将值交给 `parseBoolean`，解析失败统一发出 `bool_parsing`，把类型错误与不可识别的布尔字符串合并处理。 | 对 `null`，Python 返回 `Input should be a valid boolean`；Go 还追加了无法解释输入的说明。Python 对字符串 `"maybe"` 才返回后一种错误，省略该字段得到 `false`。[评测路由](../backend/internal/httpapi/evals.go) · [布尔字段校验](../backend/internal/httpapi/validation.go) |
| F3 | 新增端到端用例沿用 Puppeteer 默认 800×600 视口，却直接操作桌面聊天侧栏。页面在小于 1024 像素且选中预览时，用 `hidden lg:flex` 隐藏整个侧栏；版本标签已出现并不能保证修改输入框可用。 | 在保持原视口和操作的条件下，点击前第 1 版已显示，唯一发送按钮和输入框均为 0×0，祖先元素为 `display:none`，输入框未收到测试文本，按钮为禁用状态。继续原点击再次在用例第 120 行报错。既有桌面 QA 使用 1280×1024。[布局条件](../frontend/src/App.tsx) · [发送逻辑](../frontend/src/components/sidebar/Sidebar.tsx) · [失败用例](../frontend/src/tests/go-backend.test.ts) |

### 影响范围

- F1 影响复用 `objectBody` 的 JSON 接口在该类语法错误下的诊断。F2 影响共用评测请求模型的 `/run_evals` 和 `/run_evals_stream`。两项归入 AC2。
- F3 阻断 AC5 和 AC9 中的浏览器编辑步骤，修改请求尚未发出。两个编辑候选、修改后的页面与 ZIP 下载仍待复验。已有独立 WebSocket 和 ZIP 测试的通过结果见 Verify。

### 最小修复方案

1. **F1**　在 `backend/internal/httpapi/validation.go` 的语法错误响应分支，识别解析器期待下一个对象键却遇到 `}` 的错误，将该诊断映射为 Python 基线文案。匹配解析上下文和出错字符，使不同字段和嵌套对象共用处理逻辑。
2. **F2**　在同文件的请求体布尔字段分支识别显式 JSON `null`，生成 `bool_type` 和对应文案。省略字段继续使用模型默认值，其余输入沿现有解析路径处理。
3. **F3**　在 `frontend/src/tests/go-backend.test.ts` 打开页面前设置既有桌面 QA 的 1280×1024 视口。等待可见的修改输入框，输入指令，再等待发送按钮可见且启用后执行真实点击。保留模型回放、真实 WebSocket、下载和解压断言。

### 回归测试方法

- 在 `backend/internal/httpapi/contract_test.go` 增加原始请求体用例，逐字段比对 F1 的完整 422 响应，覆盖不同对象键及嵌套对象；用合法对象和数组尾逗号作为对照，防止把对象诊断误用于数组。
- 对两个评测入口分别比对 F2 的显式 `null`、省略、`false`、`"false"` 和不可识别字符串。检查原有默认值、合法输入和 `bool_parsing` 分支；测试数据使用空任务或本机回放。
- 复跑真实浏览器链路，核对首次 4 个候选、修改后 2 个候选、第 2 版 HTML 及 ZIP 中图片字节，再运行既有 Go、竞态与前端回归。此处列出待执行的复验方法，本阶段只完成根因分析。

下一阶段为 **Fix**，待用户确认后按以上范围修改。

## Fix　2026-11-26

用户回复“fix”后，按已确认的 F1–F3 方案修改。

| 问题 | 实际修改 | 回归用例 |
|---|---|---|
| F1 · JSON 对象尾逗号 | Go 将右花括号出现在下一个对象键位置时的诊断映射为 Python 文案，并按原始请求的字符位置填入 `loc`。 | 直接发送原始请求体，比对原始失败样本、嵌套对象和含中文及前导空格的对象的完整 422 响应。另覆盖数组尾逗号及字符串内合法的 `,}`。 |
| F2 · 评测布尔字段 | 请求体中显式的 `diff_mode: null` 返回 `bool_type`。 | 普通与流式评测入口各覆盖 `null`、`"maybe"`、省略、`false` 和 `"false"`。用例比对错误体，并检查合法输入的普通结果及流的首条事件。 |
| F3 · 浏览器编辑 | Go 端到端用例在打开页面前设置 1280×1024 视口，等待可见输入框并填写修改指令，再点击可见且已启用的发送按钮。 | 沿用真实 WebSocket 和下载流程，检查首次 4 个候选、修改后 2 个候选、第二版 HTML，以及 ZIP 中的图片字节。 |

[本阶段完整差异](../../STC-Go迁移-Python基线/Go后端Fix-F1-F3.patch)。本阶段的代码和用例已编写，尚未运行复验。下一阶段为 **Verify**，待用户确认。

## Verify　F1–F3 修复后复验　2026-11-26

用户回复“varify”后进入复验。使用修复后的工作区重新构建 Go 1.26.11 服务，Python 参考源码和历史数据使用隔离副本。模型、图片和网址截图服务使用固定回放，浏览器和本地页面渲染使用真实 Chrome。[复验日志与逐项结果](../../STC-Go迁移-Python基线/Go后端复验-20261126.zip)

| 验收项 | 结果 | 验证依据 |
|---|---|---|
| AC1　独立运行 | PASS（构建、启动和生成） | 默认 7001 的首页和能力接口均返回 200；Go 服务运行时的 PATH 仅含本轮构建的 Go 命令。端口配置和占用回退用例通过。在未装 Python、Poetry、Uvicorn 的 Alpine 3.24.4 ARM64 临时机中用 Go 1.26.11 原生编译并启动服务。Docker 29.9.3 / Compose v5.7.2 构建并启动前后端，浏览器经容器前端收到 4 个候选，在第 1 版代码面板读到固定回放的 HTML。原生进程的退出异常单列为 F4。 |
| AC2　接口协议 | PASS | 47 组 Python HTTP 对照覆盖 34 个方法与路径组合及静态素材，另查 CORS 和 ZIP。对归档 Python 和新 Go 发出相同请求的 14 组扩展对照全部一致。新增 15 个 HTTP 子用例通过，含 F1 的完整 422 响应与错误字符位置，以及 F2 在普通和流式评测入口的五类输入。 |
| AC3　输入与提示词 | PASS | 30 组冻结的 Python 消息对照通过，覆盖三种输入、六种技术栈、设计规范、历史与快照编辑。原输入兼容用例通过。 |
| AC4　模型、用量与预算 | PASS | 96 组模型选择及 58 项配置对照通过；各提供商的请求和流回放、网关密钥发送范围、Token 成本及四种预算边界用例通过。 |
| AC5　实时生成 | PASS | 真实浏览器通过 WebSocket 收到首次生成 4 个完成事件、编辑后 2 个完成事件，并进入第 2 版。Go 另查录屏、部分或全部失败、取消、断连、调试与工具配对。 |
| AC6　工具、截图与导出 | FAIL（默认 Compose 的截图预览） | 九种工具的启用和处理用例、截图服务回放、真实 Chromium 桌面与移动渲染、HEIF 与 EXIF 用例通过。下载 ZIP 后核对第二版 HTML、素材相对路径及 PNG 字节。默认 Compose 容器的预览工具不可用，详情见 F5。 |
| AC7　历史数据续用 | PASS | Python 生成设计规范、会话、运行、报告及素材。数据副本上 21 项对照和重启读写检查通过，另通过旧 SQLite 升级、素材来源限制和额外历史评测目录用例。 |
| AC8　评测与命令 | PASS | 评测页面 5 项及命令行 8 项通过；Go 回归覆盖 NDJSON 的逐条进度、图片评测产物、素材基准报告和差量跳过。 |
| AC9　回归与端到端 | PASS | 303 个原 Python 用例映射到 43 个 Go 测试入口，本轮全部执行通过。真实 Chrome 完成上传截图、生成、编辑、下载和解压，验证编辑后的 HTML 和素材。 |

| 检查 | 结果与依据 |
|---|---|
| Type Check | PASS。后端 `go build -mod=readonly ./...` 与前端 `tsc --noEmit --pretty false` 退出码均为 0。 |
| Lint | 全前端 FAIL。执行项目定义的 ESLint 命令（检查模式）返回 1，19 个错误、6 个警告，输出逐字节与上次一致。预期退出码为 0。本次修改的浏览器用例单独 lint 通过，Go 的 `go vet -mod=readonly ./...` 通过。 |
| Existing Tests | PASS。Go 共 56 个顶层用例，含子测试 200 项通过，无跳过。前端常规 Jest 46 项通过；单独运行原浏览器 QA，48 项通过、2 项托管模式条款按条件跳过。 |
| 与本次需求相关的测试 | PASS。F1、F2 的跨实现 HTTP 对照和新增回归通过。F3 的真实浏览器集成用例完整通过，包括两个编辑候选的工具回传。 |
| Edge Cases | PASS。`go test -mod=readonly -race -cover -count=1 ./...` 含子测试 200 项通过，无跳过。 |
| Build | PASS。 本机 5 个命令、Linux ARM64 静态 4 个命令和 Vite 生产构建均通过。实际完成前后端 Docker 镜像构建、Compose 启动、代理访问、固定模型回放生成及停机清理。 |

### 未通过项的条件、预期与实际证据

| 编号 | 条件和预期 | 实际结果 |
|---|---|---|
| F4 · 原生服务退出 | 在无 Chromium 的干净 Linux 中启动 Go，首页及能力接口可用后发送 SIGTERM。预期进程退出，启动脚本能完成清理。 | 7001 端口已释放，但 `wait` 仍在等待，PID 8230 处于睡眠状态。服务启动于 09:39:35 UTC，09:40:58 UTC 仍存活，清理时使用 SIGKILL。容器后端通过正常 Compose 停止后退出码为 0。本项是运行收尾检查。见归档内 `native-shutdown.log` 及原生检查脚本。 |
| F5 · 容器内预览 | 以交付容器的默认配置和默认用户运行内置 Chromium，尝试渲染空白页；同时检查通过后端和前端代理访问的能力接口。 | 两个入口均返回 `screenshot_preview: false`。同一容器中 Chromium 156 启动报 `Operation not permitted` 并以 134 退出。能力接口如实降级。宿主机的桌面和移动渲染通过。未运行旧 Python 容器作同环境对照，尚不能断定是迁移引入的差异。见 `container-runtime.log`、`container-chromium.log`、`compose-result.log`。 |

### Compose 补验条件

用户明确选择继续补验。原先下载的 Podman 系统镜像速度较慢，改用通过 Alpine 官方 SHA-512 校验的 63 MiB 系统镜像在一次性虚拟机中运行真实 Docker Engine。Compose、Dockerfile 及参与构建的源码和依赖清单共 239 个文件，与工作区逐字节一致。测试使用合成密钥、独立数据和本机模型回放。网络重试使用 APT 签名索引核对的 181 个软件包，仓库配置未修改。

浏览器通过本机回环访问虚拟机已发布的前端端口；测试等待上传按钮就绪后，确认候选索引为 0–3、第 1 版已显示、代码面板含回放内容。停止 Compose 后，后端退出码为 0，前端开发进程在主动停止后退出码为 1，两者均无 OOM；临时容器和网络已移除。

**本次复验结论为 FAIL。** F1–F3 已通过。下一阶段为 **Root Cause / 最小修复方案**，待确认后分析 F4、F5。独立 Review 待后续确认。

## Root Cause / 最小修复方案　F4、F5　2026-11-26

用户在复验失败后回复“rc”。本阶段分析原生服务停止与默认 Compose 的截图预览，沿用 AC1、AC6 和既有的 Chromium 降级约定。

### Root Cause

- **F4 已定位到重复关闭浏览器上下文。** 服务启动时先调用 `Chromium.Available()`。如果在创建浏览器子进程之前失败，探测函数立即调用 `b.stop()`。收到 SIGTERM 后，HTTP 监听器正常关闭，服务退出时的 `defer browser.Close()` 再次调用同一个函数。锁定的 chromedp v0.24.0 在取消根上下文时读取 `c.allocated`。未启动子进程时只有一个初始信号，第一次清理已经取走它，也没有子进程负责关闭这个通道。第二次清理会一直等待。初始化用的 `sync.Once` 只保护探测。[浏览器生命周期](../backend/internal/preview/chromium.go) · [服务入口](../backend/cmd/server/main.go)
- **F4 有进程级证据。** 上轮无 Chromium 的 Alpine 原生服务在收到 SIGTERM 后已释放端口，仍需强制终止。本次从当前源码构建，在 macOS 上将测试子进程的临时目录指向普通文件，让探测同样在子进程创建前失败。能力接口返回 HTTP 200、`screenshot_preview: false`。发送 SIGTERM 后 3.00 秒端口已释放、进程仍存活。向该诊断进程发送 SIGQUIT，主协程栈明确停在 `main → Chromium.Close → closeBrowser → chromedp.go:315` 的通道读取处。两次触发条件不同，落在同一条清理路径。[本轮退出栈](../../STC-Go迁移-Python基线/Go后端RC-F4-退出栈.txt)
- **F5 已定位到容器内 Chromium 建立沙箱时遭拒。** 后端以 UID 10001 运行，镜像中已装 Chromium 156 及其沙箱组件。直接用该用户渲染空白页，Chromium 报创建新命名空间时收到 `Operation not permitted`，负责启动渲染进程的 zygote 随后退出，命令退出码为 134。后端直连和前端代理均返回预览不可用。Python 基线显式传入 `--no-sandbox`；Go 在这个非 root 身份下使用 chromedp 默认启动选项。已有证据能确认权限拒绝发生的位置，但缺少内核审计或同镜像单变量对照，无法认定 Docker seccomp 是唯一拒绝来源。旧 Python 容器未在同一环境运行。[上轮容器与原生运行证据](../../STC-Go迁移-Python基线/Go后端复验-20261126.zip)

### 影响范围

- **F4** 影响原生服务的正常停机，以及使用同一浏览器实例且发生相同早期探测失败的 `run-evals` 退出路径。服务可正常响应请求，停止后端口也可供其他进程使用，但等待进程退出的脚本会卡住。
- **F5** 影响已验证的默认 Compose 部署。能力探测结果在服务启动时缓存，生成时的工具列表会省略 `screenshot_preview`，桌面和移动预览均不可用。该部署已完成页面生成与模型回放；宿主机的真实浏览器截图在上轮复验中通过。

### 最小修复方案（文件、逻辑及必要性）

1. **F4**　在 `backend/internal/preview/chromium.go` 用 `sync.OnceFunc` 包住现有关闭函数。探测失败时立即清理，正常退出时仍由原调用方关闭，同一实例只执行一次底层清理。回归用例放在 `backend/internal/preview/chromium_test.go`。
2. **F5**　建议为 `docker-compose.yml` 的 backend 服务引用专用 seccomp 配置，建议路径为 `backend/docker/chromium-seccomp.json`。以部署引擎的完整默认策略为基础，仅加入该浏览器建立命名空间沙箱所需的许可，保留 UID 10001 和 Chromium 沙箱。服务渲染的是模型生成的 HTML 和脚本；这也是保留浏览器进程隔离的原因。获准修复后，先在相同镜像、宿主和用户下只替换测试容器的策略。若前后对照不能恢复真实渲染，暂停 F5，带回宿主限制的证据再确认方案。[Playwright 关于容器内非 root 浏览器的说明](https://playwright.dev/docs/docker#crawling-and-scraping) · [Docker seccomp 文档](https://docs.docker.com/engine/security/seccomp/)

### 回归测试方法

- **F4**　在隔离子进程中固定触发浏览器创建失败，断言 `Available() == false`，随后连续调用 `Close()` 均在时限内返回。在未装 Chromium 的 Linux 中通过真实服务入口请求能力接口后发送 SIGTERM，检查进程在 5 秒内以 0 退出且端口释放。用已成功启动的 Chromium 再覆盖截图及正常关闭。
- **F5**　复验默认 Compose 时记录镜像、UID、实际加载的策略和浏览器沙箱状态。分别从后端直连和前端代理检查能力值为 true，使用固定模型回放调用真实 `screenshot_preview`，解码并核对固定页面的桌面和移动 PNG 尺寸及页面内容。容器用例中任何跳过都不能算通过。最后确认该后端正常停止。在缺少 Chromium 的对照环境中仍应返回 false，并从模型工具列表省略预览。
- **确认状态**　以上为待执行的修复及回归方法。F1–F3 维持上轮通过记录，整体复验仍为 FAIL。下一阶段为 **Fix**，待用户确认。

## Fix　F4、F5　2026-11-27

用户回复“fix”后进入本阶段。代码修改和容器策略对照于 11 月 26 日执行，11 月 27 日整理交付。

### 修改了哪些文件、每个文件修改了什么

| 文件 | 变化 |
|---|---|
| `backend/internal/preview/chromium.go` | 用 `sync.OnceFunc` 包住浏览器上下文和分配器的清理函数。探测失败时立即释放资源，之后的 `Close()` 可以直接返回。 |
| `docker-compose.yml` | 只给 backend 服务指定经过对照的 Chromium seccomp 策略。浏览器继续以 UID 10001 运行。 |
| `backend/docker/chromium-seccomp.json` | 以本轮 Docker Engine 29.9.3 所依赖的 Moby seccomp v0.2.4 完整默认策略为基础，调整 Chromium 所需的用户、PID 和网络命名空间规则。 |
| `backend/docker/LICENSE.moby-profiles` | 保留该上游策略随附的 Apache 2.0 许可证。 |
| `backend/internal/preview/chromium_test.go` | 增加早期分配失败后的重复关闭用例。桌面和移动截图用例现解码 PNG，核对尺寸及背景像素。Compose 模式下浏览器启动失败会使测试失败。 |
| `scripts/test-compose-preview.sh` | 在运行中的 Compose 环境中检查后端直连和前端代理的能力响应，再以该后端容器的用户和策略运行桌面、移动截图用例。 |
| 本文档 | 记录修复、容器对照和待复验项。 |

### 补充了哪些回归测试

- **F4**　在独立测试子进程中让 Chromium 在创建浏览器进程前分配失败。断言能力探测返回 false，并连续调用两次 `Close()`。父进程设置 10 秒超时，使阻塞会产生明确的测试失败。
- **F5**　Compose 回归脚本要求两个能力入口都返回 true，再检查真实 Chromium 生成的桌面 1280×832 和移动整页 342×1000 PNG，以及两张图片的固定背景像素。

### 容器策略单变量对照

两组容器使用同一测试镜像（`sha256:a484483603bf76aa02a8a2c5e43c2b88435c88441315f8083ffb63f7a7395abb`）、同一 Alpine ARM64 虚拟机、UID 10001、Chromium 156.0.8078.108 和固定 HTML。重建测试运行环境时复用了上轮 Debian 基础镜像摘要，并按已签名索引中的 SHA-256 逐一校验了 181 个依赖包。对照只切换了容器的 seccomp 策略。

| 策略 | 实际观察 |
|---|---|
| Docker 默认策略 | Chromium 建立命名空间时返回 `Operation not permitted`，退出码 134。 |
| 项目采用的策略 | Chromium 退出码 0，生成 817 字节 PNG。解码尺寸为 320×240；前景像素 (40,40) 为 `#ed9231`，背景像素 (100,100) 为 `#234567`，均与固定页面一致。 |

以上为当时命令输出中的实测值。中断后临时目录已不可用，原始 PNG、日志及后一次沙箱状态页未能归档。首次状态页采集返回空内容，沙箱状态页仍待正式复验核对。

### 是否存在未完成项

已落实两项修复并编写回归用例。正式 Verify 待确认，包含无 Chromium 的 Linux 服务收到 SIGTERM 后 5 秒内以 0 退出、默认 Compose 两条能力路径、固定模型回放调用真实截图工具、桌面和移动 PNG、沙箱状态及既有回归。整体状态沿用上轮复验的 FAIL，独立 Review 待后续确认。

### 可审阅 diff

[F4、F5 的完整差异，含新增文件](../../STC-Go迁移-Python基线/Go后端Fix-F4-F5.patch)

## Verify　F4、F5 修复后复验　2026-11-27

用户回复“下一阶段”后进入 Verify。本轮总结果为 **FAIL**。F4、F5 实测通过。新增 F6 涉及显式配置数据目录的原生服务启动。检查使用隔离数据、本机模型回放、真实 Chromium 和一次性 Linux 虚拟机。262 个验证输入文件与工作区逐字节一致。[逐项结果、原始日志、截图和复验脚本](../../STC-Go迁移-Python基线/Go后端复验-F4-F5-20261127.zip)

| 验收项 | 结果 | 本轮验证依据 |
|---|---|---|
| AC1　独立运行 | FAIL | 无 Python、无 Chromium 的 Alpine 中以 Go 1.26.11 原生编译并启动，预览降级，生成完成 4 个候选。常规运行环境下，SIGTERM 后 0.11 秒退出，退出码 0，默认端口释放，评测命令也正常退出。开发启动器的端口回退与重建通过。缺少 `HOME` 且显式配置数据路径时的启动失败见 F6。 |
| AC2　接口协议 | PASS | 47 组冻结的 Python HTTP 样例通过，另有 14 组同时请求原 Python 和新 Go，状态码、内容类型和响应体全部相同。包含 F1 和 F2 的校验错误。 |
| AC3　输入与提示词 | PASS | 30 组冻结的 Python 消息对照通过，覆盖三种输入、六种技术栈、创建、带历史和带快照的修改。 |
| AC4　模型、用量与预算 | PASS | 96 组模型选择、58 项模型配置以及各提供商流回放、网关凭证范围、用量和预算边界用例通过。 |
| AC5　实时生成 | PASS | 真实浏览器完成上传、4 个首次候选、2 个编辑候选以及第二版导出。默认 Compose 下经前端 WebSocket 收到 4 个候选各自的截图工具结果和完成事件。 |
| AC6　工具、截图与导出 | PASS | 默认 Compose 后端直连、前端代理均返回预览可用。UID 10001 下的 Chromium 状态页确认 PID、网络命名空间及 Seccomp-BPF 已启用，实际加载的策略与项目文件一致。4 个候选各回传一张 1280×1000 桌面 PNG 和一张 342×1000 移动 PNG；固定前景、背景像素逐张相符。另通过视口截图、HEIF 和方向、九种工具的可用性及 ZIP 解包内容检查。 |
| AC7　历史数据续用 | PASS | 用原 Python 创建设计规范、评测集与会话，保存 PNG。在数据副本用 Go 对照 4 条读取路径，再由 Go 新建记录并重启。新旧记录、原会话和 PNG 均可读取。旧 SQLite、快照图床和额外历史目录回归通过。 |
| AC8　评测与命令 | PASS | 三个命令的 6 个调用场景，加上本地上游调用次数和生成 HTML 内容两项断言通过。另经原浏览器 QA 检查评测代理，并通过 NDJSON 进度、跳过已有结果和素材基准报告用例。 |
| AC9　回归与端到端 | PASS | 原 303 个 Python 用例映射的 43 个 Go 测试入口均在本轮通过。真实 Chrome 通过 WebSocket 完成生成、编辑和 ZIP 下载，解包校验第二版 HTML 与图片字节。 |

### 检查结果

| 检查 | 结果及依据 |
|---|---|
| Type Check | PASS。后端 `go build -mod=readonly ./...` 与前端 `tsc --noEmit` 均退出 0。 |
| Lint | 全前端 FAIL。项目定义的 ESLint 参数在检查模式下返回 1，19 个错误、6 个警告，诊断与上轮逐字一致。`pnpm lint` 的包装器先尝试重装依赖，故直接使用仓库已安装的 ESLint 执行同一检查。Go 的 `go vet -mod=readonly ./...` 通过。 |
| Existing Tests | PASS。Go 共 57 个顶层用例，含子测试 201 项，无跳过。前端常规 Jest 46 项通过，单独运行原浏览器 QA 48 项通过、2 个托管环境用例按条件跳过。 |
| 与本次需求相关的测试 | F4、F5 PASS；新增 F6 FAIL。Docker 中的截图回归脚本未跳过浏览器用例。固定模型回放还收到并解码了 4 对工具返回的 PNG。 |
| Edge Cases | `go test -race -cover -count=1 ./...` 的 201 项通过；原生服务环境变量边界 F6 FAIL。 |
| Build | PASS。构建本机 5 个 Go 命令、Linux 原生服务和评测命令、前端生产包，以及仓库两个 Dockerfile 的镜像。第一次容器构建在下载时超时；重试使用临时 Debian 包缓存，181 个包的 SHA-256 与索引相符，APT 在构建中检查仓库签名。默认 Compose 正常启动，后端停机退出码 0、无 OOM，容器与网络均已清理。 |

### F6　显式设置数据目录、未提供 HOME 时启动失败

- **复现条件**　在空的临时工作目录启动原生服务，环境中移除 `HOME`，显式设置 `SCREENSHOT_TO_CODE_DATA_DIR`、素材、评测及日志目录。Python 与 Go 使用相同配置方式，分别监听本机空闲端口。
- **预期结果**　与 Python 基线一致，服务能够使用显式目录启动，首页和 `/api/design-systems` 均返回 200。
- **实际结果**　Alpine 服务管理环境首先观察到 Go 在监听前退出。随后 macOS 隔离对照中，Python 两个接口均返回 200；Go 退出码 1，日志为 `$HOME is not defined`。在设置常规 `HOME` 的 Linux 对照中，服务正常启动、生成并退出。归档内 `checks/nohome.json` 和 `harness/nohome.py` 保留对照结果和复现方法。

本轮第三方模型、图片及网址截图服务使用固定回放，未调用付费服务。下一阶段为 **Root Cause / 最小修复方案**，待用户确认后分析 F6。独立 Review 待后续确认。

## Root Cause / 最小修复方案　F6　2026-11-27

用户回复“rc，分析 F6”后进入本阶段。

### Root Cause

归档 Python 的 `backend/routes/design_systems.py` 第 32–35 行先读取 `SCREENSHOT_TO_CODE_DATA_DIR`。如果提供的是普通绝对路径或相对路径，`Path(data_dir).expanduser()` 可直接使用它。Go 的 `config.Load` 先在第 53 行调用 `os.UserHomeDir()`，检查成功后才在第 57 行读取显式目录。Linux 和 macOS 未设置 `HOME` 时，这个提前的查询就返回错误。服务在打开数据库、监听端口和探测 Chromium 之前结束。[Go 配置加载](../backend/internal/config/config.go) · [服务启动顺序](../backend/cmd/server/main.go)

上轮在相同的显式目录配置下对照过两个服务：Python 的首页和设计规范接口都返回 200，Go 退出码为 1，报 `$HOME is not defined`。在设置常规 `HOME` 的 Alpine 对照中，Go 能正常生成并退出。[原生启动与跨实现对照证据](../../STC-Go迁移-Python基线/Go后端复验-F4-F5-20261127.zip)

### 影响范围

- `server` 的所有路由在该条件下都无法访问。`dev` 启动的服务子进程也走同一入口。
- 三个评测命令共用 `config.Load`。本阶段用上轮构建的 macOS 二进制、临时目录和空模型密钥补查，分别通过进程环境和临时 `.env` 提供绝对数据路径，移除 `HOME`。两种配置来源下，`run-evals`、`image-evals`、`asset-benchmark` 均以 1 退出并报告同一错误，共 6 次。调用均在配置阶段结束。
- `SCREENSHOT_TO_CODE_DATA_DIR` 在当前 Go 配置中决定设计规范文件的位置。即使调用方只做评测，也会经过这段共享初始化。

### 最小修复方案（文件、逻辑及必要性）

1. 修改 `backend/internal/config/config.go` 的目录选择顺序。先用现有读取函数取得数据目录，保留进程环境优先于 `.env` 的规则。普通显式路径直接用于拼接 `design-systems.json`，相对路径继续相对工作目录解析。
2. 仅在数据目录为空、为 `~` 或以 `~/` 开头时查询主目录，用于当前的默认目录或波浪号展开。这使 F6 可以在共享配置处修复一次。未提供独立路径时的账户主目录查找不在本次 F6 方案内。

### 回归测试方法

- 在 `backend/internal/config/config_test.go` 增加表驱动用例。覆盖无主目录变量时来自进程环境和 `.env` 的普通绝对、相对路径，断言 `Load` 成功且 `DesignFile` 正确。再覆盖配置来源冲突、显式空值，以及有主目录时的默认路径、`~` 和 `~/子目录`。
- 在临时目录用原生服务复跑失败条件，检查首页和设计规范接口均返回 200。创建一条设计规范，核对文件确实位于显式目录，重启后仍可读取。
- 无 `HOME` 时复跑三个评测入口：批量评测使用本地回放完成一次任务，另外两个入口在空密钥下应返回各自原有的缺密钥提示。上述项目均为修复后的待测方法。

本阶段已记录根因及方案。下一阶段为 **Fix**，待用户确认。

## Fix　F6　2026-11-27

用户回复“fix，按方案修复 F6”后进入本阶段。

- **修改了哪些文件、每个文件修改了什么**　[config.go](../backend/internal/config/config.go) 先按现有优先级读取 `SCREENSHOT_TO_CODE_DATA_DIR`。普通绝对路径和相对路径直接用于定位 `design-systems.json`。空值先取默认路径 `~/.screenshot-to-code`，仅当路径为 `~` 或以 `~/` 开头时调用 `os.UserHomeDir()`。[config_test.go](../backend/internal/config/config_test.go) 新增配置加载的表驱动测试。本文记录修改和待复验项。
- **补充了哪些回归测试**　`TestLoadDataDir` 共 9 个子用例。4 个覆盖无主目录变量时分别通过进程环境和 `.env` 提供绝对、相对路径。2 个覆盖进程值优先于文件值，包括显式空值。另 3 个覆盖有主目录时的默认路径、`~`、`~/designs`。每个用例均断言配置加载成功，且设计规范文件位于预期路径。
- **是否存在未完成项**　本阶段方案内的修改均已落地。新增用例尚未运行。下一阶段 **Verify** 待确认，届时复验原生服务的两个 HTTP 入口、显式目录中的设计规范落盘及重启读取、三个评测命令，并执行项目检查。

[可审阅 diff（含新增测试文件）](../../STC-Go迁移-Python基线/Go后端Fix-F6.patch)

## Verify　F6 修复后复验　2026-11-27

用户回复“verify，按方案复验 F6”后进入本阶段。**F6 PASS**。同一台 macOS 上重新运行修复前的 Go 服务，仍以 1 退出并报告 `$HOME is not defined`。同条件下，归档 Python 和本轮新构建的 Go 均能启动并持久保存设计规范。最初观察到故障的 Alpine 原生环境也已通过。前端 ESLint 仍有既有失败。验证期间没有修改项目源码或测试。[本轮验证证据，含日志、脚本和输入摘要](../../STC-Go迁移-Python基线/Go后端复验-F6-20261127.zip)

### 按验收标准复验

| 验收项 | 结果 | 验证依据 |
|---|---|---|
| AC1　独立运行 | PASS | 无 `HOME` 的 macOS 进程分别从环境和 `.env` 取得普通绝对或相对目录，4 种组合的首页和设计规范接口均返回 200。在无 Python、无 Chromium 的 Alpine 3.24.4 ARM64 中，服务使用默认端口完成 4 个候选，重启后可读原记录，两次 SIGTERM 均正常退出。无 `HOME` 且显式提供 Go 缓存的开发启动器也通过端口回退、重建和退出检查。默认 Compose 的构建和启动证据沿用上轮。 |
| AC2　接口协议 | PASS | 47 组冻结 HTTP 样例通过；14 组请求同时发给归档 Python 和新 Go，状态码、内容类型和响应体全部一致。素材、CORS、ZIP 与校验错误用例通过。 |
| AC3　输入与提示词 | PASS | 30 组冻结消息对照及请求兼容用例通过，涵盖三类输入、六种技术栈及两类编辑上下文。 |
| AC4　模型、用量与预算 | PASS | 96 组模型选择和 58 项模型配置对照通过。提供商回放、密钥目的地、用量与预算边界用例通过。 |
| AC5　实时生成 | PASS | Chrome 实际上传截图，经 WebSocket 收到首次生成 4 个、编辑 2 个候选，进入第 2 版。Go 测试另覆盖取消、失败和工具事件。 |
| AC6　工具、截图与导出 | PASS | 本机真实 Chromium 的桌面及移动视口、工具回放、图像处理和 ZIP 用例通过。Alpine 无 Chromium 时能力及模型工具列表按预期降级。默认 Compose 容器真实截图及沙箱证据沿用上轮。 |
| AC7　历史数据续用 | PASS | 4 种无 `HOME` 的 macOS 配置下，写接口均返回 200，指定目录的 `design-systems.json` 逐字段匹配创建响应，重启后读回整条记录。另在 Python 数据副本上核对设计规范、评测集、评测会话、PNG 四条读取路径；新旧数据重启可读。 |
| AC8　评测与命令 | PASS | macOS 在环境和 `.env` 两种配置来源下分别运行三个命令。两次批量评测各经两轮本地模型交互，均以 0 退出且生成一份与回放逐字相同的 HTML。图片评测与素材基准在空密钥时分别以 1 退出，精确报告缺少 Replicate 和 Gemini 密钥。Alpine 的三个命令也得到预期结果。评测页面和 NDJSON 回归通过。 |
| AC9　回归与端到端 | PASS | 原 303 个 Python 用例映射的 43 个 Go 测试入口本轮全部通过。真实 Chrome 完成上传、生成、修改与 ZIP 下载，解包验证第 2 版 HTML 和 PNG 字节。模型和外部服务使用固定回放。 |

### 检查结果

| 检查 | 结果及依据 |
|---|---|
| Type Check | PASS。Go 1.26.11 的 `go build -mod=readonly ./...`、前端 `tsc --noEmit` 均退出 0。 |
| Lint | Go `go vet -mod=readonly ./...` PASS。前端按项目参数直接运行已安装的 ESLint，退出 1，19 个错误、6 个警告。输出与修复前逐字相同。 |
| Existing Tests | PASS。Go 普通和竞态两轮各通过 211 项（含子测试，58 个顶层用例），无测试用例跳过。第一次普通测试被沙箱禁止监听本机端口，随后在允许回环和浏览器的隔离源码副本上完整重跑。前端常规 Jest 通过 46 项，另外单独运行浏览器 QA，通过 48 项、2 个托管环境用例按条件跳过，Go 浏览器端到端通过 1 项。 |
| 与本次需求相关的测试 | PASS。`TestLoadDataDir` 的 9 个子用例通过。独立进程对照、两平台落盘与重启、三个命令的输出及退出码，见归档中的 `checks/native.json`、`checks/cli.json` 和 `linux/guest.log`。 |
| Edge Cases | PASS。覆盖无主目录、进程和文件配置的优先级、进程显式空值、默认路径及波浪号展开。首次 Alpine 验证脚本将含空格的产物路径拆开；修正临时检查脚本后，使用同一批二进制和全新系统盘完整重跑，成功后虚拟机已关机。 |
| Build | PASS。Go 五个入口均已构建 macOS ARM64 与 Linux ARM64 版本，前端生产构建通过。本轮默认 Compose 镜像重建为 NOT RUN。本轮后端构建输入与上轮相比仅有配置实现及新增测试两处差异；已比对 Compose 文件、两个 Dockerfile 和 Chromium 策略。 |

下一阶段为 **Review（独立只读复审）**，待用户确认。[上轮默认 Compose、容器截图和沙箱实测](../../STC-Go迁移-Python基线/Go后端复验-F4-F5-20261127.zip)

## Review　Go 后端迁移独立只读复审　2026-11-27

用户回复“review，进入独立只读复审”后，三位独立审查者分别核查运行与 HTTP、生成与模型、持久化与评测。审查输入包含已确认的 AC1–AC9、完整工作区差异（332 个文件段，含 120 个新增文件）、包含原有未提交改动的 Python 基线，以及历次验证归档。上次复验记录的 115 个后端输入文件与当前工作区的哈希一致。

**结论：10 项 Major，5 项 Minor，待复现。** F1–F6 在原报告列明的触发条件下保留通过结论，特别是 F6 的普通显式数据路径。以下编号记录整次迁移相对原行为的静态差异。三位审查者未运行复现或改动项目代码。

### Major　F7　读取旧配置时可能改用另一数据目录

- **文件和位置**　[backend/internal/config/config.go 第 32 行](../backend/internal/config/config.go#L32)
- **问题是什么**　Go 在解析 `.env` 时只从此前读取的文件键展开变量。Python 的 `load_dotenv()` 还会从进程环境取值。
- **什么情况下触发**　既有 `.env` 将 `SCREENSHOT_TO_CODE_DATA_DIR` 设为 `${HOME}/stc-data`，而 `HOME` 仅由系统提供。
- **为什么是问题**　Go 将目录解析为 `/stc-data`，历史设计规范可能看似消失，写入也可能因权限不足失败。F6 已覆盖的是给定普通路径时能否启动。
- **建议如何修复**　按原有优先级展开 `.env` 中的变量引用，覆盖引用进程变量及同名文件变量的情况。

对照依据为 AC1、AC7；Python `main.py:4` 与 `dotenv/main.py:242`。

### Major　F8　服务重启可能留下长期处于运行中的记录

- **文件和位置**　[backend/cmd/server/main.go 第 67 行](../backend/cmd/server/main.go#L67)
- **问题是什么**　收到停机信号后直接关闭 HTTP 服务，已升级的 WebSocket 没有接收同一停机信号，主程序也未等待生成任务结束。
- **什么情况下触发**　候选正在生成、已有运行记录时，服务收到 SIGTERM 或开发启动器重载。
- **为什么是问题**　客户端可能异常断开；若在记录器写入终态前退出，重启后仍显示 `running`。原 Uvicorn 会通知连接并等待应用任务收尾。
- **建议如何修复**　显式通知并关闭在途 WebSocket，给任务留出有界的收尾时间，再关闭数据库和浏览器。

对照依据为 AC5、AC7；Go `internal/httpapi/generate.go:22`、`internal/storage/recorder.go:300`，原 Uvicorn `server.py:272`、`websockets_impl.py:152`。

### Major　F9　上游错误可能被显示为候选生成成功

- **文件和位置**　[backend/internal/providers/session.go 第 164 行](../backend/internal/providers/session.go#L164)
- **问题是什么**　Go 只识别 `type` 等于 `error` 的流事件，漏掉 OpenAI 兼容流中仅含顶层 `error` 对象的错误。
- **什么情况下触发**　兼容网关在已有部分页面文本或上轮已创建文件之后发送该类错误并结束流。
- **为什么是问题**　Go 可能用已有内容发送 `variantComplete`，用户会把不完整的页面当作成功结果。原 Python SDK 会抛出上游错误。
- **建议如何修复**　在 OpenAI 流解析处识别这类错误，将消息传回对应候选并结束此次生成。

对照依据为 AC4、AC5；Python `agent/providers/openai.py:545`、OpenAI SDK `_streaming.py:187`，Go `internal/agent/engine.go:239`。

### Major　F10　沉默的模型连接会阻止整组候选收尾

- **文件和位置**　[backend/internal/providers/session.go 第 101 行](../backend/internal/providers/session.go#L101)
- **问题是什么**　OpenAI 流读取没有与 Python 等价的读空闲超时。
- **什么情况下触发**　兼容网关已发送首个事件，随后保持连接但不再发送任何字节，客户端仍在线。
- **为什么是问题**　该候选可能一直等待，其他已完成候选也无法让整组生成结束。原 SDK 有 600 秒读超时和 5 秒连接超时。
- **建议如何修复**　恢复连接及读空闲超时，持续收到数据时重置空闲计时，同时保留用户取消行为。

对照依据为 AC4、AC5；Go `internal/providers/session.go:170`，Python `agent/providers/factory.py:45`、OpenAI SDK `_constants.py:9`。

### Major　F11　反向代理下的本地素材可能漏入历史快照

- **文件和位置**　[backend/internal/storage/snapshot.go 第 136 行](../backend/internal/storage/snapshot.go#L136)
- **问题是什么**　生成工具按请求的代理主机写出绝对素材 URL，快照却按服务启动时配置的素材主机识别本地文件。
- **什么情况下触发**　用户通过内网反向代理生成页面，代理主机与配置的素材主机不同，页面引用工具刚保存的本地图片。
- **为什么是问题**　图片虽在素材目录中，也可能被当成远程图片而未复制。历史 HTML 继续依赖原地址，迁移或离线后可能缺图。
- **建议如何修复**　向快照传入本次生成实际使用的素材来源或已保存的素材标识，继续使用受素材目录约束的读取接口和已确认的远程来源规则。

对照依据为 AC7；Go `internal/httpapi/generate.go:50`、`internal/storage/index.go:34`，Python `fs_logging/agent_runs.py:874`。

### Major　F12　一个无效模型会阻止整批流式评测

- **文件和位置**　[backend/internal/evals/runner.go 第 59 行](../backend/internal/evals/runner.go#L59)
- **问题是什么**　Go 在发送进度流前校验整份模型列表；Python 开始流后逐个执行模型。
- **什么情况下触发**　普通流式评测的列表中，有效模型在前，已下线或拼错的模型在后。
- **为什么是问题**　Go 直接返回 HTTP 500，前面的有效任务也没有产物。Python 返回 HTTP 200 NDJSON，先保留有效模型的结果，再发送含具体原因的错误事件。
- **建议如何修复**　保留流式入口的逐模型校验和错误事件，覆盖混合模型列表的输出与进度。

对照依据为 AC2、AC8；Go `internal/httpapi/evals.go:72`，Python `routes/evals.py:321`、`:348`、`:369` 和 `evals/runner.py:224`。

### Major　F13　Chromium 运行中退出后截图无法恢复

- **文件和位置**　[backend/internal/preview/chromium.go 第 55 行](../backend/internal/preview/chromium.go#L55)
- **问题是什么**　Go 缓存首次探测结果，后续截图始终复用同一浏览器上下文。
- **什么情况下触发**　启动探测成功后，Chromium 崩溃或被系统回收，Go 后端仍在运行。
- **为什么是问题**　能力接口仍可报告截图可用，但后续桌面、移动截图会持续失败。Python 每次截图都会检查连接，必要时重新启动浏览器。
- **建议如何修复**　在后续截图时检测断连，串行重建浏览器；保留 F4 的幂等清理。

对照依据为 AC6；Go `internal/preview/chromium.go:28`，Python `preview_screenshot/playwright_backend.py:32`、`:66`。

### Major　F14　Compose 前端会丢失已有的自定义后端地址

- **文件和位置**　[frontend/Dockerfile 第 6 行](../frontend/Dockerfile#L6)
- **问题是什么**　前端镜像未包含 `.env.local`，默认 Compose 也未把其中的直连地址传给 Vite。
- **什么情况下触发**　按 README 在 `frontend/.env.local` 配好 HTTP 和 WebSocket 地址后，以默认 Compose 重建并启动前端。
- **为什么是问题**　Vite 回退到同源代理，用户实际连接到 Compose 自带的后端。原 Dockerfile 会复制前端目录；原镜像另有已记录的锁文件构建问题。
- **建议如何修复**　在容器启动时支持可选的前端直连配置，覆盖自定义地址和缺省代理两种启动方式。

对照依据为 AC1；README 第 105 行，`docker-compose.yml:17`，原 `frontend/Dockerfile:15`。

### Major　F15　错误内容类型的写请求被当作 JSON 执行

- **文件和位置**　[backend/internal/httpapi/validation.go 第 41 行](../backend/internal/httpapi/validation.go#L41)
- **问题是什么**　共享请求解析器忽略 `Content-Type`，对请求体直接解码 JSON。
- **什么情况下触发**　调用方通过浏览器 `fetch` 提交设计规范的 JSON 字符串，浏览器按默认规则发送 `text/plain`。
- **为什么是问题**　原接口会在写入前返回 422；Go 可返回 200 并创建记录。评测等复用该解析器的接口也受影响。
- **建议如何修复**　按原 FastAPI 媒体类型规则选择解析分支，覆盖拒绝请求时无写入、无任务启动。

对照依据为 AC2；Python `routes/design_systems.py:109` 与 FastAPI `routing.py:252`。

### Major　F16　Claude 工具声明遗漏实时输入开关

- **文件和位置**　[backend/internal/providers/anthropic.go 第 25 行](../backend/internal/providers/anthropic.go#L25)
- **问题是什么**　Go 发送的工具声明缺少原 Python 逐工具设置的 `eager_input_streaming: true`。
- **什么情况下触发**　Claude 调用 `create_file` 生成或编辑较长页面时。
- **为什么是问题**　发给上游的请求已发生变化。如果上游缓冲工具参数，前端收到首段代码及看到预览的时间可能延后；延迟幅度尚无实测。
- **建议如何修复**　恢复工具字段，并对回放实际收到的工具声明进行断言。

对照依据为 AC4、AC5；Python `agent/providers/anthropic/provider.py:205`。

### Minor　F17　多轮生成可能在恰好 3 美元时误停

- **文件和位置**　[backend/internal/agent/engine.go 第 236 行](../backend/internal/agent/engine.go#L236)
- **问题是什么**　Go 逐轮把浮点美元相加；原版先累计各类整数 token，再计算总成本。
- **什么情况下触发**　同一候选 15 轮、每轮按 0.20 美元计价，第 15 轮仍需调用工具。
- **为什么是问题**　浮点累加可能略大于 3，提前触发预算停止；按累计用量计价，恰好 3 美元应继续。
- **建议如何修复**　用已有 `costs.Usage.Add` 累计整数用量后计算成本，覆盖多轮恰好到达阈值。

对照依据为 AC4；Python `agent/providers/openai.py:550`、`:563` 与 `costs/token_usage.py:41`。

### Minor　F18　部分 JSON 语法错误的文案和位置仍有差异

- **文件和位置**　[backend/internal/httpapi/validation.go 第 44 行](../backend/internal/httpapi/validation.go#L44)
- **问题是什么**　Go 只在对象尾逗号这一分支转换错误文案，并换算原请求中的字符位置。
- **什么情况下触发**　客户端提交截断的 JSON，或语法错误前含中文、前导空白。
- **为什么是问题**　两个后端均可拒绝请求，但 Go 返回的诊断和字节偏移可能与原 API 的字符位置不同，调用方会把错误标在错误位置。
- **建议如何修复**　集中处理兼容的 JSON 语法诊断和字符偏移，保留 F1 样例并覆盖其他错误类别。

对照依据为 AC2；Python FastAPI `routing.py:267`。

### Minor　F19　静态素材缺少 ETag 条件缓存

- **文件和位置**　[backend/internal/httpapi/media.go 第 126 行](../backend/internal/httpapi/media.go#L126)
- **问题是什么**　Go 调用 `ServeContent` 前未设置 ETag。
- **什么情况下触发**　浏览器或代理缓存素材后，只带有效的 `If-None-Match` 再次请求同一文件。
- **为什么是问题**　原静态服务返回 304。Go 重新发送 200 和完整素材，大图会增加传输量。
- **建议如何修复**　恢复兼容的 ETag 生成及条件 GET、HEAD 处理。

对照依据为 AC2；Python `uploaded_assets/store.py:40`，Starlette `responses.py:321`、`staticfiles.py:205`。

### Minor　F20　评测开始事件少了会话名

- **文件和位置**　[backend/internal/evals/runner.go 第 289 行](../backend/internal/evals/runner.go#L289)
- **问题是什么**　Go 的 NDJSON `start` 事件省略 `eval_session_name`。
- **什么情况下触发**　客户端读取关联会话或不带会话的流式评测首条事件。
- **为什么是问题**　旧协议返回会话名或者显式 `null`，依赖该字段的调用方无法按原结构读取。
- **建议如何修复**　恢复该字段，并分别校验有、无会话的开始事件。

对照依据为 AC2、AC8；Python `routes/evals.py:317`。

### Minor　F21　图片评测矩阵读取大量无关历史记录

- **文件和位置**　[backend/internal/evals/sessions.go 第 233 行](../backend/internal/evals/sessions.go#L233)
- **问题是什么**　Go 查询会话创建后所有带图片哈希的普通运行，加载到内存后才按当前评测集筛选。Python 在 SQL 中就限定目标哈希。
- **什么情况下触发**　打开较早的图片评测会话，之后已经积累大量无关运行；有进行中单元格时前端每 10 秒刷新。
- **为什么是问题**　数据库读取和内存开销随无关记录增长，可能拖慢矩阵。实际耗时和内存增量尚未测量。
- **建议如何修复**　在 SQL 中按当前集合哈希筛选，保留相同哈希匹配多个文件的逻辑。

对照依据为 AC8；Python `routes/eval_sets.py:301`，Go `internal/evals/sessions.go:237`，前端 `EvalSessionsPage.tsx:289`。

### 六项检查及证据限制

| 检查 | 实际审查内容 |
|---|---|
| A. Correctness | 将模型工具请求、预算阈值、评测事件和设计规范写入条件与 Python 对照，并核对 F6 所有共用入口。 |
| B. Regression | 对照历史目录展开、代理素材 URL、静态缓存、容器前端配置、旧调用方响应字段，以及原有未提交改动的归属。 |
| C. State / Async | 跟踪候选结束或失败、模型流中断和读等待、服务停机、WebSocket 与运行记录收尾、Chromium 重连、评测会话事务。 |
| D. Type / Error Handling | 对照媒体类型、JSON 字符位置、顶层上游错误、无效模型与会话字段显式 null。 |
| E. Performance | 审查素材的条件请求，以及矩阵查询与轮询引起的额外读取；未做性能测量。 |
| F. Maintainability | 核对共享配置、共享请求解析器、逐个特判错误字符串、已有整数用量累计逻辑，以及截图生命周期的状态归属。 |

上轮 Go 普通和竞态各通过 211 项，真实浏览器走通生成、修改和 ZIP 下载。F6 当轮未重建 Compose 镜像，默认 Compose 实测取自 F4/F5 归档。第三方调用使用固定回放。前端 ESLint 的 19 个错误、6 个警告为既有诊断。以上证据支持已执行场景；新增 Finding 的实际发生条件、性能开销和时延留待 Reproduce 核实。[Python 工作区基线](../../STC-Go迁移-Python基线/python-backend-f2e5bbd-a244bfc3.zip) · [F6 复验归档](../../STC-Go迁移-Python基线/Go后端复验-F6-20261127.zip) · [默认 Compose 实测](../../STC-Go迁移-Python基线/Go后端复验-F4-F5-20261127.zip)

下一阶段为 **Reproduce**。F7–F21 尚待用户确认进入核实，最终验收待定。

## Review　最近三批修复的独立增量审查　2026-11-27

用户已指定先复现 F7、F8、F9。前一轮在读取材料后中断，尚未运行复现。随后用户要求子代理审核最近几次修改。三位独立审查者分别对照 F1–F3、F4–F5 和 F6 的修改前后源码及既有验证归档。当前 115 个后端输入文件与 F6 复验哈希一致。本轮未改动功能代码或测试，未运行新的复现。

### 审查结论

原 F1–F6 触发条件的通过结论有既有证据支持。三个修复补丁中未发现新增的 Critical 或 Major 问题。F4/F5 的回归检查有两项 Minor 待核实。

| 修改批次 | 对照结果及边界 |
|---|---|
| F1–F3 | 原对象尾逗号的完整 422 响应、字符位置和评测布尔字段显式 null 有针对性断言。归档中 15 个新增 HTTP 子用例通过，14 组双端对照一致。桌面端到端检查核对编辑后的 HTML 与 PNG。数组尾逗号只检查没有误用对象错误文案；桌面用例未覆盖小屏交互。[增量补丁](../../STC-Go迁移-Python基线/Go后端Fix-F1-F3.patch) |
| F4–F5 | 幂等关闭覆盖 Chromium 分配失败后的重复清理；原生服务在生成结束后收到 SIGTERM，0.11 秒退出并释放端口。默认 Compose 实测包括非 root 用户、Chromium 沙箱和四个候选各一对桌面与移动截图；服务 WebSocket 和截图工具之间的调用由额外归档检查覆盖。[复验证据](../../STC-Go迁移-Python基线/Go后端复验-F4-F5-20261127.zip) |
| F6 | 共享配置先读取显式目录，仅对默认和波浪号路径查主目录。9 个配置子用例通过；macOS 的环境或文件配置、绝对或相对路径四种组合均实际落盘并重启读回。另有 Alpine 原生及两平台命令行记录。Windows 未实测，F6 当轮未重建 Compose。[复验证据](../../STC-Go迁移-Python基线/Go后端复验-F6-20261127.zip) |

### Minor　F22　Compose 截图检查可能将启动中的服务判为失败

- **文件和位置**　[容器检查脚本第 11 行](../scripts/test-compose-preview.sh#L11)
- **问题是什么**　两个能力入口各请求一次；单次超时无法覆盖请求立即被拒绝或重置的情况。
- **什么情况下触发**　刚执行完 `docker compose up -d` 就运行脚本，前端代理仍在启动。
- **为什么是问题**　服务稍后即可正常工作，但此次检查已报告失败。既有归档的外层等待脚本曾记录一次连接重置，随后收到了正常能力响应。本轮没有单独复现仓库脚本误报。
- **建议如何修复**　在有限时限内等待两个入口就绪，再严格检查响应状态和截图能力。

### Minor　F23　测试名称失配可能产生假通过

- **文件和位置**　[容器检查脚本第 28 行](../scripts/test-compose-preview.sh#L28)、[Chromium 子进程测试第 36 行](../backend/internal/preview/chromium_test.go#L36)
- **问题是什么**　两处使用固定测试名称进行筛选，只依据进程退出码判定成功。
- **什么情况下触发**　维护者重命名或移除被筛选的用例，未同步更新调用处的名称。
- **为什么是问题**　Go 1.26.11 的普通测试二进制在未匹配到用例时可以退出 0，可能漏检生命周期或截图回归。历史归档中有目标测试实际运行并通过的记录。
- **建议如何修复**　子进程从当前用例名生成筛选条件；Compose 检查确认指定截图用例实际执行并通过。

### F7、F8、F9 的归属和当前状态

| Finding | 首次 Go 实施中已存在的代码 | 与最近修复的关系 |
|---|---|---|
| F7 | 首次实施补丁第 12772 行已有 `godotenv.Read`。 | F6 只改变插值之后的目录选择顺序；进程变量在 `.env` 中被引用的场景待复现。 |
| F8 | 首次实施补丁第 5607 行已有 `server.Close()`，第 17911 行已有 WebSocket 请求上下文。 | F4 的改动为浏览器清理；在途生成停机后的连接状态及记录终态待复现。 |
| F9 | 首次实施补丁第 20791 行已有按事件 `type` 判错的逻辑，第 10563 行已有使用现存页面收尾的分支。 | 三批修复均未修改模型流解析和候选收尾逻辑；已有部分输出后遇到上游错误的场景待复现。 |

F8/F9 涉及的服务入口、WebSocket 处理、运行记录器、模型流解析器及生成引擎五个源码文件，当前内容与首次 Go 实施逐字节一致。[首次 Go 实施补丁](../../STC-Go迁移-Python基线/Go后端实施.patch)

六类检查覆盖了错误响应、目录选择与截图结果的正确性，旧配置和前端交互回归，浏览器关闭、服务启动及 UI 等待的时序，JSON 类型和子进程退出处理，正常请求与截图路径的开销，以及测试选择器和策略版本的可维护性。下一阶段仍为 **Reproduce**，顺序为 F7、F8、F9。F22、F23 保留为本轮静态 Finding。

## Reproduce　F7、F8、F9　2026-11-27

用户确认先复现 F7、F8、F9，并要求按 Python 与 Go 的实际结果判断交付影响。**三项均已复现，均阻塞按已确认 Spec 验收完整等价迁移。** 本轮只做隔离实验和证据记录，未修改项目功能代码或测试。

环境为 macOS ARM64。Python 从迁移前归档解出，使用项目的 Python 3.12.14 环境；Go 使用 F6 复验构建的 1.26.11 原生服务，二进制 SHA-256 与归档一致，该构建的 115 个后端输入文件与当前工作区一致。每个场景独立配置目录、数据和日志，模型上游仅用本机回环上的固定响应。[证据包：原始 HTTP 结果、WebSocket 事件、模型回放、SQLite 副本和复现脚本](../../STC-Go迁移-Python基线/Go后端复现-F7-F8-F9-20261127.zip)

### F7　沿用含变量的旧数据目录时读不到历史设计规范

- **问题及来源**　独立复审 F7，涉及 AC1 配置兼容和 AC7 历史数据续用。
- **复现条件与步骤**　只在进程环境提供 `HOME`，在 `.env` 中写入 `SCREENSHOT_TO_CODE_DATA_DIR=${HOME}/stc-data`，在该主目录的 `stc-data` 中预置一条设计规范。分别启动两端，调用 `GET /api/design-systems`。另测字面绝对路径，并在两个可能解析到的临时目录放入不同标记，以辨认实际读取位置。
- **预期结果**　两端均应返回用户主目录中的原记录。
- **实际结果与证据**　字面绝对路径下两端均返回同一历史标记。使用变量表达式后，Python 返回 HTTP 200 和该标记；Go 返回 HTTP 200 和空数组。双目录实验中，Python 返回预期主目录的标记，Go 返回另一目录的标记。原始记录始终在磁盘上。本轮没有向系统根目录写入文件。证据见 `evidence/F7.json`。
- **核实结论及证据缺口**　**已复现，阻塞 AC1、AC7。** 已有部署保留原配置升级后，会看不到原本可读的历史数据。其他操作系统、写入权限失败均未在此项实验中验证。

### F8　生成期间停机后仍保留运行中记录

- **问题及来源**　独立复审 F8，涉及 AC5 实时生成和 AC7 运行历史。
- **复现条件与步骤**　开启运行记录，发起一次四候选生成。待客户端从每个候选都收到一段页面文本、历史接口显示四条 `running` 后，向服务发 SIGTERM。两端的本地上游均在信号发出约 1 秒后提供余下的正常响应。观察连接关闭与进程退出，重启同一版本并核对原运行 ID、历史接口和 SQLite。每个实现完整重复两轮。
- **预期结果**　按 Python 在同一时序下的行为，客户端收到服务重启关闭帧；四条运行记录在停机收尾后写入终态，重启后可查。
- **实际结果与证据**　两轮中 Python 均发送 1012 关闭帧；上游放行后进程以 0 退出，每轮四条均为 `completed`，均有完成时间。Go 两轮均在放行前以 0 退出，客户端均未收到关闭帧，报告 1006；每轮四条记录在进程退出后的 SQLite 和重启后的历史接口中仍为 `running`，完成时间均为空。证据见 `evidence/F8-{1,2}-{python,go}.json` 和对应数据库副本。
- **核实结论及证据缺口**　**已复现，阻塞 AC5、AC7。** 已退出的任务在重启后的界面数据源中仍表示正在运行。本次验证的是原生服务收到 SIGTERM，未单独运行开发重载或容器编排重启。

### F9　上游明确报错，截断的页面仍被交付为成功结果

- **问题及来源**　独立复审 F9，涉及 AC4 上游模型流行为和 AC5 候选失败事件。
- **复现条件与步骤**　分别通过真实 `/generate-code` WebSocket 发起四候选生成。正常对照发送一段 HTML、余下内容和完成事件；故障组先发送相同首段，再发送只有顶层 `error` 对象的 SSE 消息并结束流。对照两端收到的模型事件、发给客户端的候选事件、SQLite 状态及落盘 HTML。
- **预期结果**　正常对照四个候选均成功；故障组四个候选均报告上游错误，截断内容不应成为最终产物。
- **实际结果与证据**　正常组两端均四项成功，关闭码 1000，保存相同完整 HTML。故障组输入已逐事件核对一致：Python 发送四条 `variantError`，均带回放中的错误消息，零条 `variantComplete`，关闭码 4332，四条历史为 `failed`，均无最终 HTML。Go 发送四条 `variantComplete`、零条 `variantError`，关闭码 1000，四条历史为 `completed`；四个 `final.html` 均只含首段未闭合 HTML。证据见 `evidence/F9-{normal,error}-{python,go}.json` 和对应数据库副本。
- **核实结论及证据缺口**　**已复现，阻塞 AC4、AC5。** 调用方会收到错误的成功通知，且可读取不完整的交付物。本次直接观察客户端协议和保存文件，未使用真实付费上游或浏览器 UI。

下一阶段为 **Root Cause / 最小修复方案（F7、F8、F9）**，待用户确认。F10–F23 的核实状态不在本次结论内。

## Root Cause / 最小修复方案　F7、F8、F9　2026-11-27

用户已确认进入本阶段。以下结论使用上一阶段的 Python/Go 双端复现、迁移前 Python 源码及其锁定依赖、当前 Go 源码。本阶段只更新分析记录。三项均有独立的失败证据，仍阻塞相关验收项。[双端复现证据包](../../STC-Go迁移-Python基线/Go后端复现-F7-F8-F9-20261127.zip)

### Root Cause

- **F7（配置）**　Go 的 `config.Load` 找到文件后调用 `godotenv.Read`。该版本在解析文件值时只查询之前读到的文件键。若 `HOME` 只在进程环境里，`${HOME}/stc-data` 已被读成 `/stc-data`。随后 `os.LookupEnv` 查询的是完整配置键 `SCREENSHOT_TO_CODE_DATA_DIR`，此时已失去原始引用。Python 的 `load_dotenv(override=False)` 在展开每项引用时也查询进程环境，进程值优先。双目录标记实验确认两个后端确实读取了不同目录。[Go 配置加载](../backend/internal/config/config.go#L32)
- **F8（停机）**　Go 收到信号后调用 `http.Server.Close`，`Serve` 返回即结束主程序。升级后的 WebSocket 由应用负责，主程序没有登记和等待这些生成任务。候选开始时已写入 `running`，必须等生成调用收尾时的 `Recorder.End` 才会落盘终态与完成时间。当前 WebSocket 的读端退出或写失败还会直接取消生成上下文。Python 的 Uvicorn 发出 1012 后等待应用任务，原处理器遇到连接已关闭时跳过发送，已开始的候选仍能正常结束。这解释了相同上游在信号后约一秒完成时，Python 两轮均四项成功，而 Go 均提前退出。[服务入口](../backend/cmd/server/main.go#L65) · [WebSocket 读写与取消](../backend/internal/httpapi/generate.go#L22) · [终态写入](../backend/internal/storage/recorder.go#L300)
- **F9（模型流）**　Python 锁定版本的 OpenAI SDK 在普通 SSE 消息的顶层发现非空错误时就抛出异常。Go 的公共流解析器只拦截 `type == "error"`，没有 `type` 的顶层错误落入 OpenAI 适配器后被忽略。随后的 EOF 正常返回，引擎收到成功结果，便可用已有文件或累计文本生成最终 HTML。故障回放中的四个截断文件和四条成功事件均由这条路径产生。[SSE 分派](../backend/internal/providers/session.go#L141) · [OpenAI 事件解析](../backend/internal/providers/openai.go#L100) · [引擎完成分支](../backend/internal/agent/engine.go#L230)

### 影响范围

| 项目 | 受影响路径与已观察结果 | 验收项 |
| --- | --- | --- |
| F7 | 旧部署保留含进程变量引用的目录配置时，历史设计规范接口可以返回 200 却读到另一目录；原数据仍在。共用配置加载器的命令也会读取其解析结果。 | AC1、AC7 |
| F8 | 原生服务收到 SIGTERM 时，客户端报告 1006，重启后每轮四条记录仍为 `running`、完成时间为空。开发启动器另有三秒强杀子进程的路径；此前双端实测仅覆盖原生服务。 | AC5、AC7 |
| F9 | OpenAI 兼容上游在 HTTP 200 流中先发送部分结果再发送顶层错误。错误候选会被前端与历史记录认定成功。正常流对照两端相同。 | AC4、AC5 |

### 最小修复方案（文件、逻辑及必要性）

1. **F7**　在 `internal/config/config.go` 的读文件边界获取保留顺序、尚未插值的键值，再按 Python 规则一次展开。引用依次查进程环境和此前的文件绑定，区分已设置为空、缺失及默认表达式。沿用现有最近文件选择、整个配置键的进程覆盖和 F6 的按需主目录查询。方案只在配置包内处理，不向进程环境回写值。
2. **F8**　在 `internal/httpapi/generate.go` 和 `server.go` 登记当前服务的生成连接和处理任务，覆盖等待首条请求的连接。停机时封闭登记入口，给已连接客户端发送一次 1012，释放等待首包的读操作。对已开始的任务停止向已关闭连接写消息，并区分服务主动关闭与客户端主动取消。前者让已有候选继续，后者沿用原有取消行为。在 `cmd/server/main.go` 协调 HTTP 停机与生成任务收尾，待候选写完终态后才释放数据库和浏览器。单独换成 `http.Server.Shutdown` 无法等待升级连接。
   
   原生服务首个停机信号沿用 Python 默认策略，等待正常收尾；再次明确要求停止时才取消仍在运行的候选并等其记录失败。开发启动器 `cmd/dev/main.go` 现有三秒宽限到期时，先请求子进程取消并留出写入终态的时间，再以强杀作最后兜底。强制杀死整个进程时无法承诺落盘。本方案处理本次停机中的任务，不批量改写升级前遗留的 `running` 记录。
3. **F9**　在 `internal/providers/openai.go` 的事件处理入口识别带顶层错误的无类型消息，发现非空错误对象时立即返回错误。有有效字符串消息时原样上报，否则采用 Python SDK 的通用流错误文案。复用引擎现有错误通道、候选失败事件与记录器；其他供应商和正常流结束规则沿用现状。

### 回归测试方法

- **F7**　在 `internal/config/config_test.go` 覆盖进程独有变量、进程与文件同名、前序文件变量、显式空值、缺失与默认值，以及已有 F6 的字面路径用例。复跑双目录标记实验，要求两端的 `GET /api/design-systems` 返回同一条原目录记录；仅断言 HTTP 200 不足以验收。
- **F8**　在 `internal/httpapi/generate_test.go` 和原生服务停机测试中，通过可控上游等待四个候选均已输出且已记为 `running` 后发 SIGTERM。客户端收到 1012 后再放行上游；要求进程此后正常退出，重启后四条均为 `completed` 且有完成时间。另测空闲连接、客户端 4333 或断连、再次要求停止时的取消落盘、开发启动器三秒路径及无浏览器停机。并发用例在 Verify 运行竞态检测。
- **F9**　在 `internal/providers/replay_test.go` 回放“部分 HTML → 无类型顶层错误 → EOF”，核对原始错误文案，并覆盖无可用消息的错误对象。经真实 WebSocket 对照正常、四项全错和部分候选失败三组。全错须有四个 `variantError`、零个 `variantComplete`、关闭码 4332、四条 `failed` 且均无 `final.html`；正常组仍返回完整 HTML 和 1000，混合组的成功候选正常交付。

本阶段未修改功能代码或测试，未执行修复后的验证。下一阶段为 **Fix（F7、F8、F9）**，待用户确认。

## Fix　F7、F8、F9　2026-11-27

用户已确认按上述方案修复。以下记录对应本轮增量，基点为 F7–F9 根因分析结束时的工作区。

### 修改了哪些文件、每个文件修改了什么

| 项目 | 文件 | 实际修改 |
| --- | --- | --- |
| F7 | [config.go](../backend/internal/config/config.go)、[dotenv.go](../backend/internal/config/dotenv.go)（新增） | `Load` 沿用最近的配置文件及进程覆盖规则。新增的读取器按文件顺序解析原始键值，插值时按进程、前序文件绑定、默认值取值，区分未设置与显式空值。 |
| F7 | [go.mod](../backend/go.mod)、[go.sum](../backend/go.sum) | 删除已无调用方的 `godotenv` 直接依赖及校验记录。 |
| F7 | [config_test.go](../backend/internal/config/config_test.go) | 增加变量数据目录和带引号配置的回归用例。 |
| F8 | [httpapi/server.go](../backend/internal/httpapi/server.go)、[httpapi/generate.go](../backend/internal/httpapi/generate.go) | 路由实例持有生成任务的登记和等待状态；升级前登记、停机时关闭登记，发送 1012 并解除连接读等待，已开始的候选可继续收尾。普通断连和客户端 4333 继续取消生成。 |
| F8 | [cmd/server/main.go](../backend/cmd/server/main.go) | 首个停机信号启动 HTTP 关闭并等待生成任务完成，随后释放数据库和浏览器。第二个信号请求仍在执行的候选取消，等待其写入终态。 |
| F8 | [cmd/dev/main.go](../backend/cmd/dev/main.go)、[child_unix.go](../backend/cmd/dev/child_unix.go)（新增）、[child_other.go](../backend/cmd/dev/child_other.go)（新增） | 开发启动器先给子进程原有三秒收尾时间，再发第二次中断，另留三秒用于取消和落盘，超时后强杀。Unix 子服务单独使用进程组，避免一次终端 Ctrl-C 被终端和启动器各发给子进程一次；其他平台沿用默认启动属性。 |
| F8 | [shutdown_test.go](../backend/cmd/server/shutdown_test.go)（新增）、[stop_unix_test.go](../backend/cmd/dev/stop_unix_test.go)（新增） | 分别补充原生服务进程信号与重启历史测试、开发启动器二次中断测试。 |
| F8、F9 | [generate_test.go](../backend/internal/httpapi/generate_test.go) | 补充停机时等待首包、关闭后拒绝新连接、客户端断开，以及模型流成功、全错和部分失败的 WebSocket 回归。 |
| F9 | [openai.go](../backend/internal/providers/openai.go)、[replay_test.go](../backend/internal/providers/replay_test.go) | OpenAI 适配器在无类型事件中遇到非空顶层错误对象时返回上游消息；消息缺失或类型无效时使用 Python SDK 的通用流错误文案。回放用例覆盖错误在部分输出后的 EOF 边界。 |
| 阶段记录 | 本文 | 追加本节并记录待复验状态。 |

### 补充了哪些回归测试

- **F7**　测试进程独有的 `HOME`、进程与文件同名、前序与后序文件键、缺失和默认值、显式空值、只展开一次、无进程环境写入，以及引号、多行和注释。保留原有 F6 路径用例。
- **F8**　测试以真实子进程运行服务监听器。四个候选均有输出且历史为 `running` 后发 SIGTERM，客户端须先收到 1012。放行上游后，在新进程用原目录查询四个原运行 ID，要求 `completed` 及完成时间；另一组保持上游等待并发送第二个信号，要求四条均为 `failed` 且有完成时间。另测无首包、停机后禁止新升级、4333、直接断连和开发启动器的三秒宽限路径。
- **F9**　测试上游已输出部分 HTML 后发出顶层错误、有无可用消息，以及空错误对象和 `null` 对照。WebSocket 用例要求全错组四条 `variantError`、关闭码 4332、四条失败历史且无最终 HTML，正常和混合组另核对成功事件、关闭码 1000 和最终文件内容。

### 是否存在未完成项

本阶段实现与回归用例已写入。构建、测试、竞态检测和双端复验均待 **Verify** 执行，三个 Finding 的关闭状态待复验和独立复审确认。已有历史中的旧 `running` 记录不在此轮修复范围内。

### 可审阅 diff

[相对本轮 Fix 开始前的完整增量，含新增文件和本节记录](../../STC-Go迁移-Python基线/Go后端Fix-F7-F8-F9.patch)

下一阶段为 **Verify（F7、F8、F9）**，待用户确认。

## Verify　F7、F8、F9 修复后复验　2026-11-27

用户确认按已定方案复验。**F7、F8、F9 的专项验收均为 PASS。** 以 120 个当前后端输入文件的隔离副本构建 Go 1.26.11；从迁移前归档重新解出 Python 代码，使用 Python 3.12.14 在同一台 macOS ARM64 主机实际运行两端。各场景分别使用临时数据目录和本机固定上游。已核对源码哈希、修复补丁、两端的原始输出及 13 份 SQLite 副本。[本轮证据包](../../STC-Go迁移-Python基线/Go后端复验-F7-F8-F9-20261127.zip)

### Acceptance Criteria

以下状态针对本轮验收内容。完整迁移的其余验收结果见前序 Verify 记录。

| AC | 本轮结果 | 验证依据 |
| --- | --- | --- |
| AC1　独立运行与旧配置启动 | PASS（F7） | 用字面路径、仅进程提供 `HOME` 的变量路径、带两套不同标记的路径分别启动两端。6 次请求均为 HTTP 200，Python 与 Go 均返回 `legacy-home-marker`，完整设计规范对象逐字段一致。 |
| AC2　接口协议 | N/A（全路由双端矩阵） | 本轮实际调用设计规范、历史和生成入口；全量 Go 测试也已执行。此次未重跑全部 HTTP 路由的 Python 对照。 |
| AC3　输入与提示词 | N/A（专项） | 固定文字输入驱动双端生成，输入模式及提示词矩阵没有纳入本轮双端对照。 |
| AC4　模型流错误 | PASS（F9） | 两端收到相同回放，均识别部分 HTML 之后无 `type` 的顶层错误对象，客户端收到相同的上游错误原文。 |
| AC5　实时生成、停机和候选失败 | PASS（F8、F9） | F8 原生 SIGTERM 各跑两轮。每轮两端都从四个候选收到了部分输出，先收到 1012 关闭帧，再释放上游；进程均以 0 退出。F9 的正常、全错、混合三组中，同一候选内部的事件字段、顺序、错误消息、最终 HTML 和关闭码相符。全错组关闭码 4332、四条失败事件、零份最终文件；混合组关闭码 1000，索引 0、2 成功，1、3 失败。 |
| AC6　工具、截图与导出 | N/A（专项） | Go 全量测试中的 Chromium 不可用收尾及正常视口用例通过；本轮未重跑工具、截图和导出的双端矩阵。 |
| AC7　历史数据及运行终态 | PASS（F7、F8） | F7 的原目录记录保留。F8 正常停机后，退出时 SQLite 和新进程历史接口均显示同一批四个原运行 ID，全部为 `completed` 且完成时间非空。上游持续等待、再发 SIGINT 时，Python 与 Go 都写入四条 `failed` 并以 0 退出。历史诊断文案差异见下。 |
| AC8　评测与命令 | N/A（专项） | 五个 Go 命令均已构建；本轮未重跑双端评测命令输出对照。 |
| AC9　回归与端到端 | PASS（后端回归）；NOT RUN（浏览器端到端） | Go 全量普通及竞态测试各通过 230 项，36 项定向测试通过。双端使用真实 HTTP 和 WebSocket。前端页面、Compose 和真实付费模型不在本次复验范围。 |

**历史诊断文案的实测差异。** F9 的 `variantError.value` 逐字一致。运行历史的 `error` 字段中，Python 在原消息前加 `openai.APIError: `，Go 保存上游原文。F8 二次停止的历史诊断分别为 `asyncio.exceptions.CancelledError` 和 `context canceled`。通过结论覆盖已确认的候选事件、状态、终态时间及文件；历史错误文案仍有这两处可观察差异。

### 检查汇总

| 检查 | 结果及依据 |
| --- | --- |
| Type Check | PASS。Go 1.26.11 在只读模块模式执行 `go build ./...`，退出 0。 |
| Lint | PASS。`go vet ./...` 退出 0。 |
| Existing Tests | PASS。`go test -json -count=1 ./...` 和 `go test -race -json -count=1 ./...` 均退出 0，各通过 230 项（含子测试）。两轮各有一个专用于派生子进程的入口在顶层按设计跳过；父用例实际启动子进程并通过。首次受限沙箱执行被禁止绑定回环端口，随后在允许回环的临时副本完整重跑。 |
| 与本次需求相关的测试 | PASS。36 项 Go 定向测试（含子测试）通过；双端实跑、命令状态及输入核对共 37 项断言通过。正常组两端各有四份相同的完整 HTML；全错组各零份，混合组各两份。 |
| Edge Cases | PASS。覆盖进程空值、变量优先级、缺失及默认值、引号与多行配置、无首包、4333 客户端取消、直接断连、第二次停止信号和无浏览器收尾。Go 开发启动器实测在上游保持等待时约 3.21 秒退出，退出码 0，重启后四条均为 `failed` 且有完成时间。 |
| Build | PASS。macOS ARM64 原生及 Linux ARM64 静态交叉构建各产出 server、dev、run-evals、image-evals、asset-benchmark 五个二进制。本轮双端运行环境为 macOS。 |

本轮未修改功能代码及测试。下一阶段为 **Review（F7、F8、F9 独立只读复审）**，待用户确认。

## Review　F7、F8、F9 独立只读复审　2026-11-27

三位独立审查者分别检查了配置、停机与模型流、历史错误契约。输入包含审查开始时的完整工作区差异（337 个文件段，含 125 个未跟踪文件）、本轮 17 个文件的增量补丁、原 Python 源码及锁定依赖、已确认的 Spec 和双端复验证据。归档所列 120 个后端输入与当前源码逐一匹配，补丁哈希一致，37 项复验断言通过。本阶段只读核查源码与既有证据，未运行应用或测试。[修复补丁](../../STC-Go迁移-Python基线/Go后端Fix-F7-F8-F9.patch) · [复验证据包](../../STC-Go迁移-Python基线/Go后端复验-F7-F8-F9-20261127.zip)

**交付判断。** F7 的旧路径读取、F8 的在途 WebSocket 停机和 F9 的上游报错误报成功，按各自已复现的触发条件均通过。两处历史错误文案都是已实测的 Minor 兼容差异，阻塞按当前 Spec 无保留签收“完整等价”。需求第 1 条要求保持前端使用的错误信息，等价口径包含错误与持久化结果，已确认的例外没有包含这两处文案。要解除这两项签收限制，可对齐新记录的错误表示，或由用户明确接受这两个具体例外。[需求第 1 条](#requirements) · [等价口径](#constraints)

### Minor　F8 二次停止的历史诊断

- **文件和位置**　[recorder.go 第 313 行](../backend/internal/storage/recorder.go#L313)、[AgentRunsPage.tsx 第 432 行](../frontend/src/components/evals/AgentRunsPage.tsx#L432)。
- **问题是什么**　Python 保存 `asyncio.exceptions.CancelledError`，Go 保存 `context canceled`。两个值均经历史接口返回，用户展开诊断即可看到。
- **什么情况下触发**　在四个候选已开始、上游仍在等待时，先发 SIGTERM，客户端收到 1012 后再发 SIGINT。
- **为什么是问题**　归档显示两端均以 0 退出，四条原记录均为 `failed` 且有完成时间。按状态呈现的失败标题相同；选择相同历史记录时，诊断原文不同。本仓库未发现按这两个字符串决定候选状态、重试或导出的分支。
- **建议如何修复**　如保留现行契约，对已确认的二次停机取消原因在记录边界生成 Python 兼容的历史文本，沿用现有客户端事件与终态。归档已包含两端实测，无需重做来确认差异存在。

### Minor　F9 历史诊断缺少异常类型前缀

- **文件和位置**　[openai.go 第 103 行](../backend/internal/providers/openai.go#L103)、[recorder.go 第 313 行](../backend/internal/storage/recorder.go#L313)、[service-messages.ts 第 33 行](../frontend/src/lib/service-messages.ts#L33)。
- **问题是什么**　在已复现的无类型顶层非空错误对象场景中，Python 历史值带有 `openai.APIError: `，Go 仅保存上游消息。
- **什么情况下触发**　OpenAI 兼容上游在部分 HTML 后发送错误，随后查看失败候选的历史详情或时间线。
- **为什么是问题**　全错、混合回放中的 WebSocket 消息、关闭码、候选终态和最终 HTML 均与 Python 一致。固定回放的两种历史值都显示通用中文摘要，展开后可见差异。另据静态映射，如果上游原文恰为 `Invalid JSON tool arguments`，Go 历史值能命中整串匹配而 Python 带前缀的值会用通用摘要，因此其他输入还可能影响摘要。此后一个输入未实跑。[时间线原文](../frontend/src/components/evals/agent-run-timeline.tsx#L410)
- **建议如何修复**　将该类错误的类型保留到记录边界，按 Python 格式生成历史值；实时 `variantError` 继续提供原始上游消息。

### Major　普通 HTTP 评测收到二次停机信号后的行为待核实

- **文件和位置**　[服务停机协调](../backend/cmd/server/main.go#L84)、[评测入口](../backend/internal/httpapi/evals.go#L93)、[开发启动器宽限](../backend/cmd/dev/main.go#L48)。
- **问题是什么**　首次信号启动等待普通 HTTP 请求结束的 `Shutdown(context.Background())`；第二次信号取消 WebSocket 生成上下文，普通 HTTP 评测继续使用请求自己的上下文。
- **什么情况下触发**　原生服务通过 `/run_evals` 或 `/run_evals_stream` 运行一个较长的评测，客户端仍连接，此时连续请求停机。
- **为什么是问题**　按源码，有限长评测可能把退出推迟至自然结束；在开发启动器下，若超过两段三秒宽限，子进程可能在评测记录收尾前被强杀。原 Uvicorn 收到第二次 SIGINT 会停止等待全部应用任务。现有 F8 实测仅覆盖生成 WebSocket 与短 HTTP 查询，此项是静态 Finding，尚未证实本场景会遗留运行中记录。
- **建议如何修复**　先用有限时长的同一评测对照两端二次停止后的退出时点与重启记录；若确认，再让第二次停止能通知活跃 HTTP 评测并等待其记录收尾。

### Minor　旧配置使用不换行空格分隔行尾注释时可能选错目录

- **文件和位置**　[dotenv.go 第 14 行](../backend/internal/config/dotenv.go#L14)、[第 94 行](../backend/internal/config/dotenv.go#L94)。
- **问题是什么**　新的未加引号值解析仅识别普通空格或制表符之后的行尾注释。Python 基线及替换前的 Go 解析器也识别 U+00A0。
- **什么情况下触发**　旧文件中未加引号的数据目录后，用不换行空格再接 `#` 和注释。原 F7 的六次 HTTP 请求均未包含该字符。
- **为什么是问题**　根据源码，这种配置会把注释拼入目录名，可能看不到旧记录。目前没有此输入的双端实测或现有部署受影响的证据。
- **建议如何修复**　先复用双目录标记核实该输入；若确认，在解析行尾注释时对齐基线的空白规则。

### 六类检查

| 检查 | 实际核查 |
| --- | --- |
| A. Correctness | 核对 F7 三组目录标记、F8 两轮自然收尾及再次停止、F9 正常/全错/混合组的事件、状态与产物；与既有验收项相符。 |
| B. Regression | 追踪新增解析器的注释边界、普通 HTTP 评测停机、历史列表和详情返回、前端原文及中文映射；观察结果与静态风险如上。 |
| C. State / Async | 核对 WebSocket 登记封闭与等待、1012 和读写后的取消、记录器写入终态后资源释放、开发启动器二次信号；普通 HTTP 上下文仍需专项核实。 |
| D. Type / Error Handling | 核对缺失和显式空配置、OpenAI 无类型错误对象、非字符串消息兜底，以及同一个错误从流事件到数据库和时间线的不同表示。 |
| E. Performance | 配置只在加载时解析；停机回调按活跃连接登记；解析错误在收到错误事件时返回。普通 HTTP 停机的等待时间取决于请求是否完成。 |
| F. Maintainability | 配置优先级集中在配置包；生成终态由现有记录器写入；前端有统一消息映射。若需兼容历史原文，适合在记录边界处理，避免牵动实时协议。 |

**范围与确认状态。** 固定回放、SQLite 和工作区源码可审计，前端行为按调用链核查，本阶段未做新的浏览器实测。外部历史 API 消费者未知。F10–F23 的状态沿用原记录。下一阶段为 **Reproduce（优先核实普通 HTTP 长评测停机，再核实配置注释边界）**，待用户确认。两处历史文案已有双端证据。

## Reproduce　普通 HTTP 长评测停机与配置行尾注释　2026-11-27

**本轮确认两个交付阻塞：开发启动器停机使普通 HTTP 评测遗留 `running` 记录；旧配置使用 U+00A0 分隔行尾注释时，Go 读取了另一目录。原生服务的二次停机在本次有限上游条件下没有复现 Python/Go 行为差异。**

在 macOS ARM64 上实际运行归档 Python 3.12.14/Uvicorn 0.25.0、Go 1.26.11 原生服务及两端各自的开发启动器。Go 原生二进制和开发启动器哈希均与前轮 Verify 产物相同，120 个后端输入与当前工作区一致。所有请求、密钥、数据目录与模型回放均为本地测试专用。本轮只执行复现和归档，没有修改功能代码或测试。[20 次评测、4 次设计规范读取的原始 HTTP 结果、时序、日志、SQLite 备份及标记文件](../../STC-Go迁移-Python基线/Go后端复现-HTTP评测停机与配置注释-20261127.zip)

### 普通 HTTP 长评测二次停机

- **问题及来源**　独立复审提出，活跃的普通 HTTP 评测可能影响二次停机，开发启动器下还可能丢失评测终态。核实范围为 `POST /run_evals` 和 `POST /run_evals_stream`，涉及 AC1、AC7、AC8。
- **复现条件与步骤**　两端提交相同的一张 PNG、一个模型和一个评测任务，保持客户端连接。待上游已发送首段、历史接口已显示唯一的 `running` 记录后，向原生服务发 SIGTERM。确认监听已关闭、原任务及客户端仍在，再于首个信号后约 0.45 秒发 SIGINT。在首个信号后约 4.5 秒放行可正常完成的上游。每端、每个路由各重复两轮；两个路由另有无中途信号和仅发 SIGTERM 的对照。开发启动器对照分别使用 Python `start.py` 和 Go `dev`，向启动器发一次 SIGTERM，由其自行管理子进程，上游在约 8.5 秒放行。每次都对照退出时 SQLite 和同一实现以原目录重启后的历史接口、原运行 ID、完成时间与 HTML。
- **预期结果**　以同条件 Python 实测为准，比较上游放行与进程退出的先后，以及原记录的最终状态和可用产物。
- **实际结果与证据**　20 次评测的原始记录、信号时刻和输出见证据包 `summary.json`、`evidence/`、`db/`。各 SQLite 备份均通过完整性检查，退出后和重启后读到相同的原运行 ID 与状态。

| 入口与时点 | Python | Go | 重启后结果 |
| --- | --- | --- | --- |
| 原生 `/run_evals`，从第二次信号到退出 | 两轮为 4.571、4.486 秒 | 两轮为 4.440、4.449 秒 | 两端均在上游完成后以 0 退出，原记录 `completed`、有完成时间和 HTML。 |
| 原生 `/run_evals_stream`，从第二次信号到退出 | 4.558、4.444 秒 | 4.547、4.478 秒 | 两端同样完成并持久化。无信号与单信号对照也都完成。 |
| 开发启动器 `/run_evals`，从通知启动器到退出 | 8.967 秒，客户端 HTTP 200 | 6.018 秒，客户端未收到响应便断开 | Python 原记录 `completed` 且有 HTML；Go 原记录仍为 `running`、完成时间为空、无评测 HTML。 |
| 开发启动器 `/run_evals_stream`，同一计时口径 | 8.943 秒，收到 `task_complete` 与 `complete` | 6.020 秒，HTTP 200，仅收到 `start` 与 `model_start` | Python 与 Go 的记录和文件分别同上一行。两端启动器本身退出码均为 0。 |

- **核实结论及证据缺口**　**开发启动器场景已复现，阻塞交付。** 进程退出后，一个已经中断的评测仍显示运行中，且失去 Python 可交付的结果。原生服务的两种入口均未复现“Go 与 Python 二次停机语义不同”的推断，不据此阻塞。测试覆盖健康、有限时长的上游；未单独观测操作系统最终发给 Go 子进程的信号编号，不能仅凭父进程退出码断言子进程正常收尾。

### 不换行空格分隔配置行尾注释

- **问题及来源**　独立复审提出，旧 `.env` 中未加引号的目录值与行尾注释用不换行空格分隔时，Go 可能读错数据目录，涉及 AC1、AC7。
- **复现条件与步骤**　让两个后端读取字节相同的配置行，分别以普通空格（U+0020，十六进制 `20`）和不换行空格（U+00A0，UTF-8 `C2 A0`）分隔目录与 `# history`。在原目录和名称包含“不换行空格 + `# history`”的另一目录各放入唯一标记；进程环境不覆盖此配置。通过 `GET /api/design-systems` 实际读取。
- **预期结果**　两种分隔符下都返回 Python 读取的原目录记录。
- **实际结果与证据**　四次请求均为 HTTP 200。普通空格下两端均返回 `original-directory`。不换行空格下 Python 返回 `original-directory`，Go 返回 `comment-in-directory`，即实际打开了名称包含注释的目录。两个原始标记文件内容完整。配置原始字节、请求结果与标记文件均在证据包。
- **核实结论及证据缺口**　**已复现，阻塞完整兼容交付。** 触发范围限此处实测的旧配置写法，已证明能返回另一目录的数据；现网使用这种写法的比例未知。

下一阶段为 **Root Cause / 最小修复方案（开发启动器的 HTTP 评测收尾、U+00A0 注释目录兼容）**，待用户确认。两处历史诊断文案沿用上轮 Review 结论。

## Root Cause / 最小修复方案　开发启动器停机与配置注释　2026-11-27

用户已确认进入 RC。本节对照上一阶段的双端实测和对应版本的源码。两项均阻塞完整替换，Fix 待确认。[复现时序、重启记录和目录标记](../../STC-Go迁移-Python基线/Go后端复现-HTTP评测停机与配置注释-20261127.zip)

### Root Cause

1. **开发启动器提前结束了仍能正常完成的评测。** Go 的 `stopChild` 向子进程发两次中断，每次最多等三秒，随后直接 `Kill` 并回收。服务端首个中断会等待活跃 HTTP 请求，第二个中断取消已登记的 WebSocket 生成任务。两个 HTTP 评测入口都使用请求自身的上下文，仍可继续等待上游。记录器启动时已插入 `running`，生成返回时才由延迟调用的 `Recorder.End` 写入终态和完成时间。开发启动器的六秒上限截断了这段收尾。Python 开发启动器委托 Uvicorn 通知子进程并 `join` 等待退出。上游约第 8.5 秒放行，两条路由的 Python 启动器分别在 8.967、8.943 秒退出，原记录均完成且有 HTML。Go 在 6.018、6.020 秒退出，原记录重启后仍为 `running` 且无 HTML。强杀调用由源码定位，复现包记录了进程时点，未直接追踪内核信号。[Go 开发启动器](../backend/cmd/dev/main.go) · [原生服务停机](../backend/cmd/server/main.go) · [HTTP 评测上下文](../backend/internal/httpapi/evals.go) · [记录收尾调用](../backend/internal/agent/engine.go) · [记录器](../backend/internal/storage/recorder.go)
2. **未加引号的值使用了不同的注释分隔规则。** Python 的 python-dotenv 用 Unicode 空白匹配 `#` 前的分隔符。Go 的 `unquotedComment` 只匹配普通空格和制表符，因此将夹在目录和 `# history` 之间的 U+00A0 及其后文字都保留在值中。末尾的 `TrimSpace` 无法移除值中间的字符。随后服务按这个值拼接 `design-systems.json`。四次请求都返回 HTTP 200，只有 Go 的 U+00A0 用例读到了另一目录的标记。[配置解析](../backend/internal/config/dotenv.go) · [目录使用处](../backend/internal/config/config.go)

### 影响范围

- 停机缺陷已证实影响通过开发启动器运行的 `POST /run_evals` 和 `POST /run_evals_stream`。普通请求断开，流式请求虽已返回 200，也收不到完成事件。原生服务同条件下，两次停机信号后均等到了上游完成。源码热重载也调用同一收尾函数，这是方案涉及的共用路径，尚无同条件热重载实测。
- 配置缺陷位于所有未加引号的 `.env` 值共用的解析分支。本轮实际证实 `SCREENSHOT_TO_CODE_DATA_DIR` 读错目录，原文件仍在。无此写法的部署无需迁移数据。

### 最小修复方案

1. 修改 `backend/cmd/dev/main.go` 的信号接收和 `stopChild`。首次通知子服务正常停机，三秒后仍在则保留第二次子进程中断，让 WebSocket 完成既有的取消和落盘。随后等待现有 `done` 回报子进程退出，取消六秒无条件强杀。把操作者在停机期间再次发送给**启动器**的停止信号接成显式强停，强停后同样回收子进程。区分自动发给子进程的第二次中断与操作者的第二次请求。平台无法递送温和中断时保留强停兜底。热重载沿用同一收尾函数，旧子进程退出后才能启动新子进程；等待中若已要求关闭启动器，则结束监听。这样可复用 HTTP 请求、记录器和数据库的现有收尾路径。代价是上游一直不返回时，一次普通停机会持续等待，操作者可再次要求强停；强停不能保证写入终态。
2. 修改 `backend/internal/config/dotenv.go` 中未加引号值的行尾注释匹配规则，在该处按 python-dotenv 的单行空白规则识别 `#` 前的分隔符，覆盖 U+00A0。Go 正则的 `\s` 单独使用只覆盖 ASCII。保留现有引号、插值和环境优先级分支，值中间的空格以及紧贴文字的 `#` 仍是值的一部分。目录拼接和原数据可直接沿用。

### 回归测试方法

1. 在 `backend/cmd/dev/stop_unix_test.go` 增加受控子进程用例，确认第二次自动中断后越过原强杀时点仍可正常退出，并检查显式强停后能够回收子进程。保留既有二次中断清理用例。对共用的热重载路径检查旧子进程与新子进程启动顺序，以及等待中关闭启动器的行为。
2. 重放 Python/Go 开发启动器的两条 HTTP 路由，上游仍在第 8.5 秒放行。断言单次停机后启动器等待上游，普通请求返回完整 HTTP 200，流式请求收到 `task_complete` 和 `complete`。重启后核对同一运行 ID 在 SQLite 和历史接口均为 `completed`，有完成时间且 HTML 内容完整。保留原生双信号 HTTP 对照，以及开发启动器下 WebSocket 关闭码 1012、二次中断取消和终态落盘的对照。
3. 在 `backend/internal/config/config_test.go` 覆盖普通空格、制表符和 U+00A0 分隔注释，以及直接连接的 `#`、引号内的 U+00A0 和 `#`、值中间没有注释的 U+00A0。通过双端 `GET /api/design-systems` 重读两个目录的不同标记，以实际返回 `original-directory` 为通过条件。复跑已有变量展开与优先级用例。

本轮只记录分析与方案，功能代码、测试和历史数据均未修改。下一阶段为 **Fix（仅以上两项）**，待用户确认。

## Fix　开发启动器停机与配置注释　2026-11-27

用户已确认按上一节方案实施。本轮完成两项修改，修复后的 Python/Go 对照结果待 Verify。

### 修改了哪些文件、每个文件修改了什么

| 文件 | 本轮改动 |
| --- | --- |
| [backend/cmd/dev/main.go](../backend/cmd/dev/main.go) | 启动器首次收到停止请求时取消构建并通知服务收尾。三秒后子服务若仍在运行，启动器再发一次中断，让 WebSocket 任务可以取消；随后等待子进程退出。操作者再次通知启动器，或平台无法递送中断时，才强停并等待回收子进程。热重载先等待旧进程，若期间已要求停机便退出。 |
| [backend/cmd/dev/stop_unix_test.go](../backend/cmd/dev/stop_unix_test.go) | 用受控子进程区分自动二次中断、慢任务完成和显式强停。用临时构建目录测试热重载及等待期间关闭启动器的顺序。 |
| [backend/internal/config/dotenv.go](../backend/internal/config/dotenv.go) | 对未加引号的单行值，按 Python 的 Unicode 空白集合识别行尾注释分隔符，包括 U+00A0；沿用既有引号、变量展开和目录加载路径。 |
| [backend/internal/config/config_test.go](../backend/internal/config/config_test.go) | 在真正读取 `.env` 的 `Load` 测试中增加八种目录值写法，逐项断言最终的 `DesignFile` 路径。 |
| 本文 | 记录本次 Fix、待复验项和相对本轮修改前的增量差异。 |

### 补充了哪些回归测试

- 子服务收到第二次中断后，既可立即写入收尾标记，也可在超过旧强杀时点后获准完成；另一个用例在子服务仍被阻塞时显式强停，检查它被回收及其退出信号。
- 热重载测试让旧进程延迟退出，检查它写出结束事件后才启动下一实例。下一次重载收尾期间向启动器发一次停止请求，检查当前实例仍有机会写完并退出，且不尝试启动已构建的第三个实例。
- 目录配置测试覆盖普通空格、制表符、U+00A0、混合 Unicode 空白、与文字紧贴的 `#`、目录名中间的 U+00A0，以及单引号和双引号内含 U+00A0 和 `#` 的目录。

### 是否存在未完成项

方案内实施项无。已整理 Go 格式，尚未执行构建、测试或双端复验。下一阶段需对照约 8.5 秒放行上游的两条 HTTP 评测路由、重启后的原记录与 HTML、WebSocket 停机，以及设计规范接口实际返回的目录标记。上游一直不返回时，一次普通停机会继续等待；显式强停可能打断记录写入。

### 可审阅 diff

[本轮增量补丁（两个实现文件、两个测试文件与本节记录）](../../STC-Go迁移-Python基线/Go后端Fix-HTTP评测停机与配置注释.patch)

下一阶段为 **Verify（仅以上两项及已确定的回归对照）**，待用户确认。

## Verify　开发启动器停机与配置注释　2026-11-27

**两项修复在已确认的复现条件下均为 PASS。** 归档 Python 3.12.14/Uvicorn 0.25.0 与从当前源码构建的 Go 1.26.11 在 macOS ARM64 上运行。核对了 120 个 Go 构建和测试输入的摘要，较复现阶段仅四个已批准的源码和测试文件有变化。两端使用相同的合成图片、回环模型回放和独立运行目录。所有本轮判断限于下面标出的验收范围。[原始请求、信号时序、运行 ID、SQLite 备份、HTML、目录标记与检查日志](../../STC-Go迁移-Python基线/Go后端复验-HTTP评测停机与配置注释-20261127.zip)

| 验收项 | 结果 | 验证依据 |
| --- | --- | --- |
| AC1 本地启动器运行和停机 | PASS（本轮范围） | Python `start.py`、Go `cmd/dev` 各收到一次 SIGTERM。约第 8.5 秒放行上游时四个启动器均仍在运行，随后均以 0 退出。具体时点见下表。 |
| AC2 全量接口协议 | N/A | 本轮仅实测涉及的评测、历史及配置接口，未重跑全接口矩阵。 |
| AC3 输入与提示词 | N/A | 本轮使用同一固定输入，未涉及提示词变更。 |
| AC4 模型、用量与预算 | N/A | 本轮使用回环上游模拟成功响应。 |
| AC5 开发启动器 WebSocket 停机回归 | PASS（本轮范围） | Go 客户端收到 1012，保持上游阻塞时，启动器在 3.243 秒后正常退出。重启后四条原候选记录均为 `failed` 且有完成时间。 |
| AC6 工具、截图与导出 | N/A | 本轮两项修改均未涉及这些功能。 |
| AC7 原运行记录、HTML 与旧配置的目录读取 | PASS（本轮范围） | 退出前已取得 `running` 的原 ID。停机后的 SQLite 备份、重启后的 SQLite、历史列表和按原 ID 查询的详情均对应同一条 `completed` 记录且有完成时间。原 ID 输出接口、两个历史 HTML 及评测结果文件均与上游完整内容逐字节一致。两种分隔符、两种实现共四次目录请求均返回原标记。 |
| AC8 两条 HTTP 评测与结果文件 | PASS（本轮范围） | 普通请求返回 HTTP 200 和 `["fixture_0.html"]`。流式请求返回 HTTP 200，按序收到 `start`、`model_start`、`task_complete`、`complete`，成功 1/1 并返回同一文件名。 |
| AC9 Go 回归检查 | PASS（后端范围） | 全量、专项与竞态测试、类型构建、静态检查和全部五个 CLI 的构建通过。 |

**开发启动器实测。** 从向启动器发送一次 SIGTERM 起计时。每次均保持客户端连接，并让同一实现在重启时打开原数据目录。

| 入口 | Python 放行 / 退出（秒） | Go 放行 / 退出（秒） | 重启后的 Python / Go 原运行 ID |
| --- | --- | --- | --- |
| `POST /run_evals` | 8.502 / 9.084 | 8.505 / 9.100 | `run_20261127_134925_b93bedc2` / `run_20261127_134927_98958b5a` |
| `POST /run_evals_stream` | 8.505 / 9.085 | 8.504 / 9.229 | `run_20261127_134925_09a5ba5c` / `run_20261127_134926_52369974` |

四次请求都以原 ID 取回输出。重启后的 `/agent-runs/{id}/output`、`final.html`、`final_selfcontained.html` 和 `fixture_0.html` 均为完整的 62 字节，SHA-256 为 `e41fbcd0137c9ebae9af73096bee267f5758d0de41e2bb2d8c84396fed16e6b8`。每次还交叉核对了停机前的原 ID、重启后的完成时间和详情中的 `run_end`。另有 16 次原生服务对照，覆盖无中途信号、单信号及双信号；20 次评测均已按相同标准核对原记录及 HTML。

**目录实测。** 两端使用字节相同的未加引号配置行，在 `original` 和名称包含 `U+00A0 + # history` 的另一目录中分别放置 `original-directory`、`comment-in-directory`。分隔符使用 U+0020（`20`）或 U+00A0（`C2 A0`）时，两端 `GET /api/design-systems` 均为 200 且只返回 `original-directory`，两个目录中的标记文件内容均完整。

| 检查 | 结果及依据 |
| --- | --- |
| Type Check | PASS，`go build ./...`。 |
| Lint | PASS，`go vet ./...`；四个改动 Go 文件的 `gofmt -l` 输出为空。 |
| Existing Tests | PASS，`go test -json -count=1 ./...`，14 个有测试的包共 242 个通过事件（含子用例）。仅子进程夹具 `TestShutdownServerChild` 顶层按设计跳过。 |
| 与本次需求相关的测试 | PASS，专项运行 3 个包、34 个通过事件，含慢任务越过旧强杀时点、显式强停、热重载期间关停，以及引号、变量展开、U+00A0 注释分隔和目录名合法空白。实际双端接口对照见上表。 |
| Edge Cases | PASS，`go test -race -json -count=1 ./...` 同样 242 个通过事件、1 个顶层夹具跳过。真实 Go 启动器第一次收到停止请求后，上游一直阻塞到第 6.505 秒，子服务和客户端仍在；此时操作者显式再发 SIGINT，启动器约 0.018 秒后退出，并查证原子进程已消失。强停用例仅检查进程回收。 |
| Build | PASS，`go build -o <临时目录>/bin/ ./cmd/...` 生成五个 CLI；最终构建的服务和启动器摘要与实测二进制一致。 |

本轮未修改功能代码或测试。未重跑 Docker Compose、前端或真实付费模型。两项修复通过本阶段复验；下一阶段为 **Review（这两项修复的独立只读复审）**，待用户确认。

## Review　开发启动器停机与配置注释　2026-11-27

用户已确认进入独立只读复审。三名独立审查者分别审查停机实现、配置解析和交付证据。审查输入包含完整工作区差异（337 个文件段，含 125 个未跟踪文件）、本轮增量、获批方案、Python 源码与锁定依赖，以及修复前后的双端归档。当前工作区的 120 个后端输入摘要与复验一致，归档清单的 213 个条目均匹配。审查者未修改项目，也未运行应用或测试。[本轮补丁](../../STC-Go迁移-Python基线/Go后端Fix-HTTP评测停机与配置注释.patch) · [双端复验证据](../../STC-Go迁移-Python基线/Go后端复验-HTTP评测停机与配置注释-20261127.zip)

**原两个复现条件可以关闭。** 单次 SIGTERM 直接送达已编译的 Go 开发启动器时，两条 HTTP 评测均在第 8.5 秒放行上游后完成；重启仍能按原 ID 读取终态及与 Python 对照一致的 62 字节 HTML。配置为“非空目录名 + U+00A0 + 行尾注释”时，两端均从原目录读到了唯一标记。下列两项 Major 有具体源码依据，均尚待单独运行核实；本轮暂缓最终验收。

### Major　等号后的 U+00A0 会使以井号开头的目录回退到默认目录

- **文件和位置**　`backend/internal/config/dotenv.go:15`、`:60`、`:95`；空值回退见 `backend/internal/config/config.go:51`。
- **问题是什么**　Go 在等号后只跳过 ASCII 空格和制表符，随后新注释规则把 U+00A0 与紧随的井号识别为注释。锁定的 python-dotenv 1.0.1 在确定值的起点前会先消耗等号后的 Unicode 空白。
- **什么情况下触发**　`SCREENSHOT_TO_CODE_DATA_DIR=<NBSP>#archive # history` 中，`<NBSP>` 表示一个实际的 U+00A0；第二个井号前是普通空格，且环境变量未覆盖该行。
- **为什么是问题**　按三个版本的解析顺序，Python 与修复前 Go 均保留相对目录 `#archive`，当前 Go 得到空值并选用 `~/.screenshot-to-code`。设计规范读取和保存共用该路径，可能在默认目录显示或写入另一份数据。此前的四次真实目录读取均未覆盖这一位置的 U+00A0。
- **建议如何修复**　先在 `#archive` 与默认目录放不同标记，对照双端真实接口；若核实，按 Python 的单行空白规则先确定值起点，再处理引号或行尾注释，并将该输入加入真实配置加载用例。

### Major　只向公开启动命令的最外层 PID 停机，可能留下仍在监听的服务

- **文件和位置**　`README.md:72`、`backend/README.md:7`、`.claude/launch.json:18`、`.zed/tasks.json:20`；真正接收信号的程序位于 `backend/cmd/dev/main.go:161`。
- **问题是什么**　公开命令为 `go run ./cmd/dev`。同版本 Go 1.26.11 的 Unix 工具通过 `exec.Command(...).Run()` 启动并等待另一个 `dev` 进程，没有把只发往外层 `go` PID 的 SIGTERM 转交给该进程。先前复验脚本则直接启动编译后的 `dev` 并向其 PID 发信号。
- **什么情况下触发**　调用方只给它启动的最外层 PID 发 SIGTERM。终端向整个前台进程组发送 Ctrl-C 属于另一种信号投递方式；本轮没有认定具体编辑器采用单 PID 投递。
- **为什么是问题**　按源码，外层进程可以先退出，内部服务仍占用端口，调用方可能误判停机并启动新实例。当前进程与端口结果尚未按这一入口实测，也没有证据说明该情况下评测记录一定丢失。该入口在本轮补丁前已存在。
- **建议如何修复**　按公开命令定向通知外层 PID，对照 Python 入口并记录端口、进程树、原运行 ID 与输出；若核实，给按 PID 管理的调用方提供能直接接收停止信号并等待服务退出的启动入口。

| 独立审查项 | 实际检查与结论 |
| --- | --- |
| A. Correctness | 核对了 20 份 SQLite 备份、重启详情和输出接口、历史 HTML 与评测文件，以及两个目录的真实标记。配置值起点和公开入口的信号接收者见上述发现。 |
| B. Regression | 上述目录例在旧 Go 与 Python 的源码中均能保留。直接启动 Go 时，既有 WebSocket 1012 和四个候选终态仍有实测支撑。 |
| C. State / Async | 检查了旧子进程和退出通道的所有权、显式第二次停止、热重载回收顺序与记录收尾；配置绑定表按次创建。 |
| D. Type / Error Handling | 错误目录值会被当作合法空值，正常触发默认目录且不报错。已核对中断无法递送时的强停回退，以及显式强停后对子进程的回收。 |
| E. Performance | 三秒定时器只触发一次，等待退出时无轮询；注释正则预编译并按物理行匹配。 |
| F. Maintainability | 停机和热重载共用收尾函数；配置注释匹配集中。现有目录表驱动用例可覆盖等号后空白，启动器用例目前缺少公开命令最外层 PID 的对照。 |

非 Unix 停机与真实长 HTTP 请求期间修改源码触发热重载均未在这次复验中实测。上游持续阻塞时单次停机会等待、显式强停可能打断落盘，沿用已批准的行为。下一阶段为 **Reproduce（核实上述两个具体条件）**，待用户确认。

## Review　F7–F9 与后续两项修复的跨轮增量审核　2026-11-27

用户要求子代理审核最近几轮更改。上次跨轮审核已覆盖 F1–F6，本轮由三位新的独立审查者分别核查 F7 配置、F8 生命周期、F9 模型流及消费端。审查材料包含本节写入前的完整工作区差异（337 个文件段，含 125 个未跟踪文件）、两个 Fix 补丁、已确认的 Spec 与方案、Python 源码及锁定依赖、两轮复现和复验归档。只读审查没有运行服务、测试或新复现。

**结论。** 原故障用例仍通过。此次首次记录四个静态发现，其中一个 Major 和一个 Minor 可归因到最近两批中的第一批 F7–F9，另两个 Major 在修复前就存在。上轮的两个 Major 继续待复现，沿用已有条目。当前证据不足以无保留签收完整等价。

### 此次首次记录的 Finding

| 级别及归属 | 文件和位置 | 问题及触发条件 | 影响与证据 | 建议 |
| --- | --- | --- | --- | --- |
| Major，F7 替换配置解析器时引入 | [dotenv.go:70](../backend/internal/config/dotenv.go#L70)、[config.go:30](../backend/internal/config/config.go#L30)、[服务启动:44](../backend/cmd/server/main.go#L44) | 在一份有效的目录配置前保留一行应用不用的 `MIGRATION_NOTE: legacy`。旧 Go 的 godotenv 1.5.1 接受冒号声明；Python 会告警并跳过这一行，继续读取后面的目录。当前解析器将该行剩余文字视为错误并放弃整份文件。 | 按源码，服务在开始监听前退出，共用加载器的命令也受影响。尚无这份配置的三版本运行记录或实际部署样例。 | 先用同一两行配置与目录标记对照三个版本，若证实，按 Python 行为隔离单行解析错误并保留后续有效绑定。 |
| Major，F9 原故障的相邻输入，修复前已存在 | [OpenAI 事件判断:103](../backend/internal/providers/openai.go#L103)、[候选完成:239](../backend/internal/agent/engine.go#L239)、[评测写入:229](../backend/internal/evals/runner.go#L229) | 普通 OpenAI 兼容事件在部分 HTML 后发送 `{"error":"upstream disconnected"}`，或者使用 `type:"response.failed"` 并在**顶层**附带非空错误对象。锁定 SDK 在这两种输入上都会抛错；Go 的 F9 分支只接收无类型的非空错误对象。 | 按源码，EOF 后的截断 HTML 仍可能形成成功候选，进入前端编辑历史或评测输出。本项首次识别，原方案指定的无类型错误对象已有成功复验。 | 对照两种事件的候选终态、完成事件及最终文件；若核实，在 OpenAI 适配器中对齐顶层错误及消息兜底。 |
| Major，热重载端口行为，首次 Go 迁移时已存在 | [开发启动器:110](../backend/cmd/dev/main.go#L110)、[端口选择:27](../backend/cmd/server/main.go#L27)、[Zed 开发入口:20](../.zed/tasks.json#L20) | 启用端口回退，启动时 7001 被占而选用 7002。7001 随后释放，再修改源码触发重载。Go 每次均从原起点选端口，Python 的重载器向替代子进程交接原监听套接字。 | 按源码，Go 可能移回 7001，仍指向 7002 的前端或代理失去连接。初始端口回退和受控重载各有测试，二者组合未实测。 | 单独观察两端重载前后的可访问端口；若核实，在开发启动器维持首次选定的端口或监听器。 |
| Minor，F9 判断与既有 SSE 结束标记处理组合后引入 | [SSE 分派:157](../backend/internal/providers/session.go#L157)、[OpenAI 错误处理:103](../backend/internal/providers/openai.go#L103) | 网关已发完整 HTML 和 `[DONE]`，随后仍发送一帧无类型的非空错误对象。Python 锁定 SDK 此时已结束读取。Go 会继续处理下一帧，F9 新分支将本次生成判为失败。 | 修复前 Go 在这个输入上会忽略尾随错误。本轮未见实际网关样例，须有终止标记后的异常数据才触发。 | 用相同结束序列核对两端终态和文件；若核实，对齐 OpenAI 的终止边界。 |

### 既有证据与去重

- **F7**　进程变量插值的六次双端请求均读到 `legacy-home-marker`，非空目录后用普通空格或 U+00A0 分隔注释的四次请求均读到 `original-directory`。等号后是 U+00A0、随后目录以井号开头的配置，沿用上轮 Major。等号后空白影响引号识别是同一值起点问题。
- **F8**　直接运行编译后的 Go 开发启动器，普通和流式 HTTP 评测分别在 9.100、9.229 秒退出，均晚于第 8.5 秒放行；重启后的原 ID 和 62 字节 HTML 已核对。WebSocket 关闭码 1012，候选终态与收尾回归有归档支撑。向公开命令 `go run` 最外层 PID 单发 SIGTERM，沿用上轮 Major。
- **F9**　按原无类型错误对象回放，Python 与 Go 的正常、全错、混合组分别保存 4、0、2 个最终 HTML；全错组均发送四条 `variantError` 并以 4332 关闭。F8 取消诊断、F9 历史错误前缀仍为两项已实测的 Minor 差异；用户尚未接受例外，继续限制无保留签收完整等价。
- **归档与范围**　第一轮复验的 37 个断言均有通过记录。两轮的 120 个后端输入仅四个发生变化，分别为开发启动器、配置注释解析及各自测试；当前 120 个均匹配最新归档。F1–F6 和其他迁移问题沿用各自状态。[F7–F9 复验](../../STC-Go迁移-Python基线/Go后端复验-F7-F8-F9-20261127.zip) · [后续两项复验](../../STC-Go迁移-Python基线/Go后端复验-HTTP评测停机与配置注释-20261127.zip)

**六类检查。** A 核对有效配置、候选结果和真实输出；B 比较 Python、补丁前 Go 与当前 Go 以确定归属；C 核查 WebSocket 停止接入、HTTP 收尾、热重载和候选状态传播；D 核查配置解析错误、错误对象类型和终止边界；E 核查启动时按行解析和停机定时器，未发现新增性能阻塞；F 核查共用加载器、解析器、进程回收及测试夹具覆盖范围。

下一阶段为 **Reproduce**，待确认。建议优先核实会导致服务无法启动、选错目录或交付截断 HTML 的条件。原用例的既有双端结论继续有效。

## Reproduce　旧配置冒号行、井号目录与模型流字符串错误　2026-11-27

**本轮指定的三项均已通过真实入口复现，均阻塞按当前 Spec 交付。** 在 macOS ARM64 上运行归档 Python 3.12.14（python-dotenv 1.0.1、OpenAI 2.16.0）与 Go 1.26.11 服务。当前 Go 使用上轮已验证的服务二进制，本轮重新核对其 SHA-256 和当前 120 个后端输入。历史对照复用 F6 及 F7–F9 归档对应二进制，也核对了摘要。各用例使用隔离的工作目录、用户目录及回环端口，未修改功能代码、测试或实际部署数据。[原始配置字节、模型回放、请求及响应、SQLite 备份和实际 HTML](../../STC-Go迁移-Python基线/Go后端复现-冒号配置-井号目录-字符串流错误-20261127.zip)

| 问题及来源 | 复现条件与步骤 | 预期结果（Python 基线） | 当前 Go 实际结果与证据 | 核实结论及证据缺口 |
| --- | --- | --- | --- | --- |
| 跨轮审核的旧 `.env` 冒号行，AC1、AC7 | 第一行写 `MIGRATION_NOTE: legacy`，第二行写有效的 `SCREENSHOT_TO_CODE_DATA_DIR=./existing`，环境不覆盖目录。启动服务并请求 `GET /api/design-systems`。对照仅将第一行冒号赋值改为等号赋值。 | Python 对第一行告警，随后正常启动，返回 HTTP 200 和 `existing-marker`。F7 前 Go 同样能启动并读到该标记。 | 当前 Go 在服务就绪前以退出码 1 结束，日志含 `.env:1: unexpected text after dotenv binding`，接口无响应可取。等号对照中三个版本均返回原目录标记。 | **已复现，阻塞启动兼容。** 已实测这份两行配置；现网有多少文件采用该写法未知。 |
| 上轮 Major：等号后 U+00A0 与以井号开头的目录，AC1、AC7 | 配置为 `SCREENSHOT_TO_CODE_DATA_DIR=<NBSP>#archive # history`，其中 `<NBSP>` 是实际 UTF-8 字节 `C2 A0`。在相对目录 `#archive` 和默认目录各放不同标记，再读设计规范接口；对照仅将 U+00A0 换成普通空格。 | Python 返回 `hash-archive-marker`。最近一次注释修复前的 Go 返回相同标记。 | 当前 Go 同样返回 HTTP 200，却只返回 `default-marker`，对应隔离用户目录中的 `~/.screenshot-to-code`。普通空格对照中三个版本均读 `#archive`。标记文件保持完整。 | **已复现，阻塞历史目录续用。** 实测确认读取错误；本轮未向这两个目录发起业务写入。 |
| 跨轮审核的顶层字符串错误误报成功，AC4、AC5、AC7、AC8 | 通过真实 `/generate-code` 和 `/run_evals_stream` 启动任务。本地上游以 HTTP 200 先发送 `<html><body><p>partial-only`，再发 `{"error":"upstream disconnected"}`，随后 EOF。检查 WebSocket 帧、NDJSON 的任务成功标志、历史和评测文件；重启后按原运行 ID 复查。 | Python 的四个候选均发 `variantError`，关闭码 4332，历史四条 `failed`，无最终 HTML。单项 HTTP 评测重试两次后报告失败且无输出文件。 | 当前 Go 的四个候选均发 `variantComplete`，关闭码 1000，重启后四条历史仍为 `completed`。四个 `final.html` 都逐字等于上游首段。HTTP 评测第一次尝试即报告 `success:true`，实际生成的 `fixture_0.html` 同样只有该首段。F7–F9 前 Go 的 WebSocket 对照也误报四项成功。 | **已复现，阻塞生成与评测结果正确性。** 这项行为在近期修复前已存在。本轮覆盖明确的字符串形状和 EOF；各模型网关使用该形状的比例未知。 |

共完成 12 次配置启动、7 次 WebSocket 生成和 2 次流式 HTTP 评测。正常模型流对照中 Python 与当前 Go 均保存四份完整 HTML；把相同错误改为对象形式时两端均报告四项失败、均无最终 HTML。九场模型实验的原始 SQLite 备份均通过完整性检查，历史接口与重启后的原记录一致。未执行其他 Review Finding 的复现。

下一阶段为 **Root Cause / 最小修复方案（仅以上三项）**，待用户确认。

## Root Cause / 最小修复方案　冒号配置行、井号目录与字符串流错误　2026-11-27

用户已确认分析上一阶段实测的三项交付阻塞。以下判断对应归档中的 12 次配置启动、7 次 WebSocket 生成和 2 次 HTTP 评测。本阶段只更新分析记录。[三版本配置对照、模型事件、SQLite 备份与实际 HTML](../../STC-Go迁移-Python基线/Go后端复现-冒号配置-井号目录-字符串流错误-20261127.zip)

### Root Cause

1. **冒号行的语法错误被提升为整份文件加载失败。** 对 `MIGRATION_NOTE: legacy`，Go 先把 `MIGRATION_NOTE:` 读成一个未赋值的键，再因行尾还有 `legacy` 而返回错误。错误从 `readDotEnv` 传到 `config.Load`，服务在监听前以 1 退出，后面的有效目录未生效。Python 的 python-dotenv 1.0.1 在单条绑定解析失败时告警、跳过该条，再读取下一条；F7 前的 Go 库则支持冒号声明，所以旧文件在两端原本都能启动。当前代码还在行尾校验前写入绑定，单纯将返回错误改为继续可能留下一条无效绑定。[配置解析与行尾校验](../backend/internal/config/dotenv.go#L52) · [加载错误传递](../backend/internal/config/config.go#L30) · [服务入口](../backend/cmd/server/main.go#L44)
2. **等号后的分隔空白被带进了注释匹配。** Python 在选取引号或未加引号的值之前，先消费等号后的单行 Unicode 空白。在 `=<NBSP>#archive # history` 中，第一个井号在值起点，是目录名的一部分；第二个井号前有普通空格，才开始注释。Go 在等号后只剥离 ASCII 空格和制表符，随后行尾注释规则从保留下来的 U+00A0 开始删掉整段。空值触发默认目录，因此两端均回 200，却分别读到 `hash-archive-marker` 和 `default-marker`。普通空格对照三版本一致。[值起点](../backend/internal/config/dotenv.go#L60) · [注释裁剪](../backend/internal/config/dotenv.go#L94) · [默认目录选择](../backend/internal/config/config.go#L51)
3. **OpenAI 适配器在读取错误字段时丢失了 JSON 类型信息。** Go 通过 `obj(e, "error")` 读取对象，顶层字符串因类型断言失败得到空 map，在无 `type` 的消息中被跳过；随后 EOF 正常返回。引擎收到无错误且有累计文本的结果，沿成功路径交付半页，记录器写入 `completed`，评测也写出文件。Python OpenAI 2.16.0 会先判断顶层错误值是否为真。非空字符串触发异常，缺少对象形式的消息字段时，实时错误为 `An error occurred during streaming`。此前回放实际出现 Python 四项失败、Go 四项成功；Go 的最终文件逐字等于上游首段。[适配器判断](../backend/internal/providers/openai.go#L101) · [流读取与 EOF](../backend/internal/providers/session.go#L179) · [引擎成功与错误分支](../backend/internal/agent/engine.go#L230) · [评测结果写入](../backend/internal/evals/runner.go#L228)

### 影响范围

- 前两项影响自托管服务和共用 `config.Load` 的三个命令。冒号行可使服务无法启动；井号目录已证实会读取另一份设计规范，读写共用该目录，业务写入未在复现中执行。
- 第三项影响使用同一 OpenAI 适配器的 WebSocket 候选、历史记录和 HTTP 评测。当前 Go 错把失败当成功，因而跳过已有评测重试。此次目标是恢复正确的失败事件、终态与文件行为。先前已登记的历史错误类型前缀差异继续单列。

### 最小修复方案

1. **在 `backend/internal/config/dotenv.go` 以单条绑定为恢复边界。** 暂存本条键和值，待语法和行尾都合法后才按文件顺序展开、写入绑定表。遇到绑定语法错误时，按起始行号告警、丢弃本条，从出错位置消费至物理行末后继续；保证游标在 EOF 或未闭合引号时也能前进，并保留合法多行引号值的现有语义。保留文件读取错误原有的上抛和查找策略。冒号行沿用 Python 的跳过行为，无需增加冒号赋值语法。
2. **在同一文件的等号处理处分开语法空白与值内容。** 复用注释规则已有的 Python Unicode 空白集合，按单行范围排除 CR、LF，跳过紧跟 `=` 的分隔空白后再进入引号或未加引号分支。维持值内部空白、行尾注释、变量展开和进程环境优先级。这样 `#archive` 直接作为相对目录进入现有加载路径。
3. **只在 `backend/internal/providers/openai.go` 补齐已复现的错误类型。** 在无 `type` 的普通事件中检查顶层 `error` 原始值。非空字符串（按字符串长度判断）立即返回既有的 SDK 通用流错误文案；非空对象继续使用有效的 `message` 或同一通用文案；空字符串、空对象、`null` 和缺失字段维持现有行为。已有引擎、记录器和评测重试路径会传播该错误并跳过最终 HTML。带其他 `type` 的事件、`[DONE]` 后的尾帧均未在本轮复现，另案处理。

预计变更四个文件：上述两个实现文件，以及 `backend/internal/config/config_test.go`、`backend/internal/providers/replay_test.go`。

### 回归测试方法

1. **配置错误恢复。** 用真实 `Load` 加载含冒号行和后续有效目录的文件，检查后续变量可被引用、无效绑定不进入插值表，等号赋值对照仍可用。用一条带错误尾部的重复绑定确认之前的合法值不会被覆盖；复跑合法多行值，并检查文件 I/O 错误仍可返回。双端用原配置启动并访问 `GET /api/design-systems`，要求服务就绪、告警指向第 1 行且返回 `existing-marker`。
2. **目录选择。** 用普通空格和真实 `C2 A0` 两组输入，实际读取 `#archive` 与默认目录的不同标记，两端都须只返回 `hash-archive-marker`。另检查 U+00A0 后接引号、目录后的 U+00A0 行尾注释、目录内部空白，以及空值后紧接换行和下一条绑定。
3. **模型错误传播。** 扩展 `TestOpenAIErrorAfterOutput`，先输出半页，再发非空字符串错误并以 EOF 结束，要求返回精确的通用错误文案；加入空字符串对照，保留已有对象错误和正常完成用例。用上一阶段的固定回放对照两端：WebSocket 四个候选均报 `variantError`、无 `variantComplete`、关闭码 4332；重启后四条原记录均为 `failed` 且有完成时间，无 `final.html`。单项 `/run_evals_stream` 经两次重试后发出 `task_complete.success=false`，最终输出列表为空，磁盘上无评测 HTML。

本轮未修改功能代码、未添加或执行测试。下一阶段为 **Fix（仅以上三项）**，待用户确认。

## Fix　冒号配置行、井号目录与字符串流错误　2026-11-27

用户已确认按上述最小方案修复三项问题。

| 文件 | 本轮修改 |
| --- | --- |
| `backend/internal/config/dotenv.go` | 每条绑定通过行尾校验后才展开并写入。语法有误时按起始行号告警，跳过该条后继续读取。等号后先消费单行 Unicode 空白，再解析引号值或未加引号的值。 |
| `backend/internal/providers/openai.go` | 无 `type` 的流事件携带非空字符串 `error` 时返回已有的通用流错误，将已接收部分 HTML 的情况交给现有失败处理。 |
| `backend/internal/config/config_test.go` | 补充旧冒号行之后的有效目录与变量引用、错误绑定的丢弃与告警行号、文件读取错误、两种空格后的井号目录、引号路径和换行边界用例。 |
| `backend/internal/providers/replay_test.go` | 扩展半页 HTML 后收到错误再遇到 EOF 的回放，覆盖非空字符串、仅含空格的字符串、空字符串及缺失字段。 |

本阶段已补齐实现与回归用例。测试、构建、Python 与 Go 同输入启动、接口回放和重启后的文件核对均待 **Verify**。本轮增量见[可审阅补丁](../../STC-Go迁移-Python基线/Go后端Fix-冒号配置-井号目录-字符串流错误.patch)。

## Verify　冒号配置行、井号目录与字符串流错误　2026-11-27

**三项修复在已复现的条件下全部通过。** 在 macOS ARM64 上，以归档 Python 3.12.14（python-dotenv 1.0.1、OpenAI 2.16.0）与按当前源码构建的 Go 1.26.11 运行相同的输入。120 个 Go 构建和测试输入中，与修复前复现归档不同的只有获批的四个文件。共实际执行 18 次配置启动、6 次 WebSocket 生成、4 次流式 HTTP 评测，每次模型实验结束均停止服务、重启并逐条查询原运行 ID。[配置原始字节、启动日志、协议事件、SQLite 备份、原 ID 详情和 HTML 文件清单](../../STC-Go迁移-Python基线/Go后端复验-冒号配置-井号目录-字符串流错误-20261127.zip)

| 验收项 | 结果 | 验证依据 |
| --- | --- | --- |
| AC1 旧配置启动 | PASS（本轮范围） | 第一行写 `MIGRATION_NOTE: legacy`，第二行指定 `./existing`。两端均告警指向第 1 行，服务就绪，`GET /api/design-systems` 返回 200 且只含 `existing-marker`。等号赋值对照同样读到该标记。 |
| AC2 全量接口协议 | N/A | 本轮核查指定接口，未重跑全接口矩阵。 |
| AC3 输入与提示词 | N/A | 本轮使用同一固定输入，没有提示词变更。 |
| AC4 模型流错误 | PASS（本轮范围） | 两端均收到同一段未闭合 HTML，随后上游发顶层非空字符串错误并结束。两端对外错误均为 `An error occurred during streaming`。对象错误对照均采用其消息正文。 |
| AC5 实时生成终态 | PASS（本轮范围） | 两端的四个候选均先收到部分内容，随后每个候选各发一条 `variantError`，无 `variantComplete`，收到的关闭帧均为 4332。正常流对照两端均为四条 `variantComplete`、关闭码 1000、四个候选均保存完整 HTML。 |
| AC6 工具、截图与导出 | N/A | 三项修复均未涉及。 |
| AC7 历史目录、记录与输出 | PASS（本轮范围） | 在默认目录及 `#archive` 放入不同标记。等号后实际为 `C2 A0` 时两端均只返回 `hash-archive-marker`，响应为 200，标记文件完整。字符串错误组每端 4 条生成记录与 3 条评测尝试记录，退出前列表、停机后 SQLite、重启后列表、SQLite 和按原 ID 读取的详情逐项相符，均为 `failed` 且有完成时间。全部 14 个原 ID 的输出接口返回 404，历史目录中没有 HTML。 |
| AC8 HTTP 评测终态及文件 | PASS（本轮范围） | 两端各完成 1 项故障评测，首次失败后均重试 2 次。NDJSON 返回 `task_complete.success=false`，最终 `output_files=[]`，结果目录没有 HTML。正常对照两端均一次成功且保存了完整的 `fixture_0.html`。 |
| AC9 后端回归 | PASS（本轮范围） | 本机五个命令均已构建，全量、专项和竞态测试结果见下表。 |

| 检查 | 结果及依据 |
| --- | --- |
| Type Check | PASS，`go build ./...`，使用只读模块和本地缓存。 |
| Lint | PASS，`go vet ./...` 退出 0，四个修改过的 Go 文件 `gofmt -l` 输出为空。 |
| Existing Tests | PASS，`go test -json -count=1 ./...`。14 个有测试的包，含子用例共 250 项通过。仅派生子进程夹具 `TestShutdownServerChild` 按设计顶层跳过。最初的沙箱未允许绑定回环端口，放行后完整重跑通过。 |
| 与本次需求相关的测试 | PASS，配置及 OpenAI 流专项测试共 36 项通过。真实双端对照采用 9 组配置、3 组 WebSocket 和 2 组 HTTP 评测，各用例使用独立目录和回环端口。 |
| Edge Cases | PASS，双端实测普通空格与 U+00A0、引号路径、目录内空白、尾随注释、空值换行及错误重复绑定。模型另用对象错误和正常完成作对照。全量 `go test -race -json -count=1 ./...` 同样 250 项通过，1 个顶层子进程夹具跳过。 |
| Build | PASS，`go build -o <临时目录>/bin/ ./cmd/...` 产出 5 个本机命令，最终 server 的 SHA-256 与双端复验实际运行的二进制相同。 |

10 份模型实验的 SQLite 备份均通过完整性检查。证据归档已重新解包，核对 SHA-256 清单，并从原始数据重算以上双端结果。历史记录仍可观察到已登记的文案差异：Python 的 `error` 多 `openai.APIError: ` 前缀；两端本轮实时错误消息、终态、重试次数及输出结果一致。未重跑前端、Docker Compose 或真实付费模型。本阶段只更新验证记录，下一阶段为 **Review（三项修复的独立只读复审）**，待用户确认。

## Review　三项修复的独立只读复审　2026-11-27

**在这三项已确认的验收条件下，未发现仍阻塞交付的问题，可以提交单项验收。** 三名独立审查者分别核对配置解析、模型流与生成及评测、交付证据。输入包括已确认的 Spec 和最小修复方案、审查开始时含新增文件的完整差异（337 个文件段、125 个未跟踪文件）、修复前后的归档、锁定的 Python 依赖及 Go 源码。审查者只读核查现有材料。当前 120 个后端输入与复验归档一致。修复前后归档的 156、286 个有效载荷均通过摘要核对。[本轮补丁](../../STC-Go迁移-Python基线/Go后端Fix-冒号配置-井号目录-字符串流错误.patch) · [修复前复现](../../STC-Go迁移-Python基线/Go后端复现-冒号配置-井号目录-字符串流错误-20261127.zip) · [修复后复验](../../STC-Go迁移-Python基线/Go后端复验-冒号配置-井号目录-字符串流错误-20261127.zip)

| 审查对象 | 交付判断与依据 |
| --- | --- |
| 旧配置冒号行 | 可以验收。修复前 Go 退出。修复后两端均对第一行告警，继续启动，并在设计规范接口只返回后续目录的 `existing-marker`。Go 在行尾校验后才提交绑定。错误的重复配置也无法覆盖上一条有效值。 |
| 等号后的 U+00A0 | 可以验收。相同的原始字节 `C2 A0` 和不同的目录标记表明，两端实际读取的均为 `#archive`。修复前的 Go 返回默认目录标记。等号后空白只在当前物理行消费，引号值、目录内部空白、尾随注释和换行都有对照。 |
| 半页 HTML 后收到无类型的非空字符串错误并结束 | 可以验收。两端均发 4 条 `variantError`、0 条 `variantComplete`，以 4332 关闭。评测均重试 2 次后失败，输出列表为空。每端 4 条生成记录和 3 条评测尝试记录均按原 ID 核对，重启后状态为 `failed`、有完成时间、输出接口返回 404。历史和评测目录无 HTML，正常流对照能保存完整页面。 |

**六类审查。** A 对照实际启动响应、目录标记、模型事件与最终产物。B 核对等号赋值、普通空格、对象错误和正常完成的对照，以及现有调用接口。C 检查绑定逐条提交、候选独立流状态、评测重试及重启前后同一运行 ID。D 检查配置 I/O 错误、错误行恢复及模型字符串、对象和空值的分支。E 核查配置启动时的扫描和模型事件处理开销，未发现新增重复请求或磁盘写入。F 核查修复集中在配置解析器和 OpenAI 适配器，沿用现有记录器和评测的收尾分支。

**剩余边界。** 坏行前若有空白行，Python 在跳过空白前记下行号，Go 指向实际坏行。该诊断位置来自源码对照，现有归档没有单独实测这个排列。两端都继续加载，符合本轮验收要求。[Go 行号处理](../backend/internal/config/dotenv.go#L52)

历史错误文本的 `openai.APIError: ` 前缀差异仍有双端证据。停止时的历史取消文案差异也沿用先前记录，两项均未获兼容例外确认。带其他 `type` 的顶层错误、`[DONE]` 后的尾帧沿用另案状态。本次结论仅覆盖上述三项修复，整项迁移的完整等价签收仍受已有未决事项限制。

## 最终验收　三项修复　2026-11-27

用户确认“这三项修复通过最终验收”。以下三项已关闭：

1. 旧 `.env` 含冒号行时，服务告警后继续启动，并读取后续有效配置。
2. 等号后为不换行空格（U+00A0）时，服务正确读取 `#archive` 目录。
3. 模型流在部分 HTML 后返回无类型的非空字符串错误并结束时，重启后按原 ID 查询的生成与评测尝试记录均为 `failed`，两条路径均未保存截断 HTML。

## AC1–AC9 整体验收表　2026-11-27

**后续复现更新。** 下表保留汇总时的证据状态。其后已完成 F10、F11、F12 双端复现，三项均已确认为功能阻塞，涉及 AC2、AC4、AC5、AC7、AC8。此前已证实的两项历史文案差异和 F20 另行保留。[本轮实测与适用条件](#reproduce-f10-f12)

**修复后状态。** F10、F12 通过专项复验，尚待独立复审。F11 单代理通过，双代理并发仍缺少 4 张历史图片，继续阻塞本批交付。[修复后复验结果](#verify-f10-f12)

**签收结论。** 自托管服务和三个评测命令均已有独立运行的 Go 实现，真实浏览器也已完成生成、修改、导出。按已确认的“同输入、同上游响应、对齐接口和持久化结果”口径，现有双端原始记录至少证实 **3 项仍阻塞无保留的完整等价签收**。其中两项是历史诊断文本，一项是评测协议字段。已归档的对应场景中，三者均未导致错误的任务终态或 HTML 产物。其他可能导致拿不到页面、丢失历史素材或发生意外写入的问题，仍须依据具体输入核实。[原始验收标准](#acceptance-criteria) · [Go 容器入口](../backend/Dockerfile) · [Python 行为基线](../../STC-Go迁移-Python基线/python-backend-f2e5bbd-a244bfc3.zip)

**证据版本。** 核对了最新归档列出的全部 120 个后端输入，摘要与当前工作区一致。下表的“当前”指该版 Go 和归档 Python 3.12.14 的专项实测或该版的 Go 测试。“早期”指相应修复批次的实测，特别是 Alpine、Compose 和 Chrome 证据。本表读取现有记录与归档，未新运行服务、测试或付费模型。[默认 Compose 实测](../../STC-Go迁移-Python基线/Go后端复验-F4-F5-20261127.zip) · [早期全链路及 AC1–AC9 复验](../../STC-Go迁移-Python基线/Go后端复验-F6-20261127.zip) · [当前源码与专项实测](../../STC-Go迁移-Python基线/Go后端复验-冒号配置-井号目录-字符串流错误-20261127.zip)

| 验收项 | 实测证据 | 已确认的差异与处置 | 待核实的问题 |
| --- | --- | --- | --- |
| AC1 独立运行与部署 | 早期在无 Python 的 Alpine 编译、启动并生成 4 个候选；默认 Compose 经前端代理生成成功。当前构建 5 个 Go 命令，9 组旧配置各在两端启动，均读到目标目录。 | 数据目录、旧冒号行及等号后 U+00A0 的原故障已有修复证据，后两项已最终验收。已批准调整前端容器使用 pnpm。 | F14 自定义后端地址在默认 Compose 中是否生效。公开命令 `go run ./cmd/dev` 仅外层 PID 收到 SIGTERM 时服务是否仍占端口。初次回退到 7002 后热重载是否跳回 7001。空白行后坏配置的告警行号仅有静态对照。 |
| AC2 HTTP、WebSocket 与静态素材协议 | 早期 47 组冻结样例覆盖 34 种 HTTP 方法与路径组合及静态素材，另有 14 组同时请求两端的扩展对照。当前真实接口返回了目录标记、历史详情、输出状态与 NDJSON。 | F1、F2 的原 422 用例已通过。**F20 已证实**，无会话评测首帧的 `eval_session_name` 在 Python 为显式 `null`，Go 完全省略，涉及 AC8。 | F15 错误媒体类型是否仍能写数据，F18 其他非法 JSON 的诊断与字符位置，F19 只带 ETag 条件的素材请求。F20 带命名会话的分支待核实。 |
| AC3 输入与提示词 | 早期 30 组 Python 冻结消息和请求用例通过，覆盖文字、截图、录屏、六种技术栈及历史与快照编辑。 | 两项旧 HTML 断言与 Python 实际输出冲突，已按用户选择采用实际输出。该项未见未关闭的双端实测差异。 | 现有问题清单中没有专属 AC3 的待复现场景。最近专项只使用固定输入。 |
| AC4 模型、请求、用量与预算 | 早期 96 组模型选择、58 项配置、各提供商回放及预算边界用例通过。当前无类型的字符串错误双端均返回相同的通用流错误，对象错误保留原消息。 | 模型密钥目的地已按用户确认收窄，自定义网关仍支持用户自带密钥。F16 的工具声明在源码中已见差异，Python 设置 `eager_input_streaming: true`，Go 构造的声明省略它；现有归档没有这一字段的双端实发请求对照。 | F10 已出首帧后连接沉默的读超时；带 `type: "response.failed"` 的顶层错误；`[DONE]` 后尾帧；F16 的实发字段和预览延迟；F17 多轮累计恰到 3 美元时是否误停。 |
| AC5 实时生成与编辑 | 早期真实 Chrome 收到首次 4 个候选、编辑 2 个候选；成功、部分失败、全失败和取消有回放。当前字符串错误组两端各发 4 条失败、0 条完成，以 4332 关闭。 | 已复现的无类型模型错误误交付截断 HTML 已修复，字符串错误已最终验收。取消与模型错误的历史文本差异见 AC7。 | 对照 AC4 中的沉默连接、有类型的错误、结束标记后的尾帧，以及 F16 对首段预览的实际影响。 |
| AC6 工具、截图与导出 | 早期覆盖九种工具、HEIF、方向和 ZIP 解包。默认 Compose 中 4 个候选各返回桌面和移动截图，像素核对通过。 | Chromium 不可用时的关闭及容器截图故障（F4、F5）在原触发条件下均已复验。快照素材来源采用已批准的本地素材目录、公网与受信内网图床。 | F13 运行中 Chromium 崩溃后能否恢复截图。F11 的历史素材完整性归 AC7。 |
| AC7 历史数据、记录与重启 | 早期在 Python 数据副本上执行 21 项对照和读写检查。长 HTTP 评测复验核对了原 ID、重启终态与完整 HTML。当前字符串错误组，双端共 14 条原记录重启后均为 `failed`、输出接口均为 404。 | **已证实两项。** 二次停止后历史诊断是 Python `asyncio.exceptions.CancelledError`、Go `context canceled`；模型流失败后 Python 历史值多 `openai.APIError: ` 前缀。都能在原记录详情中看到。旧目录与遗留 `running` 的已复现场景已通过复验。 | F11 反向代理主机和素材配置主机不同时，历史页面能否独立保留原图。显式强停仅有进程回收证据，不据此推断任意强停均可完成落盘。 |
| AC8 批量评测、进度与命令 | 早期覆盖评测页面 5 项操作及三个命令。当前单项正常评测两端均一次成功并输出完整 HTML；错误组均重试 2 次后失败，输出列表和磁盘上都没有评测 HTML。 | **F20 与 AC2 共计一项。** 已批准 `--stack`、`--model` 及服务端配置的额外只读历史结果目录。 | F12 模型列表中有效模型后接无效模型时，能否保住有效项产物。F20 的命名会话首帧；F21 大量无关历史记录对旧图片评测矩阵的实际耗时与内存影响。 |
| AC9 回归与端到端 | 早期将 303 个 Python 用例 ID 映射至 43 个 Go 测试入口，均执行；真实 Chrome 完成截图生成、修改、下载 ZIP，并核对 HTML、PNG。当前 Go 普通和竞态测试各通过 250 项（含子用例），同一子进程夹具在顶层按设计跳过，专项 36 项通过。 | 早期前端 ESLint 的 19 错、6 警与迁移前记录一致；没有证据表明此次 Go 替换引入这些诊断。 | F22 Compose 检查在服务尚未就绪时可能误报，F23 指定的测试名失配时可能假通过。当前源码的整套 Compose 与浏览器链路沿用早期实测；真实付费上游和 Windows 未在这些归档实测。 |

### 已证实的签收阻塞

1. **F20，评测首帧少一个字段。** 在最新归档的 `evidence/model-eval-{normal,string}-{python,go-current}.json` 四份记录中，两组分别使用相同请求、均无会话，逐份校验摘要并读取原始 `ndjson` 第一行。两份 Python 均含 `"eval_session_name":null`，两份 Go 均缺键。成功组都输出 `fixture_0.html`，失败组都返回空列表。先前专项核对了终态和产物，没有逐键比较这条首帧。该字段现在已有双端证据，可直接分析无会话分支，命名会话仍需核实。[评测原始响应](../../STC-Go迁移-Python基线/Go后端复验-冒号配置-井号目录-字符串流错误-20261127.zip)
2. **F8 二次停止的历史诊断。** 两端都把候选记为失败并保存完成时间，展开历史详情时取消原因的文本不同。原始对照位于 `evidence/F8-second-signal-python.json` 和 `evidence/F8-second-signal-go.json`。[二次停机记录](../../STC-Go迁移-Python基线/Go后端复验-F7-F8-F9-20261127.zip)
3. **F9 模型流错误的历史诊断。** 实时失败消息相同，持久化的错误文本相差异常类型前缀。对象错误有早期双端记录，字符串错误有当前双端记录。用户此前签收的是失败终态与截断文件处理，完整等价要求仍覆盖历史字段。[重启后的原始详情](../../STC-Go迁移-Python基线/Go后端复验-冒号配置-井号目录-字符串流错误-20261127.zip)

以上三项按现行 Spec 需对齐，或者由用户明确接受具体例外。F1–F9 以及后续修复均沿用各自原触发条件的复验结论。三个已最终验收的故障保持关闭。对尚无双端实测的 Finding，静态评级用于安排核实，用户影响和是否阻塞以实际结果判断。

### 待核实问题的用户影响顺序

以下是核实顺序建议，按是否会交付错误结果、丢失用户数据或产物、阻断主流程，以及触发条件来排。现网发生频率未知。

| 优先级 | 建议顺序与触发条件 | 判定所需的用户可观察结果 |
| --- | --- | --- |
| P1 首批 | F10 网关发出首帧后一直沉默；F11 代理地址下的历史素材；F12 一批有效模型中夹有无效模型；上游在半页后发带 `type` 的顶层失败；F15 用错误媒体类型向写接口提交有效 JSON。 | 整组候选是否按时收尾，重启或脱离原图地址后历史图片是否可用，有效任务的文件是否保留，错误流是否交付半页，两端拒绝请求后是否都没有写入或启动任务。 |
| P2 部署、恢复与部分用户 | F14 默认 Compose 中自定义后端地址；F13 预览浏览器中途退出；仅向公开开发命令的外层 PID 停机；端口回退后释放原端口再热重载。 | 实际连接了哪台后端，后续截图是否可恢复，服务是否释放端口，前端在重载后能否继续连接。 |
| P2 模型与评测边界 | F16 Claude 工具请求及首段预览；F17 多轮成本恰到阈值；F20 使用命名会话；F21 大历史库中的图片矩阵。 | 直接比对发往上游的工具字段、预算是否提前终止、命名会话首帧与实际矩阵耗时。F20 的无会话缺字段已经证实。 |
| P3 低频协议、诊断与检查工具 | F18 畸形 JSON 的字符位置；F19 ETag 缓存；完整页面及 `[DONE]` 后又发错误帧；坏配置前空白行的告警位置；F22 启动期检查误报；F23 测试筛选失配。 | 错误指向、304 或重复下载、已完成页面是否被翻成失败、告警行号，以及检查脚本能否准确反映服务和用例状态。尾帧场景目前没有已知真实网关样例。 |

原始条件收录在本文此前的迁移独立复审（F10–F21）、最近三批修复的独立增量审查（F22、F23）及开发启动器与 F7–F9 的跨轮审查中。整项迁移仍待最终验收。

<a id="reproduce-f10-f12"></a>

## Reproduce　F10、F11、F12　2026-11-27

**交付判断。** 此前独立复审提出的 F10、F11、F12 均已在 Python 基线与当前 Go 上核实。按已确认的完整替换标准，三项各自阻塞交付。对照使用本机真实 HTTP、WebSocket、反向代理、文件系统和 SQLite，模型响应由本地固定回放提供。9 组双端场景共运行 18 次，每次使用独立数据目录。已核对 Python 基线归档、Go 二进制及当前 120 个后端输入的摘要。[双端原始证据与离线核对脚本](../../STC-Go迁移-Python基线/Go后端复现-F10-F11-F12-20261127.zip)

| 问题及来源 | 复现条件与步骤 | 预期结果（Python 基线） | Go 实际结果与影响 |
| --- | --- | --- | --- |
| F10 模型流沉默，AC4、AC5 | 连接 `/generate-code` 启动 4 个候选。一个上游连接发出首段 HTML 后保持打开并停止发字节，另三个正常结束。客户端保持在线，保留默认超时。按首段写出后的单调时钟记录连接关闭、事件和原记录。 | **600.294 秒**后自然结束，关闭码 1000。3 条 `variantComplete`、1 条 `variantError`。重启后原记录为 3 个 `completed`、1 个 `failed`，失败记录为 `httpx.ReadTimeout`，仅 3 个成功候选有完整 HTML。 | **605.003 秒和 630.005 秒**时均只收到 3 条候选完成，连接仍开，历史为 3 个 `completed`、1 个 `running`。第 630.012 秒人为恢复上游发送，整组于第 630.036 秒关闭。重启后原记录均为 `completed`，均有完整 HTML。客户端在 Python 已结束后仍须等待。 |
| F11 代理下历史页面缺少本地图片，AC7 | 经反向代理上传 PNG，令页面使用 `save_assets` 实际返回的 URL。分别使用测试域名和可直接访问的 IP 地址，每种各生成 4 个候选。生成时从代理取图并核对字节。停代理、移走临时原图、重启后，按原 ID 打开历史 HTML，再请求其中引用的图片及历史素材接口。 | 使用默认素材地址且与代理地址不同时，8 个历史页面均改用相对素材路径，8/8 张图返回 HTTP 200。每张都与上传的 98 字节 PNG 逐字节相同。 | 两端的历史 HTML 均返回 200。Go 的 8 个页面都保留原代理 URL，历史目录均没有图片，8/8 个历史素材请求返回 404。原地址下线后，页面内容仍在，图片全部缺失。 |
| F12 混合模型列表导致有效结果未生成，AC2、AC8 | 对 `POST /run_evals_stream` 提交同一张图，模型列表先放目录中有效的模型，再放未注册的模型名。核对响应行、上游调用、评测文件及重启后的原记录。 | HTTP 200 NDJSON。先收到有效项的 `task_complete(success=true)`，随后收到指明无效模型的 `error`。整批未发 `complete`。有效模型调用 1 次，磁盘保留完整 `fixture_0.html`，重启后保留 1 条 `completed` 记录。 | HTTP 500 JSON，内容为 `Internal Server Error`。没有发出进度事件，有效模型调用 0 次，评测 HTML 和运行记录均为 0。用户失去本可取得的前一项结果。 |

**对照与证据范围。**

- F10 四条流均正常时，两端均收到 4 条完成、关闭码 1000，重启后四份完整 HTML 均可读取。沉默场景的 630.005 秒为恢复上游前的最后观测时点，更长等待未经测量。
- F11 显式令 `LOCAL_ASSET_BASE_URL` 与代理地址一致时，两端均保留 8/8 张原图。两种代理地址的各组均使用工具已经写入本机素材目录的图片，受信内网图床配置留空。
- F12 只提交有效模型时，两端均成功一次，HTML 的 SHA-256 相同。调换顺序、让无效模型排第一时，两端都没有调用有效模型，也没有产物。Python 仍在流中指明无效模型，Go 仍返回 HTTP 500。

证据包包含事件与 HTTP 响应、模型调用记录、重启前后的原 ID、数据库备份、实际 HTML、PNG 和素材清单。重新解包后从原始数据核对全部 9 组双端结果。归档 SHA-256 为 `60372b339585223ab23dc419c0e4b5de23a8247124aa5e8d2b8eaa87ef491720`。本轮未更改项目功能代码。下一阶段为 **Root Cause / 最小修复方案（F10、F11、F12）**，待用户确认。

## Root Cause / 最小修复方案　F10、F11、F12　2026-11-27

用户已确认进入根因分析。本轮核对上阶段 9 组双端结果、归档对应的全部 120 个 Go 后端输入，以及解包后与 Python 原归档逐字节相同的 7 个调用链文件。下列时间、数量和产物均来自上阶段实测。[复现记录](#reproduce-f10-f12) · [双端原始记录](../../STC-Go迁移-Python基线/Go后端复现-F10-F11-F12-20261127.zip)

### Root Cause

| 问题 | 首个行为分歧与下游结果 |
| --- | --- |
| F10 模型流沉默 | Python 的 `AsyncOpenAI` 使用锁定 SDK 的 600 秒读超时。连接成功且已收到部分输出后，再次读取超过该时间会抛出 `httpx.ReadTimeout`。Go 把响应正文直接交给 SSE 解析器，底层读取没有等待下一批字节的时限。阻塞的候选无法从 `Stream` 返回，引擎因而不能结束记录，`Generate` 的 `group.Wait()` 也不能结束。Python 在 600.294 秒关闭，Go 到 630.005 秒仍有一条 `running`。其余三条在两端都已完成。[OpenAI 流入口](../backend/internal/providers/openai.go#L64) · [Go 读取下一行](../backend/internal/providers/session.go#L170) · [整组等待](../backend/internal/generation/run.go#L142) |
| F11 代理下历史缺图 | Go 用请求中的代理地址构造生成工具的素材 URL。历史记录收尾使用服务启动时创建的共享快照对象，本次生成所用的素材地址没有传到这里。代理地址与配置主机不同，绝对 URL 跳过本地复制，随后进入远程下载分支。Python 从 URL 的 `/local-assets/` 部分找到对应本地文件并备份。IP 直连对照中，Go 清单给出 `kind=remote` 和下载失败，Python 给出 `kind=local` 和 `copied`；两端生成时都能取到相同的原图。[生成用的素材库](../backend/internal/generation/run.go#L102) · [创建共享快照对象](../backend/internal/storage/index.go#L34) · [快照的主机判断](../backend/internal/storage/snapshot.go#L136) |
| F12 混合模型评测 | Python 先计算任务数并开启 NDJSON 流，再逐模型发出 `model_start`，执行到该模型时才把名称转换为 `Llm`。Go 的 `Prepare` 在开启流之前一次校验所有模型，遇到第二项无效即返回错误。HTTP 层此时返回 500，第一项完全没有开始，所以调用、记录和文件都是 0。已存在的流内报错逻辑没有执行机会。[整批预校验](../backend/internal/evals/runner.go#L54) · [HTTP 响应与错误分支](../backend/internal/httpapi/evals.go#L72) · [逐模型执行位置](../backend/internal/evals/runner.go#L296) |

### 影响范围

- **F10（AC4、AC5）** 影响 OpenAI Responses 兼容网关的流式候选及等待它的生成请求。正常候选的 HTML 已保存。本次证据覆盖响应已经开始、随后停发字节的场景。
- **F11（AC7）** 影响通过代理生成并引用本机素材的历史页面。重启后页面正文仍在，原地址下线就会缺图。已实测默认配置下 Python 保留 8/8 张、Go 保留 0/8 张。配置显式匹配代理地址时，两端均保留 8/8 张。此次修复面向新写快照，归档中已经缺失的副本须有原图才有可能恢复。
- **F12（AC2、AC8）** 已证实流式批次在有效模型在前时拿不到原本可生成的产物。无效模型在前时两端都没有产物，报错协议仍有差异。普通 HTTP 与 CLI 复用了 Go 的准备函数；普通 HTTP 混合列表的双端产物本轮没有实测。

### 最小修复方案

1. **F10**　在 `internal/providers/openai.go` 的 Responses 成功响应正文上加入 600 秒空闲读取限制，必要的读包装放在同包。只在等待底层读取时计时，每次读到字节后下一次读取重新计时，覆盖一个 SSE 事件被拆成多段的情形。限时结束时中断当前请求的阻塞读取并返回可区分的读超时错误；正常完成、上层取消与超时竞争时，按实际结束原因收尾并回收计时器。沿用引擎的空输出失败路径和整组已有的部分成功逻辑。针对这一错误分别对齐两处对外结果：历史值为 `httpx.ReadTimeout`，WebSocket 的 `variantError` 显式含 `"value":""`。Go 事件结构的 `omitempty` 会省略空值，须在该错误的消息映射和 WebSocket 输出处局部处理。改动涉及 OpenAI 读路径、`internal/generation/run.go` 的候选错误映射及 `internal/httpapi/generate.go` 的帧输出。其他提供商继续走各自已有路径。[现有引擎失败分支](../backend/internal/agent/engine.go#L230) · [事件字段](../backend/internal/agent/engine.go#L20) · [历史错误写入](../backend/internal/storage/recorder.go#L300)
2. **F11**　在 `internal/generation/run.go` 把本次生成工具所用的素材来源随候选传入记录器，在 `internal/storage/recorder.go` 和 `snapshot.go` 将其作为本次保存的只读参数。解析指向该来源的绝对 `/local-assets/` URL 时精确匹配协议、主机和端口，仅通过既有 `Store.ReadLocal` 复制素材目录内的文件，再复用已有的去重、相对路径改写和清单写入。已有配置来源和相对引用仍可识别。请求的代理地址只在该次本地素材匹配中使用；远程下载继续使用已批准的公网和服务端可信内网来源，多个并发代理请求各用各的来源。[本地文件读取](../backend/internal/assets/store.go#L183) · [记录器调用快照](../backend/internal/storage/recorder.go#L308)
3. **F12**　在 `internal/httpapi/evals.go` 区分流式入口的准备方式，复用 `internal/evals/runner.go` 的公共任务计数、会话解析和分组。流式准备保留输入顺序、任务数和各组的模型校验结果。遇到无效模型时，把错误留到该组发出 `model_start` 后交回已有的 NDJSON `error` 分支，到此停止。只有通过校验的组可以创建输出目录、启动模型或写文件。差量计数限定在既有会话或结果目录内，未经验证的模型名不得成为任意文件路径。前面有效项的进度、HTML 和历史均按现有路径即时保存。空模型列表等请求级错误仍在开流前处理，普通 HTTP 和 CLI 继续使用原准备入口。[流内错误发送](../backend/internal/httpapi/evals.go#L93) · [执行模型组](../backend/internal/evals/runner.go#L188)

### 回归测试方法

1. **F10**　给 OpenAI 正文读取测试使用短时限，分别覆盖首段后完全沉默、单个事件分多次来字节且总时长超过时限、正常 EOF 和客户端主动取消。在默认 600 秒的正式双端复验中重放原四候选输入，不恢复上游也应收到 3 条完成和 1 条含空字符串的失败帧，关闭码 1000。按原 ID 重启核查 3 个成功、1 个 `failed`、历史错误文本及恰好三份完整 HTML。以事件及终态判断，不要求两端调度时间逐毫秒相同。
2. **F11**　按上一阶段的域名、可直连 IP 和匹配配置三种条件复验。生成时检查原图字节，在代理停止并隔离原图后，重启并按原 ID 取历史 HTML、相对素材及清单。默认配置下两种代理地址合计须保留 8/8 张图片，匹配配置下也须保留 8/8 张。补一组并发的不同代理来源，对照同名但不同来源的引用；复跑已有素材目录约束和可信来源用例。
3. **F12**　通过真实流式入口分别提交仅有效、有效在前、无效在前三种列表，检查 HTTP 状态、NDJSON 顺序及错误消息、模型调用次数、磁盘产物与重启后的记录。有效在前应为 HTTP 200，依次出现 `start → model_start → task_complete(success=true) → model_start → error`，有效项调用一次，保留一份与正常对照字节相同的 HTML 和一条 `completed` 记录。无效在前应收到 `start → model_start → error`，调用及产物均为 0。另复跑空列表、有效组的差量跳过、会话、普通 HTTP 与 CLI 现有用例。

本阶段只更新根因与方案记录。下一阶段为 **Fix（F10、F11、F12）**，待用户确认。

## Fix　F10、F11、F12　2026-11-27

用户确认按上一阶段的最小方案修复。改动针对已经复现的 OpenAI 流空闲读取、代理来源的本地快照、流式评测逐模型错误。以下为代码和测试用例的变更记录，运行结果留待 Verify。[修复前的双端证据](../../STC-Go迁移-Python基线/Go后端复现-F10-F11-F12-20261127.zip)

### 修改了哪些文件、每个文件修改了什么

| 涉及项 | 文件 | 本次修改 |
| --- | --- | --- |
| F10 | [providers/openai.go](../backend/internal/providers/openai.go) | 给单次 Responses 请求分配可取消的上下文。成功响应正文的每次底层读取有独立的 600 秒空闲时限。计时器只在等待读取时运行，到期时取消这次请求，通过错误类型区分读超时和调用方取消。 |
| F10 | [providers/session.go](../backend/internal/providers/session.go) | 解析 SSE 时直接传播该读超时，不用尚未收齐的事件覆盖原错误。 |
| F10、F11 | [generation/run.go](../backend/internal/generation/run.go) | 为读超时选择 Python 的空实时错误消息；把候选实际使用的素材库地址传入运行记录器。 |
| F10 | [httpapi/generate.go](../backend/internal/httpapi/generate.go) | 在空消息的 `variantError` 帧中显式序列化 `value`，历史记录仍从错误对象取得 `httpx.ReadTimeout`。 |
| F11 | [storage/recorder.go](../backend/internal/storage/recorder.go) | 候选运行信息携带素材地址，结束时将它交给本次快照保存。 |
| F11 | [assets/snapshot_client.go](../backend/internal/assets/snapshot_client.go) | 让存储包可以复用已有的协议、主机和有效端口规范化函数。 |
| F11 | [storage/snapshot.go](../backend/internal/storage/snapshot.go) | 额外识别与当前候选素材来源一致的绝对引用，沿用 `ReadLocal` 和已有复制、改写流程。不同来源的完整 URL 避免被同名相对路径的替换误改。 |
| F12 | [evals/runner.go](../backend/internal/evals/runner.go) | 流式准备保留各组校验结果，发出对应 `model_start` 后报告模型错误。已完成的组沿用原写盘路径。没有会话时，差量计数在结果目录范围内读取已有输出，兼容已下线模型的旧文件。 |
| F12 | [httpapi/evals.go](../backend/internal/httpapi/evals.go) | 流式入口选用逐模型报错的准备方式并复用 NDJSON 错误输出，普通 HTTP 和 CLI 沿用原准备入口。 |
| F10 | [providers/openai_timeout_test.go](../backend/internal/providers/openai_timeout_test.go)（新增） | 用 Go 虚拟时钟和可取消的响应体，经实际 OpenAI 适配器驱动流读取。 |
| F11 | [storage/snapshot_test.go](../backend/internal/storage/snapshot_test.go) | 增加并发候选经记录器保存历史 HTML 和本地图像的测试，调整原素材来源用例的调用参数。 |
| F12 | [httpapi/contract_test.go](../backend/internal/httpapi/contract_test.go) | 增加混合模型列表的 HTTP、进度、实际文件、重新打开数据库的对照，以及已下线模型旧产物的差量计数用例。 |
| 阶段记录 | [迁移需求与验收记录](Go后端迁移需求.md) | 追加本节，记录本轮修改、回归覆盖与下一阶段。 |

### 补充了哪些回归测试

- **F10**　虚拟时钟直接使用生产的十分钟阈值。用例覆盖首段后沉默、事件行未齐时沉默、一个事件分三段且历时十二分钟、正常 EOF，以及调用方先取消。断言结束原因、已收到的文本和实际虚拟耗时。
- **F11**　两个并发候选共用同一个快照对象，分别保存来自各自代理的绝对引用和同名相对引用。断言历史文件内容、相对路径和复制的字节，另检查不同主机、协议和端口的引用。
- **F12**　同一张图分别提交仅有效、有效在前、无效在前三种模型顺序，通过 HTTP 处理器检查状态、逐行事件、模型索引、错误原文、调用次数、评测文件字节及数据库重开后的记录。差量用例覆盖已下线模型已有输出时的跳过计数和流内报错。

**是否存在未完成项。** 本阶段计划内代码与回归用例均已写入。构建、Go 测试、竞态检查，以及修复后的 Python／Go 双端复验均待 Verify。实际 600 秒停发、代理离线及重启后的原 ID 和图片字节仍以正式复验为准。

**可审阅 diff。** 补丁相对本次 Fix 开始时的工作树生成，包含新增测试文件和本节记录。[F10、F11、F12 增量补丁](../../STC-Go迁移-Python基线/Go后端Fix-F10-F11-F12.patch)

下一阶段为 **Verify（F10、F11、F12）**，待用户确认。

<a id="verify-f10-f12"></a>

## Verify　F10、F11、F12 修复后复验　2026-11-27

**结论：F10 PASS，F11 FAIL，F12 PASS。** F11 的单代理故障在原复现条件下已通过；方案要求的双代理并发对照仍出现历史缺图。本批未通过整体复验。已核对修复前归档和 Fix 补丁，在临时源码副本上应用补丁后，全部 121 个后端输入与当前工作区一致。下列 10 组 Python／Go 对照全部重新运行，模型、图片与数据库均使用隔离的本机测试数据。[本轮实测归档](../../STC-Go迁移-Python基线/Go后端复验-F10-F11-F12-20261127.zip) · [修复前对照](../../STC-Go迁移-Python基线/Go后端复现-F10-F11-F12-20261127.zip)

### 按验收标准核对

| 验收项 | 本轮结果 | 验证依据 |
| --- | --- | --- |
| AC1 独立运行 | NOT RUN（完整部署） | 当前 macOS Go 二进制用于全部双端对照。无 Python 环境及 Compose 部署属于早期验收，本轮未重跑。 |
| AC2 接口协议 | PASS（F10、F12 指定事件及状态） | F10 两端的失败帧均显式含空字符串 `value`，关闭码 1000。F12 三种模型顺序均返回 HTTP 200 NDJSON，逐行对照事件顺序、索引、完成计数和错误消息。已登记的 F20 仍可见：无会话首帧的 `eval_session_name` 在 Python 为 `null`，Go 省略。该差异另案保留。 |
| AC3 输入与提示词 | N/A（无专项验收项） | 双端使用相同的文字和上传 PNG，Go 既有提示词用例随全量测试执行。 |
| AC4 模型流 | PASS（F10） | 一个候选收到首段 HTML 后上游保持连接且不再发送字节，其他三个正常完成。按首段写出至整组收到关闭计时，Python 为 600.381 秒，Go 为 600.030 秒，均先自然结束再放行上游。修复前 Go 到 630.005 秒仍未关闭。 |
| AC5 实时生成 | PASS（F10） | 两端均收到 3 条 `variantComplete`、1 条 `variantError`，失败帧关联正确候选。正常对照均收到 4 条完成。重启后按原 ID 查询，沉默组各有 3 个 `completed` 和 1 个 `failed`，历史错误均为 `httpx.ReadTimeout`。三个成功输出返回 200 且内容完整，失败输出返回 404，磁盘上无失败候选的最终 HTML。 |
| AC6 素材工具 | PASS（F11 前置步骤） | 通过真实工具返回的地址生成页面；代理在线时，逐次请求均能取回上传的 98 字节 PNG。历史快照结果列于 AC7。 |
| AC7 历史素材与重启 | **FAIL（F11 并发）** | 单代理的域名、IP 两种入口合计：默认素材配置两端各取回 8/8 张，显式匹配代理时也各取回 8/8 张。两个代理同时提交同一 PNG 后，Python 重启取回 8/8 张，Go 只取回 4/8 张。 |
| AC8 流式评测 | PASS（F12） | 有效模型在前时，两端均先发出 `task_complete(success=true)`，再发第二项的 `model_start` 和具体 `error`，随后结束。有效模型调用一次，保留一份字节相同的完整 `fixture_0.html` 和一条可按原 ID 查询的 `completed` 记录。无效模型在前，两端均为零调用、零产物。仅有效模型，两端均正常完成一次。 |
| AC9 回归与端到端 | PASS（Go 测试）；NOT RUN（浏览器全链路） | Go 全量、专项和竞态测试通过。双端真实 HTTP、WebSocket、代理和持久化链路的失败单列 AC7。前端生成至导出、Compose 和真实付费服务未重跑。 |

**F11 失败证据。** 在同一个应用实例前启动代理 A 和 B，两个请求上传同一张 PNG。待 A 的四个候选已到达模型后提交 B，八个候选全部到达后才允许模型回复。每个候选都实际调用 `save_assets`，并将工具返回的 URL 原样写入页面。预期代理下线、原图移走且应用重启后，A、B 两组的原历史页各能读回四张原图。实际两端的八个候选都成功完成，HTML 在重启后均可打开。Python 的 A、B 两组各取回 4/4 张原图。Go 的 B 组取回 4/4 张，A 组为 0/4；四条原记录的历史素材接口均返回 404，素材清单记录 `remote/failed`，页面保留离线的代理 URL。归档的 `evidence/F11-concurrent-{python,go}.json` 保存了逐个原 ID、工具返回值、在线取图响应、重启后引用和对应清单。

### 检查结果

| 检查 | 结果及依据 |
| --- | --- |
| Type Check | PASS。Go 1.26.11 执行 `go build ./...`。 |
| Lint | PASS。`go vet ./...` 成功，12 个改动的 Go 文件执行 `gofmt -l` 无输出。 |
| Existing Tests | PASS。`go test -count=1 ./...` 共 14 个有测试的包通过，71 个顶层测试通过，含子测试共 264 条通过记录。3 个包无测试文件，1 个由父测试启动的子进程夹具在主进程内按设计跳过。 |
| 与本次需求相关的测试 | Go 专项 PASS（5 个包，11 个顶层测试，含子测试共 38 条通过记录）。10 组双端实测中，仅 F11 并发组未满足 Python 基线。 |
| Edge Cases | `go test -race -count=1 ./...` PASS（含子测试 264 条通过记录）。虚拟时钟的沉默、跨 12 分钟持续到字节、正常 EOF、调用方取消、差量计数，以及记录器并发用例均通过。真实双代理并发上传场景 FAIL，见 AC7。 |
| Build | PASS。为当前 macOS ARM64 构建 `server`、`dev`、`run-evals`、`image-evals`、`asset-benchmark` 五个命令。 |

证据包重新解包后，从事件、HTTP 响应、18 份 SQLite 备份及实际文件重算了三个结论，共核对两端 68 条重启后的原记录。归档 SHA-256 为 `928b7dacefc2623349e87a921639d4fb596d928e652424aa6d56557091ddbb33`。本轮未修改项目功能代码。失败已有双端端到端证据，下一阶段为 **Root Cause / 最小修复方案（仅 F11 的双代理并发历史缺图）**，待用户确认。

## Root Cause / 最小修复方案　F11 双代理并发历史缺图　2026-11-27

用户确认进入 F11 根因分析。本轮按原运行 ID 交叉核对了两端各 8 个候选的工具事件、原始 HTML、快照清单和重启后取图结果。当前 121 个后端输入与复验归档一致。[双端原始证据](../../STC-Go迁移-Python基线/Go后端复验-F10-F11-F12-20261127.zip)

### Root Cause

1. 两组上传的 98 字节 PNG 相同，按内容得到同一个暂存 ID。A 先暂存，B 在两组执行 `save_assets` 前写入了同名元数据。两端复验工作目录里的这份元数据都记录 B 的端口 59675。Go 的 `Promote` 读取该来源，成功写入本机素材目录后返回 B 的公开 URL。Python 的工具也采用暂存来源。两端各 8 个候选的工具成功事件和原始 HTML 均指向 B。[Go 暂存与转存](../backend/internal/assets/store.go#L96) · [工具成功结果](../backend/internal/agent/tools.go#L239) · [Python 基线](../../STC-Go迁移-Python基线/python-backend-f2e5bbd-a244bfc3.zip)
2. 首个影响交付的差异发生在快照保存。Python 依据页面的 `/local-assets/` 文件名从素材目录复制，A、B 各保留 4/4 张。Go 记录了候选的请求来源，却没有使用这个候选自己的工具刚成功保存素材的事实。A 的端口 59674 与工具返回的 59675 不匹配，A 的四份清单均为 `remote/failed`，重启后历史图片均返回 404。B 与工具来源一致，四份均为 `local/copied`。例如 Go 的 A 组原记录 `run_20261127_153625_90e26fd0` 与 B 组原记录 `run_20261127_153625_10b6949e` 引用同一个 URL，最终清单分类不同。[候选素材来源](../backend/internal/generation/run.go#L60) · [快照来源判断](../backend/internal/storage/snapshot.go#L142)
3. 上轮的并发记录器测试直接构造了各自的 HTML，再调用 `Recorder.End`。它验证了来自不同请求的来源能独立判断，未经过共享暂存和 `save_assets`，所以覆盖不到工具实际返回另一代理 URL 的情况。[现有并发对照](../backend/internal/storage/snapshot_test.go#L83)

### 影响范围

已证实的触发条件是同一实例、不同代理、相同图片，两次暂存都发生在工具转存前。两组都能生成完整页面，两个代理在线时也都能提供原图。故障影响 AC7 的历史快照独立性，原地址下线后，受影响的候选失去图片。单代理、F10 和 F12 沿用上一轮复验结果。此次方案针对新保存的快照，旧记录补图需另有原图。

### 最小修复方案

| 文件 | 拟议改动及必要性 |
| --- | --- |
| [storage/recorder.go](../backend/internal/storage/recorder.go#L234) | 利用每个候选已有的 `ToolEnd`。仅从服务端执行的 `save_assets` 完整结果中，取出 `images` 数组内逐项 `status=ok` 的 `public_url`，登记该完整 URL 与其永久素材文件名的对应关系。一批中失败的条目跳过。映射只属于当前记录器，在 `End` 时传给快照。该处已经能拿到工具真实返回值，无需从模型文本推测，也无需改 SQLite 或持久化结构。 |
| [storage/snapshot.go](../backend/internal/storage/snapshot.go#L98) | 保存 HTML 时，先识别完整命中上述映射的图片引用，使用其中经过校验的 `/local-assets/` 单一文件名调用既有 `Store.ReadLocal`，复用复制、去重、相对路径改写和清单。只处理已登记的具体素材；其他引用沿用现有的本地来源判断和远程抓取规则。工具返回值及原始 `final.html` 继续与 Python 对齐，历史副本使用 `assets/…`。 |

上述改动保留暂存 ID、`Promote` 的旧元数据来源语义以及用户已批准的远程图床范围。现有测试明确要求一份只含旧 `asset_base_url` 的元数据仍能返回原公开地址。[旧元数据兼容用例](../backend/internal/assets/processing_test.go#L127)

### 回归测试方法

1. 在 [storage/snapshot_test.go](../backend/internal/storage/snapshot_test.go#L83) 增加候选级回归。用同一暂存目录和永久素材目录，让 A、B 先后暂存同一张 PNG，再转存，用实际返回的 B 地址驱动工具完成回调并写入页面。断言 A 的快照包含逐字节相同的图片、相对引用和 `local/copied` 清单。另一个没有这条成功工具结果的 A 来源候选、同一工具批次中的失败项，以及同主机另一文件应继续按原来源规则处理，以检查候选之间和文件之间的隔离。
2. 在 Verify 重放原双代理端到端用例。保留两端的工具 URL 和原始 HTML 作对照。停掉两个代理、移走测试原图并重启后，按 8 个原运行 ID 读取历史 HTML 及其实际图片引用。验收目标为 Python、Go 的 A、B 两组各 4/4，全部图片 HTTP 200，字节与原 PNG 一致。复跑单代理默认与匹配配置、旧元数据和现有素材来源用例。

本阶段只更新分析记录。下一阶段为 **Fix（仅 F11 双代理并发历史缺图）**，待用户确认。

## Fix　F11 双代理并发历史缺图　2026-11-27

用户已确认本次 Fix。修改前核对了上轮 Verify 归档中的 121 个后端输入，哈希均与工作区一致。

### 修改了哪些文件、每个文件修改了什么

| 文件 | 修改 |
| --- | --- |
| [storage/recorder.go](../backend/internal/storage/recorder.go) | 每个候选从自己成功执行的 `save_assets` 完整结果中，登记逐项成功的公开 URL 及其素材文件名。结束时把该映射传给自己的快照。 |
| [storage/snapshot.go](../backend/internal/storage/snapshot.go) | 页面使用工具返回的另一代理地址时，完整命中的引用通过已有的 `Store.ReadLocal`、复制和去重逻辑归档。按每处引用的位置改写历史副本，避免同页带查询串等后缀的其他地址被连带改写。 |
| [storage/snapshot_test.go](../backend/internal/storage/snapshot_test.go) | 使用外部测试包调用生产的工具和记录器，增加共享暂存场景。原有测试改为通过运行 ID 定位快照目录。 |
| 本文档 | 记录本轮改动、回归用例、增量 diff 和待确认阶段。 |

### 补充了哪些回归测试

`TestHistorySnapshotUsesCandidatesSavedAssets` 使用同一张 98 字节 PNG，由 A、B 依次暂存，再让两个候选分别调用真实的 `save_assets`。用例要求二者均返回 B 的 URL，原始 HTML 保留该地址，历史副本及清单指向字节一致的本地图片。用例还断言了重复 CSS 引用和相对引用去重、同批失败素材、另一主机的同名文件、带查询或片段的地址、文件名前缀相同的另一地址，以及未执行工具的第三个候选。

**是否存在未完成项。** 本阶段的代码与回归用例已写入。新用例、构建、全量和竞态测试，以及 Python／Go 在代理下线、原图移走并重启后的 8 条原记录对照，均待 Verify。F11 的 AC7 阻塞状态仍为待复验。

**可审阅 diff。** [本轮四个文件的增量补丁](../../STC-Go迁移-Python基线/Go后端Fix-F11-双代理并发历史图片.patch)

下一阶段为 **Verify（仅 F11 双代理并发历史缺图）**，待用户确认。

## Verify　F11 双代理并发历史图片　2026-11-30

**F11 PASS。** 双代理上传同一张 PNG，八个候选全部到达模型后再执行工具。Python 和 Go 的八个候选都实际收到代理 B 的素材 URL，原始 HTML 也都使用该地址。停掉两个代理、移走原图并重启后，两端均按原运行 ID 从历史页取回 8/8 张图片。原素材接口此时均返回 404。每个历史页的实际图片引用均返回 HTTP 200，98 字节与上传的 PNG 逐字节相同，清单均为 `local/copied`。[本轮实测证据](../../STC-Go迁移-Python基线/Go后端复验-F11-双代理并发历史图片-20261130.zip) · [修复前对照](../../STC-Go迁移-Python基线/Go后端复验-F10-F11-F12-20261127.zip)

| 历史图片 | 上轮 Python | 上轮 Go | 本轮 Python | 本轮 Go |
| --- | --- | --- | --- | --- |
| 双代理 A 组 | 4/4 | 0/4 | 4/4 | 4/4 |
| 双代理 B 组 | 4/4 | 4/4 | 4/4 | 4/4 |
| 单代理域名或 IP，分别使用默认或匹配的素材地址 | 16/16 | 16/16 | 16/16 | 16/16 |

### 按验收标准核对

| 验收项 | 本轮结果 | 验证依据 |
| --- | --- | --- |
| AC1 独立运行 | NOT RUN（完整部署） | 本轮使用 macOS ARM64 构建和启动 Go 服务。无 Python 环境与 Compose 部署未重跑。 |
| AC2 接口协议 | PASS（F11 路径） | 按原 ID 访问历史输出和素材。页面及其图片返回 200，隔离原图后的原素材接口返回 404。 |
| AC3 输入与提示词 | N/A | 使用固定图片和指令触发双端处理，完整提示词矩阵属于其他验收范围。 |
| AC4 模型、用量与预算 | N/A | 固定 SSE 回放仅用于控制工具调用时序。 |
| AC5 实时生成 | PASS（F11 场景） | 双代理下每端先观测到 8 条 `running` 原记录。每个请求的四个候选均发出 `variantComplete`，关闭码均为 1000，重启后 8 个原 ID 均为 `completed`。 |
| AC6 工具、截图与导出 | PASS（素材保存） | 实际执行 `save_assets` 和 `create_file`。双端工具返回相同的 B 地址，两个代理在线时均提供原图字节。 |
| AC7 历史数据续用 | **PASS（F11）** | 双代理逐端各核对 8 条，四个单代理对照逐端各核对 16 条。共 48 条原记录，交叉核对了 SQLite、工具事件、原始及历史 HTML、素材清单、HTTP 结果和副本。 |
| AC8 评测与命令 | N/A | 本轮未重放评测业务。 |
| AC9 回归与端到端 | PASS（后端）；NOT RUN（浏览器全链路） | 当前源码的 Go 全量、专项、竞态与构建通过，真实 HTTP／WebSocket 和进程重启的双端对照通过。浏览器生成至导出和真实付费模型服务未重跑。 |

### 检查结果

| 检查 | 结果及依据 |
| --- | --- |
| Type Check | PASS。Go 1.26.11 执行 `go build ./...`。 |
| Lint | PASS。`go vet ./...` 退出码 0，三个改动文件执行 `gofmt -l` 无输出。 |
| Existing Tests | PASS。`go test -json -count=1 ./...`，14 个包、72 个顶层测试通过，含子测试共 268 条通过。3 个包无测试文件，1 个子进程夹具在父进程内按设计跳过。首次运行的 PATH 未含 HEIF 解码器，加入主机已有的解码器重跑后，HEIF 用例通过。 |
| 与本次需求相关的测试 | PASS。7 个顶层 Go 专项测试、含子测试 12 条通过，覆盖共享暂存、工具结果按候选隔离、旧素材元数据和来源判断。双端各重放双代理及四种单代理场景。 |
| Edge Cases | PASS。`go test -race -json -count=1 ./...`，含子测试 268 条通过。专项对照还覆盖同批失败条目、同名异来源、查询串或片段、重复 CSS 引用与相对引用去重。 |
| Build | PASS。`go build -o <临时目录>/bin/ ./cmd/...` 构建全部五个命令，最终 `server` 的 SHA-256 与实际回放所用二进制一致。 |

本轮仅更新验收记录和证据。121 个后端输入与实测源码副本一致，反向应用本轮补丁的后端部分后，逐项与上轮输入哈希吻合。归档已重新解包并离线复算，SHA-256 为 `2c64f5928bbd66d8329bbf9e0961f8ad59aa1b052136323ccd87dbe014f0a8d7`。

下一阶段为 **Review（仅 F11 双代理并发历史缺图的独立只读复审）**，待用户确认。

## Review　F11 双代理并发历史缺图独立只读复审　2026-11-30

**原缺图场景通过。本轮修复暂缓最终签收，有一项 Minor 待核实。** 独立审查者读取了修复方案、完整增量、相关实现、测试以及修复前后的归档。当前 121 个后端输入与 Verify 归档一致。对照两个代理均下线、原素材接口返回 404 后的原运行 ID，Python 的 A、B 两组均为 4/4，Go 的 A 组从 0/4 恢复到 4/4，B 组保持 4/4。历史 HTML 中的实际引用可读取 98 字节原 PNG，清单为 `local/copied`。四个单代理对照每端合计 16/16。[修复增量](../../STC-Go迁移-Python基线/Go后端Fix-F11-双代理并发历史图片.patch) · [复验归档](../../STC-Go迁移-Python基线/Go后端复验-F11-双代理并发历史图片-20261130.zip)

### Minor　相对图片处理地址里的素材参数可能被误改

- **文件和位置**　[引用边界判断](../backend/internal/storage/snapshot.go#L104)、[写入历史 HTML](../backend/internal/storage/snapshot.go#L194)。
- **问题是什么**　若 `U` 为当前候选成功保存素材后得到的完整地址，快照扫描 `<img src="/thumbnail?src=U">` 时，会把参数前的等号视作独立引用的起点。按代码推演，历史 HTML 会写成 `/thumbnail?src=assets/…`。
- **什么情况下触发**　候选来自 A，工具返回 B 的地址，页面将该地址原样放到相对图片处理路由的查询参数末尾。
- **为什么是问题**　修复前 Go 在这一跨来源分支保留原参数。若部署中的图片处理路由只接受绝对源地址，历史页可能缺图。Python 基线从静态实现看也会替换这段子串。此发现涉及本轮已确认的“仅完整命中图片引用”约束。现有归档未覆盖嵌套参数，尚无实测证明它阻塞交付。
- **建议如何修复**　先在同一历史页对照直接引用和路由参数，核对实际 HTML、路由收到的参数以及取图结果。若确认有影响，可按 HTML 属性或 CSS `url()` 中完整的图片地址判定是否改写，并补充该对照。

### 六项审查结果

| 检查 | 本轮结论 |
| --- | --- |
| A　Correctness | 直接引用的保存、归档和重启读取均有逐条证据；嵌套参数的匹配边界见上述发现。 |
| B　Regression | 原始 HTML 和工具返回地址保留。对比修复前 Go，当前实现可能改写此前保留的嵌套参数。 |
| C　State / Async | 各候选独立持有映射，工具执行、结果登记和结束回调按序进行；已有全量竞态检查通过。 |
| D　Type / Error Handling | 登记取自服务端工具的完整结果，逐项筛选成功状态和有效 URL，文件名检查及 `Store.ReadLocal` 继续限制读取范围。 |
| E　Performance | 同一文件复用已归档副本。未发现本次修改导致重复复制图片或额外网络抓取的性能问题。 |
| F　Maintainability | 素材记录限于记录器与快照，沿用现有持久化结构。手工判断 URL 边界的具体局限已列入同一发现。 |

审查者未修改代码、未启动新复现。下一阶段为 **Reproduce（仅核实嵌套参数是否使历史图片失效）**，待用户确认。

## Reproduce　F11 历史页缩略图查询参数　2026-11-30

**问题及来源。** F11 独立复审提出一项 Minor。候选从另一代理获得素材地址后，历史快照可能改写缩略图路由的查询参数。本轮核实该变化是否能使原本正常显示的图片失效。

**复现条件与步骤。**

1. 分别运行 Python 基线、最后一次 F11 修复前的 Go，以及当前 Go。两个 Go 版本分别核对了各自的 121 项源码输入，当前服务二进制与上轮 Verify 一致。两个代理提交同一张 98 字节 PNG；每端两组共八个候选全部到达模型后，再放行工具调用。
2. 将实际 `save_assets` 返回的代理 B 地址记为 `U`。每个候选通过 `create_file` 在同一页放入两张图，分别引用 `U` 和 `/thumbnail?src=U`。同源的测试缩略图服务按完整绝对地址读缓存，缓存来自代理 B 在线时的真实响应。给它该绝对地址返回原 PNG，给它相对参数返回 422。
3. Chrome 使用全新浏览器上下文，依次读取原 HTML、代理在线时的历史 HTML，以及停掉两个代理、移走原图并重启应用后的同一原 ID 历史 HTML。三个版本合计核对 24 个原 ID、72 次页面加载，记录每张图的实际 HTTP 结果、响应摘要、解码尺寸，以及缩略图服务实际收到的参数。

**预期结果。** 按已确认方案，历史页应归档直接引用的图片，并保留图片处理路由原有的参数语义。两张图均应能显示。原始页面是正向对照。

**实际结果与证据。** 三个版本的全部原始页面均可显示两张图。下表为代理下线、原图移走并重启后的成功显示数，每组共四条原记录。

| 版本 | A 组直接图片 | A 组缩略图 | B 组直接图片 | B 组缩略图 |
| --- | --- | --- | --- | --- |
| Python 基线 | 4/4 | 0/4 | 4/4 | 0/4 |
| F11 最后一次修复前 Go | 0/4 | 4/4 | 4/4 | 0/4 |
| 当前 Go | 4/4 | 0/4 | 4/4 | 0/4 |

在 A 组，修复前 Go 的缩略图服务收到完整 `U`，返回 200，Chrome 解码为 16 × 8。当前 Go 的服务收到 `assets/asset_093267f93b908c67e1c4843e.png`，返回 422，Chrome 解码尺寸为 0 × 0。这个变化在两个代理均在线时就可观测。重启后，当前 Go 的 8 张直接图片均返回 200，内容与原 PNG 逐字节相同，原素材接口返回 404。B 组的缩略图在修复前 Go 已经失效。[请求、响应、运行记录、实际 HTML 及离线核对脚本](../../STC-Go迁移-Python基线/Go后端复现-F11-缩略图嵌套参数-20261130.zip)

**核实结论及证据缺口。** A 组缩略图从 4/4 降至 0/4，确认了复审提出的条件性回归。原 F11 直接图片缺失已修复。当前 Go 的缩略图行为与 Python 相同；本项影响本轮已确认的“仅改写完整图片引用”约束，修复签收仍待处理。缩略图路由是测试部署提供的缓存服务；本轮没有实际部署采用该路由的证据。证据归档已解包并复算，SHA-256 为 `0c4a7ba4fb9e33a2d60831bea44b08dbfe472a5a61ec5f56c8cab47acc589e8e`。

下一阶段为 **Root Cause / 最小修复方案（仅 F11 缩略图嵌套参数）**，待用户确认。

## Verify　独立 Review 十三项　2026-11-30

对当前工作区的 121 个后端构建输入逐项核对摘要，包含未跟踪的 Go 文件。以冻结 Python 服务和固定上游复验。以下结果对应报告列出的触发条件。

| 原问题 | 本轮观察 |
| --- | --- |
| 半页后带类型的顶层错误 | 两端各收到 4 个 `variantError`，关闭码 4332。SQLite 四条均为 `failed`，没有 `final.html`。无类型顶层错误另有独立回放。 |
| 完整页在 `[DONE]` 后收到错误 | 两端各收到 4 个 `variantComplete`，关闭码 1000，四条均为 `completed`，磁盘 HTML 与预期逐字节相同。单候选失败和全部正常的对照也通过。 |
| 大整数比较 | 同一公开接口返回 `input[0].id`，差异值保留 9007199254740992 和 9007199254740993。 |
| 等待响应头 | Go 虚拟时钟验证三次尝试各限 600 秒，另测半帧后沉默。双端进程在 400 毫秒测试时限下每端共发起 12 次上游请求，四候选均失败并收尾。下文列出错误文本差异。 |
| 预览进程退出 | 杀掉浏览器子进程后，三个并发截图请求均返回可解码 PNG。 |
| Compose 前端地址 | 在 `zhihu` 的 Linux ARM64 容器中，Chrome 默认经前端同源代理请求 HTTP 与 WebSocket，4 个候选均完成，4 份最终文件与固定上游 HTML 摘要相同。配置 `.env.local` 后，HTTP 读到指定外部测试服务的独有记录，WebSocket 在另一个指定端口握手成功。 |
| 写接口内容类型 | 有效 JSON 以 `text/plain` 提交，设计规范和流式评测两端均返回 422。已核对设计规范列表为空，Go 的回归用例另断言评测调用为零。 |
| Claude 工具声明 | 捕获两端发出的完整工具声明，9 个逐项相同，每个均含 `eager_input_streaming: true`。 |
| 历史图与缩略图参数 | 两个代理下线、原素材移走并重启后，Go 的同一批原 ID 上直接图 8/8、缩略图 8/8，均解码为原图。冻结 Python 对照为 8/8、0/8。Go 满足此前确认的“仅改写完整图片引用”要求。 |
| 评测首帧 | 双端命名会话首帧返回实际 `eval_session_name`，无会话时均显式返回 `null`。 |
| 已知历史错误文案 | 连续发送 SIGTERM、SIGINT 后，两端均以 1012 关闭。重启后每端四条原记录的取消原因均为 `asyncio.exceptions.CancelledError`。模型错误回放的历史值均有 `openai.APIError: ` 前缀。 |
| 多轮预算 | 每轮 0.20 美元、15 轮累计恰好 3 美元时允许继续，另覆盖增加一个 token 的超额分支。 |
| 评测矩阵查询 | 无关历史行排除测试通过。对包含运行记录的库执行查询计划，显示 `idx_runs_input_sha` 按目标哈希查找。 |

**仍可复现的诊断差异。** 等响应头超时时，Go 从 HTTP 请求调用直接返回底层错误。前端事件和历史均含目标 URL 及 `net/http: timeout awaiting response headers`。Python 实时返回 `Request timed out.`，历史保存 `openai.APITimeoutError: Request timed out.`。此差异影响错误文本兼容性。两端均发出四个候选错误，关闭码 4332，重启后均无运行中记录或最终文件。

**验证范围。** Go 1.26.11 的构建及 vet 通过。普通和竞态两轮各通过 79 个顶层测试，含子测试各 279 个，唯一显式跳过项是父测试启动的子进程入口。热重载停机另跑 10 次通过。前端类型检查通过，真实 Chrome 完成上传、生成、编辑和下载 ZIP。前端 lint 仍报告已有的 19 个错误、6 个警告。Windows amd64 五个入口完成交叉编译，未在 Windows 运行。模型请求使用固定上游，未调用付费模型。

**Compose 构建和截图条件。** 该虚拟机约有 2 GB 内存，冷编译 SDK 时发生内核 OOM。仅缓存标准库和第三方包后，原 Dockerfile 的 Go 阶段在虚拟机内编译项目成功。运行阶段沿用原 Dockerfile，实际容器里的四个可执行文件均与原生构建的 SHA-256 一致。首次整栈截图测试在可用内存约 67 MB 时超时。仅重启后端后桌面和移动截图通过，并发恢复仍超时。暂时停止前端后两项均通过。恢复前端并用 Chrome 重载页面后，三个容器同时运行，浏览器退出后三个并发请求均返回 PNG，桌面和移动尺寸也通过。测试项目、缓存卷及引入的镜像已清理，原有三个容器、镜像及网络与启动前一致，`zhihu` 已恢复停机。

[复验归档，含原始事件、数据库快照、最终 HTML、测试与容器日志](../../STC-Go迁移-Python基线/Go后端复验-独立Review十三项-20261130.zip)　SHA-256 `48acdf431722776d1cc1197d0f521dc906e8ad03056fc3fe4bde1a45cf7116cf`。

## Fix / Verify　OpenAI 响应头超时文案　2026-11-30

上一轮 Verify 留下的响应头超时文案差异已修复。Go 的 OpenAI 适配器在 POST 失败时识别 HTTP/1.1、HTTP/2 等待响应头的传输错误，保留原始错误链。前端收到 `Request timed out.`，历史记录写入 `openai.APITimeoutError: Request timed out.`。

沿用上一轮相同的冻结 Python、网关脚本、请求和 400 毫秒回放时限。修复前再次复现 Go 在两个位置输出带 URL 的底层错误。修复后每端四个候选各收到一个与 Python 逐字一致的 `variantError`，SQLite 和原运行 ID 重启后的历史文本也逐条一致。每端共 12 次上游请求，关闭码 4332，四条均为 `failed`，没有最终 HTML。

新增回归分别断言真实 WebSocket 事件和 SQLite 历史，覆盖 HTTP/1.1、HTTP/2。两个协议在修改前均复现，修改后均通过。已有虚拟时钟测试继续验证每次等待 600 秒及三次尝试。Go 1.26.11 的构建、vet 通过，普通与竞态测试各通过 81 个顶层测试，含子测试各 283 个，另有一个由父测试启动的子进程入口显式跳过。[修复差异、双端原始事件、SQLite 快照和回归日志](../../STC-Go迁移-Python基线/Go后端复验-OpenAI响应头超时文案-20261130.zip)
