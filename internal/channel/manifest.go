package channel

// manifest 与方法表组装。

import (
	"encoding/json"

	pcli "github.com/wild-work3/ww3-protocol/cli"
	"github.com/wild-work3/ww3-protocol/meta"
	"github.com/wild-work3/ww3-protocol/plugin"
)

// Manifest 返回 ww3 渠道插件清单（PLUGIN_CLI §4）。
func Manifest() meta.Manifest {
	return meta.Manifest{
		ID: ID, Name: Name, Version: Version,
		Protocol:    meta.ProtocolRng{Min: 1, Max: 1},
		Execution:   meta.Execution{Control: "call", Conversation: "call", MaxWorkers: 4},
		Icon:        "glm",
		Color:       "#3b6ef6",
		Description: "智谱清言 chatglm.cn 逆向渠道（IDE 指纹通道；支持主对话/深度思考/沉思/AI搜索/PPT/视频 与文生图/参考图生图）",
		// 安装后自动建一个渠道实例（W3-43：插件声明默认渠道，面板不再要求手工添加）
		DefaultChannels: []meta.DefaultChannel{{ID: ID, Name: Name, Config: map[string]any{}}},
		Capabilities: meta.Capabilities{
			// images.generate 归控制面（PLUGIN_PROTOCOL §5.8）；systemone.decide 本渠道**不声明**
			// （上游无结构化决策接口），因此既不需方法句柄也不需 CLI 占位命令（W3-84）。
			Control: []string{"models.list", "config.schema", "config.get", "config.set",
				"accounts.list", "accounts.remove", "accounts.refresh", "accounts.checkin",
				"accounts.resource_detail", "credits.get",
				"auth.methods", "auth.begin", "auth.status", "auth.finish", "auth.cancel",
				"images.generate", "stats.get",
				// 会话管理（W3-84，对标 chatgpt-cli）：面板与 /tools 都走这四个方法。
				"conv.list", "conv.history", "conv.rename", "conv.delete",
				// 由 reg.Lifecycle 自动注册（glm-ext 也声明了这两项，保持能力表一致）
				"health.check", "ping"},
			Conversation: []string{"chat.generate"},
		},
		// dashboard 插槽（W3-79）：本渠道的聚合面板。标题就叫渠道名，
		// 不叫「会话管理」——以后还要往这里放渠道配置/诊断。
		UI: &meta.UI{Main: []meta.Slot{{ID: "glm", Title: "智谱清言", Entry: "index.html"}}},
		// 工具总线（W3-66/67）：均为**账号型工具**（AccountRequired）——
		// agent 不承担选号责任，由 core 按渠道选定账号后注入 uid/config。
		Tools: []meta.Tool{
			{ID: "images-generate", Description: "使用 core 为当前渠道选定的账号生成图片；可传参考图，返回 base64 图片或 URL。", Method: "images.generate", AccountRequired: true, TimeoutSeconds: 300, Params: json.RawMessage(`{"type":"object","properties":{"prompt":{"type":"string","minLength":1},"n":{"type":"integer","minimum":1,"maximum":4},"size":{"type":"string"},"aspect_ratio":{"type":"string"},"response_format":{"type":"string","enum":["b64_json","url"]},"images":{"type":"array","items":{"type":"object","properties":{"b64_json":{"type":"string"},"mime_type":{"type":"string"},"url":{"type":"string"},"name":{"type":"string"}},"additionalProperties":false}}},"required":["prompt"],"additionalProperties":false}`)},
			{ID: "conv-list", Description: "列出当前渠道选定账号的智谱清言会话。", Method: "conv.list", AccountRequired: true, Params: json.RawMessage(`{"type":"object","properties":{"offset":{"type":"integer","minimum":0},"limit":{"type":"integer","minimum":1,"maximum":100},"agent":{"type":"string","description":"assistant_id 或别名 main|drawing|read|video|study|search|ppt"}},"additionalProperties":false}`)},
			{ID: "conv-history", Description: "读取指定会话的历史轮次。", Method: "conv.history", AccountRequired: true, Params: json.RawMessage(`{"type":"object","properties":{"conversation_id":{"type":"string"},"agent":{"type":"string"}},"required":["conversation_id"],"additionalProperties":false}`)},
			{ID: "conv-rename", Description: "修改指定会话标题。", Method: "conv.rename", AccountRequired: true, Params: json.RawMessage(`{"type":"object","properties":{"conversation_id":{"type":"string"},"title":{"type":"string","minLength":1}},"required":["conversation_id","title"],"additionalProperties":false}`)},
			{ID: "conv-delete", Description: "永久删除指定会话；必须明确确认。", Method: "conv.delete", AccountRequired: true, Params: json.RawMessage(`{"type":"object","properties":{"conversation_id":{"type":"string"},"agent":{"type":"string"},"confirm":{"const":true}},"required":["conversation_id","confirm"],"additionalProperties":false}`)},
		},
	}
}

// Registry 组装全部方法（含 Lifecycle 钦定的 initialize/ping/health.check 等）。
func (ch *Channel) Registry() *plugin.Registry {
	reg := plugin.New()
	reg.Lifecycle(Manifest())
	// W3-59：请求/响应落盘（WW3_TRACE=1 时生效）。
	reg.SetTrace(pcli.Trace(ch.Data, ID))

	// ── 会话面 ──
	reg.HandleStream("chat.generate", ch.ChatGenerate)

	// ── 控制面 ──
	reg.Handle("images.generate", ch.ImagesGenerate) // 无事件帧，只写一帧 result（W3-20）
	reg.Handle("models.list", ch.ModelsList)
	reg.Handle("config.schema", ch.ConfigSchema)
	reg.Handle("config.get", ch.ConfigGet)
	reg.Handle("config.set", ch.ConfigSet)
	reg.Handle("accounts.list", ch.AccountsList)
	reg.Handle("accounts.remove", ch.AccountsRemove)
	// 账号生命周期（合并自 glm-ext：保活续期 / 签到 / 额度明细 / 积分余额）
	reg.Handle("accounts.refresh", ch.AccountRefresh)
	reg.Handle("accounts.checkin", ch.AccountCheckin)
	reg.Handle("accounts.resource_detail", ch.ResourceDetail)
	reg.Handle("credits.get", ch.CreditsGet)
	reg.Handle("auth.methods", ch.AuthMethods)
	reg.Handle("auth.begin", ch.AuthBegin)
	reg.Handle("auth.status", ch.AuthStatus)
	reg.Handle("auth.finish", ch.AuthFinish)
	reg.Handle("auth.cancel", ch.AuthCancel)
	reg.Handle("stats.get", ch.StatsGet)
	reg.Handle("conv.list", ch.ConvList)
	reg.Handle("conv.history", ch.ConvHistory)
	reg.Handle("conv.rename", ch.ConvRename)
	reg.Handle("conv.delete", ch.ConvDelete)
	// systemone.decide 不注册也不声明：上游无该能力（W3-84 起命令/方法的存在性
	// 跟随 manifest 能力，不再需要占位）。
	return reg
}
