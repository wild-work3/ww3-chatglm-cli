package channel

// 会话管理方法（W3-84，对标 chatgpt-cli 的 convtools.go）。
//
// 这层是把「CLI 便利命令已有的能力」升级成 **IPC 契约方法**，让 core 的
// `/tools/glm/<tool>` 能调、面板能调、agent 能调——三条路走同一份实现，
// 不各写一遍（W3-18：不存在 CLI 专用捷径，也不存在 UI 专用捷径）。
//
// 与 chatgpt-cli 的差异（都源于上游能力不同，属合法差异）：
//   - 上游 `recent_list` 没有 total，因此 ConvPage.Total 恒 -1（不臆造）；
//   - 会话是 (assistant_id, conversation_id) 二元组，续轮/查历史都可能需要 agent，
//     所以 params 多一个可选 `agent`；
//   - 删会话只有 bulk_delete，单删也走批量，且 agent 必须与会话一致（否则上游静默无效）。
//
// 账号：与 chatgpt 同口径——必须显式 `uid`（core 选号后注入），**不允许 auto/匿名回退**。
// 面板走 serve 时由 `?auth=` 提供同一个值。

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"wild-work3/chatglm-cli/internal/glm"
	"github.com/wild-work3/ww3-protocol/jsonl"
)

// convIDPattern 是凭据文件名（account_uid）允许的形状：core 的 uid 为 `<remote>@<渠道>`
// 或单段名字。不限制为 24hex——那是**会话 ID** 的形状，不是凭据名的。
var convIDPattern = regexp.MustCompile(`^[A-Za-z0-9_@.\-]{1,128}$`)

type convParams struct {
	UID            string          `json:"uid"`
	Config         json.RawMessage `json:"config"`
	Agent          string          `json:"agent"`
	ConversationID string          `json:"conversation_id"`
	Offset         int             `json:"offset"`
	Limit          int             `json:"limit"`
	Title          string          `json:"title"`
	Confirm        bool            `json:"confirm"`
}

// convClient 解析参数、校验、打开**绑定到指定账号**的客户端。
//
// 刻意不用 Channel.Client 的缺省优先级：那里在 uid 为空时会回落「auths 里第一个未过期」
// 甚至旧版单文件凭据——那会让 core 的选号结果被静默覆盖（同一功能在面板与 agent 两边
// 打到不同账号）。这里 uid 必填且必须精确命中。
func (ch *Channel) convClient(params jsonl.RawMessage, method string) (*glm.Client, convParams, *jsonl.ErrObj) {
	var p convParams
	allowed := map[string]bool{"uid": true, "config": true, "agent": true}
	switch method {
	case "list":
		allowed["offset"], allowed["limit"] = true, true
	case "history":
		allowed["conversation_id"] = true
	case "rename":
		allowed["conversation_id"], allowed["title"] = true, true
	case "delete":
		allowed["conversation_id"], allowed["confirm"] = true, true
	}
	if len(params) == 0 {
		return nil, p, errf("bad_params", "request", "参数必须是 JSON 对象")
	}
	var fields map[string]json.RawMessage
	d := json.NewDecoder(bytes.NewReader(params))
	d.DisallowUnknownFields()
	if err := d.Decode(&fields); err != nil || fields == nil {
		return nil, p, errf("bad_params", "request", "参数必须是 JSON 对象")
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, p, errf("bad_params", "request", "多余的 JSON 内容")
	}
	for k := range fields {
		if !allowed[k] {
			return nil, p, errf("bad_params", "request", "未知参数 %s", k)
		}
	}
	d = json.NewDecoder(bytes.NewReader(params))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return nil, p, errf("bad_params", "request", "参数类型错误: %v", err)
	}
	if !validUID(p.UID) {
		return nil, p, errf("bad_params", "request", "必须提供明确的 uid 凭据文件名（不可使用 auto 或匿名）")
	}
	if method != "list" && !glm.CIDPattern.MatchString(strings.TrimSpace(p.ConversationID)) {
		return nil, p, errf("bad_params", "request", "conversation_id 必须是 24 位 hex")
	}
	if p.Offset < 0 || p.Limit < 0 || p.Limit > 100 {
		return nil, p, errf("bad_params", "request", "分页参数超出范围")
	}
	if method == "rename" && (strings.TrimSpace(p.Title) == "" || len(p.Title) > 256) {
		return nil, p, errf("bad_params", "request", "title 必须非空且不超过 256 字节")
	}
	if method == "delete" && !p.Confirm {
		return nil, p, errf("bad_params", "request", "删除必须显式传 confirm:true")
	}
	// agent 别名解析（main/drawing/search…，与 CLI 的 --agent 同一套）
	aid, err := ResolveAgentID(p.Agent)
	if err != nil {
		return nil, p, errf("bad_params", "request", "%v", err)
	}
	p.Agent = aid
	if _, err := ch.store.Load(p.UID); err != nil {
		return nil, p, errf("not_found", "account", "凭据 %q 不存在或不可读取", p.UID)
	}
	// 精确构造：不经 Channel.Client 的缺省优先级，因此不存在「uid 未命中就换一个」的回退路径
	c, err := ch.clientFor(p.UID, p.Config)
	if err != nil {
		return nil, p, mapClientErr(err)
	}
	return c, p, nil
}

// clientFor 为**指定凭据**构造客户端（W3-84）。
//
// 与 Channel.Client 的区别：uid 必填且不可回退（那里在 uid 为空/未命中时会挑
// 「auths 里第一个未过期」甚至旧版单文件凭据，会静默覆盖 core 的选号结果）。
func (ch *Channel) clientFor(uid string, channelCfg json.RawMessage) (*glm.Client, error) {
	a, err := ch.store.Load(uid)
	if err != nil {
		return nil, glm.NewErr(glm.CAuth, "凭据 %q 不可用：%v", uid, err)
	}
	cfg := ch.config(channelCfg)
	cred := glm.NewW3Credential(ch.store, uid, a)
	return glm.NewClient(context.Background(), cred, glm.Opt{
		Base: cfg.BaseURL, Timeout: cfg.Timeout, Proxy: cfg.Proxy,
		Debug: ch.Debug, Insecure: ch.Insecure,
	})
}

// validUID 判凭据文件名是否可用于「显式选号」。
//
// 与 chatgpt 同口径：不接受 `auto`（那是 CLI 的「自动挑一条」语义，
// core 必须精确指定，否则面板与 agent 可能打到不同账号）。
func validUID(uid string) bool {
	return uid != "" && uid == strings.TrimSpace(uid) && uid != "auto" && convIDPattern.MatchString(uid)
}

// ConvList 列一页会话（单次翻页适配，不拉全量）。
func (ch *Channel) ConvList(ctx context.Context, params jsonl.RawMessage) (jsonl.RawMessage, *jsonl.ErrObj) {
	c, p, e := ch.convClient(params, "list")
	if e != nil {
		return nil, e
	}
	defer c.CloseIdle()
	defer c.CloseIdle()
	page, err := c.ConvListPage(p.Offset, p.Limit)
	if err != nil {
		return nil, mapClientErr(err)
	}
	items := page.Items
	if p.Agent != "" { // agent 过滤在客户端做（上游 recent_list 不收该参数）
		items = filterByAgent(items, p.Agent)
	}
	return mustJSON(map[string]any{
		"items": items, "total": page.Total, "offset": page.Offset, "limit": page.Limit,
		"has_prev": page.HasPrev, "has_next": page.HasNext,
	}), nil
}

// filterByAgent 按 assistant_id 过滤（保持上游顺序）。
func filterByAgent(items []json.RawMessage, agent string) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(items))
	for _, raw := range items {
		var m struct {
			AssistantID string `json:"assistant_id"`
		}
		if json.Unmarshal(raw, &m) == nil && m.AssistantID == agent {
			out = append(out, raw)
		}
	}
	return out
}

// ConvHistory 读单会话历史（按轮归并）。
func (ch *Channel) ConvHistory(ctx context.Context, params jsonl.RawMessage) (jsonl.RawMessage, *jsonl.ErrObj) {
	c, p, e := ch.convClient(params, "history")
	if e != nil {
		return nil, e
	}
	defer c.CloseIdle()
	res, err := c.History(strings.TrimSpace(p.ConversationID), p.Agent, nil)
	if err != nil {
		return nil, mapClientErr(err)
	}
	turns, err := glm.ParseHistory(res, false)
	if err != nil {
		return nil, mapClientErr(err)
	}
	title := ""
	if raw, err := c.ConvTitle(strings.TrimSpace(p.ConversationID)); err == nil {
		var m struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(raw, &m) == nil {
			title = m.Title
		}
	}
	return mustJSON(map[string]any{
		"conversation_id": strings.TrimSpace(p.ConversationID),
		"agent_id":        p.Agent,
		"title":           title,
		"count":           len(turns),
		"turns":           turns,
	}), nil
}

// ConvRename 改会话标题。
func (ch *Channel) ConvRename(ctx context.Context, params jsonl.RawMessage) (jsonl.RawMessage, *jsonl.ErrObj) {
	c, p, e := ch.convClient(params, "rename")
	if e != nil {
		return nil, e
	}
	defer c.CloseIdle()
	cid := strings.TrimSpace(p.ConversationID)
	if _, err := c.Rename(cid, p.Title); err != nil {
		return nil, mapClientErr(err)
	}
	return mustJSON(map[string]any{"ok": true, "conversation_id": cid, "title": p.Title}), nil
}

// ConvDelete 删会话（上游只有 bulk_delete，单删也走批量）。
func (ch *Channel) ConvDelete(ctx context.Context, params jsonl.RawMessage) (jsonl.RawMessage, *jsonl.ErrObj) {
	c, p, e := ch.convClient(params, "delete")
	if e != nil {
		return nil, e
	}
	defer c.CloseIdle()
	cid := strings.TrimSpace(p.ConversationID)
	if _, err := c.BulkDelete([]string{cid}, p.Agent); err != nil {
		return nil, mapClientErr(err)
	}
	return mustJSON(map[string]any{"ok": true, "conversation_id": cid, "deleted": 1}), nil
}
