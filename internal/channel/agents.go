package channel

// Agent 别名解析（下沉自 cli 层，W3-84）。
//
// 为什么要下沉：会话是 (assistant_id, conversation_id) 二元组，**查历史/删会话都必须
// 带正确的 assistant_id**，否则上游静默返回空列表或静默无效。CLI 的 `--agent` 与
// IPC 的 `params.agent` 必须用**同一张别名表**，否则「面板能查到的会话，agent 查不到」
// 这类幽灵问题会出现。放在 channel 包后两边共用一份（CLI 只是薄封装）。

import (
	"strings"

	"wild-work3/chatglm-cli/internal/glm"
)

// agentAliases 是别名 → assistant_id（glm-ext 实测表）。
//
// 键刻意保持 CLI 口径（main/drawing/read/video/study/search/ppt），
// 因为这些名字是用户已经熟悉的；未列出的值只有两种结局：
// 24 位 hex 原样透传，或报错（不猜）。
var agentAliases = map[string]string{
	"main":    glm.DEFAULT_ASSISTANT,
	"drawing": glm.ASSISTANT_DRAWING,
	"read":    glm.ASSISTANT_READ,
	"video":   glm.ASSISTANT_VIDEO,
	"study":   glm.ASSISTANT_STUDY,
	"search":  AssistantSearch,
	"ppt":     AssistantPPT,
}

// ResolveAgentID 把别名展开成 assistant_id。
//
// 空串 → 空串（表示「上游默认」，由各端点的零值语义决定）；24 位 hex → 原样；
// 其它未知值 → 错误（不静默当默认，否则「传错 agent」的表现是空列表，很难查）。
func ResolveAgentID(alias string) (string, error) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return "", nil
	}
	if id, ok := agentAliases[alias]; ok {
		return id, nil
	}
	if glm.CIDPattern.MatchString(alias) {
		return alias, nil
	}
	return "", glm.NewErr(glm.CUsage,
		"agent 未知: %q（可用 main|drawing|read|video|study|search|ppt 或 24 位 hex）", alias)
}

// AgentAliases 返回别名表的展示用快照（面板下拉框/帮助文案用）。
func AgentAliases() []map[string]string {
	order := []string{"main", "drawing", "read", "video", "study", "search", "ppt"}
	out := make([]map[string]string, 0, len(order))
	for _, k := range order {
		out = append(out, map[string]string{"alias": k, "assistant_id": agentAliases[k]})
	}
	return out
}
