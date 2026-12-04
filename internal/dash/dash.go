// Package dash 是 chatglm-cli 的 dashboard 插槽（ui.main）：**本渠道的聚合面板**。
//
// 定位（对标 chatgpt-cli 的 dash，W3-79/W3-84）：主面板标签叫渠道名「智谱清言」，
// 不是「会话管理」——它是「该渠道的配置 + 额外功能」的聚合页，会话管理只是当前
// 先提供的那一块，以后会继续加渠道配置/额度/诊断。
//
// 与 chatgpt-cli 的差异（都来自上游能力不同）：
//   - glm 的会话是 **(assistant_id, conversation_id) 二元组**，查历史/删会话时
//     assistant_id 必须匹配，否则上游静默返回空列表或静默无效 ⇒ 面板要有 agent 选择；
//   - glm 上游 `recent_list` **没有 total**，只有 has_more ⇒ 面板不显示「共 N 条」，
//     只显示「第 N 页」（不臆造总数）；
//   - glm 有**写操作**（改名/删除），chatgpt 面板首版刻意只读。这里按用户要求
//     把改名/删除放进面板——但删除走二次确认 + 明确提示不可恢复。
//
// 所有读写都走 channel 包的同一份实现（conv.list/history/rename/delete），
// 因此面板、CLI、agent 工具三条路行为一致，不存在「面板能删的 agent 删不掉」。
package dash

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"wild-work3/chatglm-cli/internal/channel"
	"github.com/wild-work3/ww3-protocol/jsonl"
)

//go:embed web
var webFS embed.FS

// convPageSize 是面板会话列表的默认页大小（与上游 recent_list 的固定 20 对齐）。
const convPageSize = 20

// Handler 构造 dashboard 的 HTTP 路由。
//
// 路由表：
//
//	GET  /healthz                          → 探活（gateway webproc 用）
//	GET  /                                 → index.html 及静态资源（文档内相对路径）
//	GET  /api/accounts                     → 账号列表（面板账号下拉框）
//	GET  /api/agents                       → agent 别名表（面板 agent 下拉框）
//	GET  /api/convs?auth=&agent=&offset=&limit=   → 会话列表（单页）
//	GET  /api/convs/{id}?auth=&agent=      → 单会话历史（按轮归并）
//	POST /api/convs/{id}/rename            → 改标题 {auth,agent,title}
//	POST /api/convs/{id}/delete            → 删会话 {auth,agent,confirm:true}
//
// **账号隔离是必要的**（W3-80）：会话是账号级数据，不同账号看到的是各自上游的会话。
func Handler(ch *channel.Channel) http.Handler {
	h := &dashHandler{ch: ch}
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/healthz", h.health)
	mux.HandleFunc("/api/accounts", h.listAccounts)
	mux.HandleFunc("/api/agents", h.listAgents)
	mux.HandleFunc("/api/convs", h.listConvs)
	mux.HandleFunc("/api/convs/", h.convItem)
	return mux
}

type dashHandler struct{ ch *channel.Channel }

func (h *dashHandler) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// listAccounts 返回可切换的账号（凭据名 / 昵称 / 是否过期），**绝不回 token**（W3-07）。
func (h *dashHandler) listAccounts(w http.ResponseWriter, _ *http.Request) {
	entries, bad, err := h.ch.Store().List()
	if err != nil {
		jsonErr(w, http.StatusBadGateway, "读取凭据失败: "+err.Error())
		return
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, map[string]any{
			"auth": e.Name,
			"name": orEmpty(e.Auth.Nickname, e.Name),
			"uid":  e.Auth.UserID,
			// 过期不等于不可用（会话列表可能仍可读），只作展示提示
			"expired": e.Auth.AccessExpired(),
		})
	}
	jsonOK(w, map[string]any{"accounts": out, "bad_files": bad})
}

// listAgents 返回 agent 别名表（面板下拉框数据源）。
func (h *dashHandler) listAgents(w http.ResponseWriter, _ *http.Request) {
	jsonOK(w, map[string]any{"agents": channel.AgentAliases()})
}

func orEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// authOf 取出面板选定的凭据名（`?auth=`）。缺失时为空 = 让插件按默认优先级挑。
func authOf(r *http.Request) string { return strings.TrimSpace(r.URL.Query().Get("auth")) }

func agentOf(r *http.Request) string { return strings.TrimSpace(r.URL.Query().Get("agent")) }

// listConvs 返回**一页**会话（单次上游请求 + 翻页适配，不拉全量）。
func (h *dashHandler) listConvs(w http.ResponseWriter, r *http.Request) {
	offset := atoiDefault(r.URL.Query().Get("offset"), 0)
	limit := atoiDefault(r.URL.Query().Get("limit"), convPageSize)
	if limit <= 0 || limit > 100 {
		limit = convPageSize
	}
	res, e := h.ch.ConvList(r.Context(), convParams(map[string]any{
		"uid": authOf(r), "agent": agentOf(r), "offset": offset, "limit": limit,
	}))
	if e != nil {
		jsonErr(w, statusOf(e), e.Message)
		return
	}
	writeRaw(w, res)
}

// convItem 分派 /api/convs/{id} 的 GET / POST 子操作。
func (h *dashHandler) convItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/convs/")
	id := rest
	op := ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		id, op = rest[:i], rest[i+1:]
	}
	if id == "" || strings.Contains(id, "..") {
		jsonErr(w, http.StatusNotFound, "会话 ID 缺失或非法")
		return
	}
	switch {
	case r.Method == http.MethodGet && op == "":
		h.convHistory(w, r, id)
	case r.Method == http.MethodPost && op == "rename":
		h.convRename(w, r, id)
	case r.Method == http.MethodPost && op == "delete":
		h.convDelete(w, r, id)
	default:
		jsonErr(w, http.StatusMethodNotAllowed, "不支持的操作: "+r.Method+" /"+op)
	}
}

func (h *dashHandler) convHistory(w http.ResponseWriter, r *http.Request, id string) {
	res, e := h.ch.ConvHistory(r.Context(), convParams(map[string]any{
		"uid": authOf(r), "agent": agentOf(r), "conversation_id": id,
	}))
	if e != nil {
		jsonErr(w, statusOf(e), e.Message)
		return
	}
	writeRaw(w, res)
}

// body 解析 JSON 请求体（写操作只收 {auth, agent, ...}）。
func body(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var in map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		jsonErr(w, http.StatusBadRequest, "请求体必须是 JSON 对象")
		return nil, false
	}
	return in, true
}

func (h *dashHandler) convRename(w http.ResponseWriter, r *http.Request, id string) {
	in, ok := body(w, r)
	if !ok {
		return
	}
	pp := map[string]any{"uid": pick(str(in, "auth"), authOf(r)),
		"agent": pick(str(in, "agent"), agentOf(r)),
		"conversation_id": id, "title": str(in, "title")}
	res, e := h.ch.ConvRename(r.Context(), convParams(pp))
	if e != nil {
		jsonErr(w, statusOf(e), e.Message)
		return
	}
	writeRaw(w, res)
}

func (h *dashHandler) convDelete(w http.ResponseWriter, r *http.Request, id string) {
	in, ok := body(w, r)
	if !ok {
		return
	}
	// 删除是不可恢复操作：面板必须显式带 confirm:true（与工具参数同一口径）。
	confirm, _ := in["confirm"].(bool)
	res, e := h.ch.ConvDelete(r.Context(), convParams(map[string]any{
		"uid": pick(str(in, "auth"), authOf(r)), "agent": pick(str(in, "agent"), agentOf(r)),
		"conversation_id": id, "confirm": confirm,
	}))
	if e != nil {
		jsonErr(w, statusOf(e), e.Message)
		return
	}
	writeRaw(w, res)
}

// convParams 把 map 编成 IPC 方法要的 params（走同一份通道层实现，含全部校验）。
func convParams(m map[string]any) json.RawMessage {
	b, _ := json.Marshal(m)
	return b
}

// statusOf 把 IPC 的 errkind 翻成 HTTP 状态码（面板只需要可读 + 大致分类）。
//
// 用的都是可读状态而不是全部 502：面板会把 4xx 的错误文本直接给用户看，
// 把「你没选账号」报成 502 会让人以为服务端挂了。
func statusOf(e *jsonl.ErrObj) int {
	switch e.Kind {
	case "bad_params":
		return http.StatusBadRequest
	case "not_found":
		return http.StatusNotFound
	case "auth", "session_dead":
		return http.StatusUnauthorized
	case "model_blocked", "not_supported":
		return http.StatusNotImplemented
	case "soft_rate", "hard_credit":
		return http.StatusTooManyRequests
	default:
		return http.StatusBadGateway
	}
}

func str(m map[string]any, k string) string {
	if s, ok := m[k].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func pick(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// atoiDefault 解析非负整数，缺省/非法回 def。
func atoiDefault(s string, def int) int {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return atoi(s)
}

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// writeRaw 直接透传通道层已序列化好的结果（避免再解一遍再编一遍）。
func writeRaw(w http.ResponseWriter, v json.RawMessage) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(v)
}

func jsonErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
