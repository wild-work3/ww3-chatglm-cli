# chatglm-cli（命令名 `glm2cli`）—— 智谱清言私有接口的 Go 命令行客户端

模块路径：`wild-work3/chatglm-cli`，入口在 `cmd/glm2cli`（所以 `go install` 产出的二进制就叫 `glm2cli`）。

本仓可单独克隆、构建、运行，无须检出其他 ww3 仓库；插件通过 IPC 接入主程序，构建时不依赖主程序。
单个可执行文件把 [chatglm.cn](https://chatglm.cn) 网页/IDE 私有接口暴露成命令行：
**输入提示词 → 持续输出 JSONL 事件流**，多轮对话靠显式传 `--cid`（conversation_id）续接。
人和 agent 共用命令式契约：命令名在前、开关跟在命令后；正常运行时 stdout 只放数据、日志走 stderr。

> 上游逆向资料（**可选参考，非构建依赖**）：[`PROTOCOL.md`](https://github.com/pyichiban/chatglm2api/blob/main/docs/PROTOCOL.md)、
> [`生图协议与实操.md`](https://github.com/pyichiban/chatglm2api/blob/main/docs/%E7%94%9F%E5%9B%BE%E5%8D%8F%E8%AE%AE%E4%B8%8E%E5%AE%9E%E6%93%8D.md)。
> 本 CLI 的设计与实测结论：[`docs/glm2cli设计.md`](docs/glm2cli设计.md)。
> Python 侧同协议实现（共用同一份凭据文件格式）：[`pyichiban/chatglm2api`](https://github.com/pyichiban/chatglm2api)。

## 1. 构建与安装

> 在**本仓根目录**执行；Go 依赖为标准库与 `golang.org/x/image`（参考图解码/拼版），
> Go 构建时按 `go.mod` 获取后者，协议依赖已 `go mod vendor` 随本仓提交，无需另行克隆或联网。

```bash
go test ./...                         # 离线单测（真实帧回放，不发网络请求）
bash build.sh                         # 只构建本机平台，Windows → dist/chatglm-cli.exe
bash build.sh --zip                   # 另打 glm-<version>-<os>-<arch>.zip 插件包
# 如需装入 GOBIN，在本仓执行（产出名按 Go 入口目录叫 glm2cli）：
go install ./cmd/glm2cli
```

`--target os/arch` 仅供 CI 构建目标平台使用；本地日常构建不交叉编译。
本仓 `go.mod` 的路径为 `wild-work3/chatglm-cli`（首段无点），不能用远程 `go install …@latest`；
请克隆本仓后执行上面的本地命令。

> **构建产物名**：`bash build.sh` 产 `dist/chatglm-cli.exe`（ww3 交付物约定名）。
> `go install ./cmd/glm2cli` 仍按 Go 规则产 `glm2cli`，两者是同一个程序的两种命名。
> `scripts/build.sh` 保留为兼容垫片，直接转调仓根 `build.sh`。

需要作为全局命令时，将本仓构建出的二进制复制到自己的 `PATH` 目录；作为 ww3 插件时则由主程序安装、按需拉起。

## 2. 取凭据（唯一的入参入口）

清言没有可编程登录接口，凭据只能由用户从浏览器取出：

1. 浏览器登录 <https://chatglm.cn>，`F12` → `Application` → `Storage` → `Cookies` → `https://chatglm.cn`；
2. 复制 **`chatglm_refresh_token`** 的值（它才是根凭据，access token 自动换取）；
3. 用 `login` 导入到本工具的数据目录（`<data>/auths/`，可续期并原子写回）。**不把 token 放进命令行参数或仓库文件**：

```bash
# 在本机终端手工输入 refresh_token 后按回车；不要在仓库内保存明文凭据
./dist/chatglm-cli.exe login --data ./data
```

新安装使用 `--data` 指定数据根；凭据在 `<data>/auths/<标识>.json`，便利命令用 `--auth <标识>` 选择。
旧版 `glm_credential.json` / `GLM_*` 环境变量只作为读取兼容，不是新安装的推荐路径；
与 Python 侧共用旧凭据文件时，未知 JSON 字段会保留。

## 3. 命令一览

```
chatglm-cli call                    ww3 JSONL IPC（缺省命令）
chatglm-cli manifest / ping          插件清单 / 控制面自检
chatglm-cli chat --prompt <文字>      流式对话（JSONL 事件）
chatglm-cli images --prompt <文字>    生图（经同一 IPC 实现）
chatglm-cli user / models / agents   用户信息 / 模型 / 内置智能体
chatglm-cli auth / login             凭据校验 / 导入
chatglm-cli conv-list / conv-show / conv-history / conv-rename / conv-delete / conv-stop / conv-read
chatglm-cli raw / schema / version   上游调试 / 机器契约 / 版本信息
```

会话子命令：

```
conv-list      [--agent ID] [--grep 关键词]             会话列表（内部翻页）
conv-show      --cid CID                              会话详情
conv-history   --cid CID                              消息历史
conv-rename    --cid CID --title 标题                 改标题
conv-delete    --cid CID [--cid CID …] --yes          批量删
conv-stop      --message-id ID                        中止生成
conv-read      --message-id ID                        标记已读
```

### chat 的 flag

| flag | 说明 |
|---|---|
| `--prompt` | 提示词；`-` 或缺省时从 stdin 读。**不接受位置参数或 `-p` 简写** |
| `--cid` | **conversation_id（24 位小写 hex）**。省略 = 新会话（服务端懒创建，ID 从首帧回传） |
| `--agent` | `main`(默认) \| `drawing` \| `read` \| `video` \| `study` \| 裸 assistant_id |
| `--model` | `selected_model`，默认 `glm-5.3-flash`（`models` 可查枚举） |
| `--mode` / `--effort` | 原样透传 `chat_mode` / `reasoning_effort`（映射见「已知缺口」） |
| `--web=false` | 关闭联网检索（默认开） |
| `--ratio` | 生图比例 `1:1\|3:4\|4:3\|9:16\|16:9`；给了它就自动切 `drawing` agent |
| `--title` | 新会话首轮答完顺手改名（「增 + 改」一次做完） |
| `--style` / `--scene` | 生图风格/场景，**实测已失效**，仅透传 |

命令级开关以 `./dist/chatglm-cli.exe <command> --help` 为准；通用开关包括 `--data --auth --config --base-url --proxy --timeout --debug --insecure`。
`--version` 可放任意位置；未提供 `-V` 简写（裸 `-h` 仅用于帮助）。`--proxy` 未给时按环境配置代理。
`--timeout` **只作用于非流式请求**（含凭据刷新）；对话流刻意不设任何超时（带超时会把长回答掐断且没有终止帧）。

`raw` 用于本地调试上游接口，详细开关见 `chatglm-cli raw --help`；请优先用离线样例排查，
不要对真实上游批量探测。

> git-bash 会把 `/` 开头的参数换码 ⇒ `--path` 请写 `chatglm/…`（不写前导斜杠），或 `MSYS_NO_PATHCONV=1`。

## 4. 用法示例

**人**

```bash
./dist/chatglm-cli.exe chat --prompt "用一句话介绍你自己"  # 流式事件
printf '很长的多行提示词\n第二行' | ./dist/chatglm-cli.exe chat  # stdin
./dist/chatglm-cli.exe chat --cid 6ad16e02581cc70756919ade --prompt "继续"
./dist/chatglm-cli.exe chat --ratio 3:4 --title 猫 --prompt "戴礼帽的橘猫"
./dist/chatglm-cli.exe user | jq .data.left_score
./dist/chatglm-cli.exe conv-list | jq -r 'select(.type=="item").data.title'
```

### 4.1 `images` 一键生图（阻塞直到完成或出错）

```bash
# 文生图（无参考图，走画图 agent，一次最多 4 图）：
./dist/chatglm-cli.exe images --prompt "一只戴黑色礼帽的橘猫，扁平插画" --out-dir ./out

# 参考图生图：一个 --ref 对应一张，不做逗号切分；按给出顺序编号 reference1、reference2
./dist/chatglm-cli.exe images --out-dir ./out \
  --prompt "让 reference1 和 reference2 同框交谈，保持各自身份特征" \
  --ref whale.jpg --ref vesna.jpg
```

内部流程（每步都有 item 进度事件）：

1. **拼版**（仅当有参考图）：**单行左右布局**（N 不限）—— 所有参考图等高、从左到右排列，
   单元图高二分搜索最大化（目标 ≤480w，上游 500w 硬约束留余量；单图放大上限 4 倍）；
   每张参考图外围画**方形外框**（画在图像外侧，不遮像素），**标注条在框内、图像正下方**
   （`reference1..N`，归属无歧义），框间留白 40px；
   提示词前自动注入硬编码约束「不要复刻参考图的排版样式」（见 contract.json prompt_prefix）；
2. **上传图床**：file.sang.pub `meitu` 通道（落地 meitudata.com 大陆 CDN），失败自动回退
   `icve` 通道；raw binary body（multipart 会被存成信封，勿改）；
3. **智能编辑**：`POST drawing-api/v1/image/reference`（17~22s 同步；单图接口；输出比例跟随输入图；
   **`rm_label_watermark` 写死 true** —— 实证 false 产物带「清言·AI生成」角标，永不产带水印图）；
4. **下载保存**：`--out` 为目录或 `.jpg` 文件路径，默认当前目录按时间戳命名；非 JPEG/PNG 直接报错。

> 提示词里用 `reference1`/`reference2` 指代对应参考图；**要明确“只画哪张/画哪几张”**，
> 否则模型可能照搬拼版的左右布局。两个服务都是免费匿名第三方，参考图勿含敏感内容。

**agent（无 TTY、只靠契约与退出码）**

```bash
CID=$(./dist/chatglm-cli.exe chat --prompt "你好" | jq -r 'select(.type=="meta").conversation_id')
./dist/chatglm-cli.exe chat --cid "$CID" --prompt "我上一个问题是什么" >> trace.jsonl
./dist/chatglm-cli.exe conv-rename --cid "$CID" --title "已处理"
./dist/chatglm-cli.exe conv-delete --cid "$CID" --yes
```

管道里逐行渲染正文：

```bash
./dist/chatglm-cli.exe chat --prompt "数到 5" | jq -r 'select(.type=="text").delta' | tr -d '\n'
```

需要确认参数时先运行 `./dist/chatglm-cli.exe chat --help` 或 `./dist/chatglm-cli.exe conv-delete --help`；
不要把 `--dry-run` 当作通用开关（当前命令没有这个开关）。

## 5. 输出契约（JSONL）

一行一个事件，UTF-8，`\n` 结尾，无 ANSI。`v:1` 是模式版本，未知字段忽略。

| type | 出现时机 | 关键字段 |
|---|---|---|
| `meta` | 对话流第一个事件（拿到首帧才发，故 `conversation_id` 必是真实值） | `conversation_id` `message_id` `agent_id` `model` `new` `request_id` `ts` |
| `text` / `reasoning` | 增量 | `part`（段落 logic_id）`delta` |
| `image` | 生图产物 | `url` `polished_prompt`（上游润色后的实际 prompt）`index` |
| `item` | 列表/历史逐条 | `cmd` `data` |
| `result` | 单发命令的载荷 | `cmd` `data` |
| `done` | 收尾统计 | `conversation_id` `message_id` `frames` `elapsed_ms` `finished` `images` `text_chars` `reasoning_chars` `count` |
| `warn` | 非致命 | `code` `message` |
| `error` | 失败 | `code` `message` `detail` `retryable` `http_status` `biz_status` |

要点（都是实证换来的）：

- **把 `text` 的 `delta` 依次拼接 == 上游权威全文**：`init` 帧是增量、`finish` 帧是该段全文，
  客户端按前缀差分只补发「还没发出去的后缀」，重复推送会被 dedup（短回答常常**只有 finish 帧**，
  没有 init 增量 —— 只发 init 会把正文整个丢掉）。前缀对不上时改发 `warn/delta_resync` 并带全文，不静默丢内容。
- 上游**不发** `data:[DONE]`；正常收尾 = 顶层 `status:"finish"`（见 `done.finished`）。
- 生图流末尾有一行**不带 `data:` 前缀**的裸 JSON 信封 `{"status":0,…,"rid":…}`，解析器按「status 不是字符串」忽略它。
- 上游整条流**没有任何 token/计费字段**，故无 `usage`；不要指望从这里拿用量。
- 查看用法用 `--help`（走 stdout）；需要看对话事件形状可从本仓离线测试样例取证，不要对真实上游试探。

### 退出码

| code | code 名 | 含义 | 可重试 |
|---|---|---|---|
| 0 | ok | 成功 | — |
| 1 | upstream_error | 上游业务/HTTP 错误、响应非 JSON（WAF 拦截页） | 视情况 |
| 2 | usage_error | flag/参数非法（含缺 `--yes`、`--cid` 形状错、`--ratio` 非法） | 否 |
| 3 | auth_error | 凭据失效（401/40102/40103、refresh 被拒、访客账号） | 否，需重新取凭据 |
| 4 | transient_rejection | 风控瞬时拒绝 40012 | 是（稍后手动重跑） |
| 5 | stream_truncated | 流被截断/被 Ctrl-C ⇒ 回答不完整 | 是 |
| 6 | rate_limited | HTTP 429 | 是（降速） |
| 7 | not_proven | 调了协议里未实证的接口 | 否 |

`glm2cli schema` 会把上面两张表 + 事件表以 JSON 输出（agent 可在运行时读契约）。

## 6. 行为边界（刻意的设计）

| 决定 | 理由 |
|---|---|
| **只用 IDE(Electron) 指纹通道** | WEB 通道的画图族接口要 `refer__991`（浏览器 JS 动态生成，无法离线复刻）；IDE 通道实测不需要 |
| **不做退避重试** | IDE 链路实测稳定；重试只会掩盖问题。真遇到 40012 就 exit 4，让调用方决定重跑 |
| **只有流式，没有聚合模式** | 输入 → JSONL 持续输出是唯一形态。要全文就 `select(.type=="done")` 前把所有 delta 拼起来 |
| **必须显式传 `--cid`** | 不做 `@last`/别名/本地会话状态 ⇒ 多个会话并发时不可能互相污染 |
| **不落盘任何会话数据** | 唯一落盘的是凭据文件（refresh 轮换必须持久化）。历史要留就自己重定向：`chatglm-cli chat --prompt "…" >> conv.jsonl` |
| 流式请求不设任何超时 | 带超时会把长回答掐断且没有终止帧（上游不发 `[DONE]`） |
| 流被截断绝不伪造收尾 | 直接 `stream_truncated` + exit 5，并尽力调 `stop_stream` 中止服务端生成 |
| `messages` 只带当前一条 | 多轮上下文由服务端按 `conversation_id` 维护；客户端拼历史会与上游语义冲突 |
| Cookie 交给 jar，绝不手写 Cookie 头 | 显式头会覆盖 jar，使 WAF cookie（acw_tc/cdn_sec_tc）无法带回 ⇒ 持续 40012 |
| 生图走 `images` 命令 | 文生图与参考图改图经同一 IPC 能力 `images.generate`，参考图可重复传 `--ref` |

## 7. 已知缺口 / 实测备注

| 项 | 状态 |
|---|---|
| 单会话历史 | ✅ **可用**：`GET mainchat-api/conversation/messages?conversation_id&assistant_id`（2026-10-16 实测，升序全量、无翻页）。老端点 `agent-api/conversation/page_messages_v2` 实测**始终空 list**，已弃用 |
| `--agent` 与会话必须匹配 | ⚠️ 会话 = (`assistant_id`, `conversation_id`) 二元组；`conv-delete`/`conv-history` 传错 agent 会**静默无效/返回空**，不报错 |
| `--mode` / `--effort` 映射 | ⚠️ 两套枚举并存：`models` 给 `effort`=`""/thinking/deep_thinking` 与 `am_effort`=`low/high/max`；抓包请求体是 `chat_mode:"thinking"` + `reasoning_effort:"high"`。故本 CLI 一律**原样透传**，不猜映射 |
| 删除产物图片 | 删会话**不回收**生图产物，直链仍可用（靠 history_id 不可枚举保密） |
| 图链有效期 | 上游未给过期时间 ⇒ 需要长期保留就立刻下载（`image.url` 加 `?image_process=format,png` 可转真 PNG） |
| 参考图改图 / 上传 | ✅ `images --ref` 可拼版并调用已验证的公网图床通道；**参考图会上传第三方**，敏感图片勿传 |
| 工具调用 / 登录逆向 / 多账号 | ❌ 明确不做（与 Python 侧同边界） |

## 8. ww3 项目仓库

以下仓库各自独立；本仓已内置协议实现，**克隆本仓构建不需要克隆其余仓库**：

- [主程序 wild-work3](https://github.com/wild-work3/wild-work3)：gateway / core 与官方样板插件。
- [协议契约 ww3-protocol](https://github.com/wild-work3/ww3-protocol)：协议文档、Schema、样例及 Go 参考实现；参见 [PLUGIN_CLI.md](https://github.com/wild-work3/ww3-protocol/blob/main/docs/PLUGIN_CLI.md)。
- [插件市场 ww3-ext-registry](https://github.com/wild-work3/ww3-ext-registry)：插件注册文件；手动安装插件无需依赖市场。
- [契约验证工具 ww3-conformance](https://github.com/wild-work3/ww3-conformance)：可独立运行的插件自检 CLI，构建/运行本插件并不强制使用。

## 9. 故障排查

| 现象 | 处理 |
|---|---|
| `auth_error`（3） | refresh_token 已失效或在别的设备登出 ⇒ 重新从浏览器取 Cookie 写回凭据文件 |
| `transient_rejection`（4） | 被 WAF 瞬时拒绝 ⇒ 降低频率、稍后重跑；别反复加大调试请求量 |
| `stream_truncated`（5） | 网络/代理掐断 ⇒ 先用 `conv-history --cid <ID>` 核对历史，再决定是否重问 |
| 控制台中文乱码 | 二进制启动时已自动 `SetConsoleOutputCP(65001)`；重定向到文件永远是 UTF-8 |
| git-bash 下 `raw --path /chatglm/x` 报路径错 | MSYS 会把 `/` 开头的参数换码，改写成 `--path chatglm/x`（或 `MSYS_NO_PATHCONV=1`） |
| 想看上游到底返回什么 | `chatglm-cli raw --help` 查看参数；`--debug` 把诊断打到 stderr，优先使用离线样例 |
