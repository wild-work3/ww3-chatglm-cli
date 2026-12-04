package channel

import (
	"encoding/json"
	"testing"

	"wild-work3/chatglm-cli/internal/glm"
	"github.com/wild-work3/ww3-protocol/meta"
)

// TestManifestCapabilitiesFollowDeclaration 锁定 W3-84：
// **manifest 声明的能力必须真的注册了方法，没声明的就不注册**。
//
// 这条替代了旧的「systemone.decide 必须存在占位句柄」契约——占位会让
// `capabilities.list` 与实际行为不一致，而能力声明才是唯一真相源。
func TestManifestCapabilitiesFollowDeclaration(t *testing.T) {
	m := Manifest()
	if hasStr(m.Capabilities.Control, "systemone.decide") {
		t.Fatal("glm 不应声明 systemone.decide（上游无结构化决策接口）")
	}
	if !hasStr(m.Capabilities.Control, "images.generate") {
		t.Fatal("glm 支持生图，必须声明 images.generate")
	}
	// 会话管理四个方法（W3-84 新增）
	for _, need := range []string{"conv.list", "conv.history", "conv.rename", "conv.delete"} {
		if !hasStr(m.Capabilities.Control, need) {
			t.Fatalf("缺少能力声明 %s", need)
		}
	}
	// 每个声明的方法都必须被 tools[] 或方法表覆盖：这里只检查 tools 的 method 有声明
	for _, tool := range m.Tools {
		if !hasStr(m.Capabilities.Control, tool.Method) {
			t.Fatalf("工具 %s 的方法 %s 未在 capabilities.control 声明", tool.ID, tool.Method)
		}
		if err := tool.Validate(); err != nil {
			t.Fatalf("工具 %s 校验失败: %v", tool.ID, err)
		}
	}
}

// TestToolsAreAccountRequired 锁定「账号由 core 选」：所有工具都必须 AccountRequired，
// 且 Schema **不得**出现 auth/uid/config 字段（否则 agent 会以为能自己指定账号）。
func TestToolsAreAccountRequired(t *testing.T) {
	m := Manifest()
	if len(m.Tools) != 5 {
		t.Fatalf("应有 5 个工具（1 生图 + 4 会话管理），实际 %d", len(m.Tools))
	}
	for _, tool := range m.Tools {
		if !tool.AccountRequired {
			t.Fatalf("%s 必须 AccountRequired（账号由 core 选）", tool.ID)
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(tool.Params, &schema); err != nil {
			t.Fatalf("%s 的 params 不是合法 JSON Schema: %v", tool.ID, err)
		}
		for _, forbidden := range []string{"auth", "uid", "config"} {
			if _, ok := schema.Properties[forbidden]; ok {
				t.Fatalf("%s 的 Schema 暴露了 %s（账号必须由 core 注入）", tool.ID, forbidden)
			}
		}
		if tool.DefaultEnabled {
			t.Fatalf("%s 不应默认开启（默认关、人审开启）", tool.ID)
		}
	}
}

// TestUISlotDeclared 面板插槽：声明了 ui.main 就必须有 serve 命令（PLUGIN_CLI §2）。
func TestUISlotDeclared(t *testing.T) {
	m := Manifest()
	if m.UI == nil || len(m.UI.Main) != 1 {
		t.Fatal("应声明 1 个 ui.main 插槽")
	}
	s := m.UI.Main[0]
	if s.ID != "glm" || s.Title != "智谱清言" {
		t.Fatalf("插槽 ID/标题错: %+v", s)
	}
	if !meta.ValidEntry(s.Entry) {
		t.Fatalf("插槽 entry 非法: %q", s.Entry)
	}
}

// TestConvParamsValidate 参数校验：非法输入必须在打开上游之前就被拒。
//
// 这里不打网络——校验失败的分支根本不会走到 HTTP。
func TestConvParamsValidate(t *testing.T) {
	ch := &Channel{} // 校验失败的分支不触碰 store/网络，零值即可
	cases := []struct{ name, method, params, wantKind string }{
		{"空参数", "list", ``, "bad_params"},
		{"非对象", "list", `[]`, "bad_params"},
		{"未知字段", "list", `{"aut":"x"}`, "bad_params"},
		{"缺 uid", "list", `{"offset":0}`, "bad_params"},
		{"uid=auto", "list", `{"uid":"auto"}`, "bad_params"},
		{"uid 带空格", "history", `{"uid":" a b"}`, "bad_params"},
		{"会话 ID 非法", "history", `{"uid":"glm-x","conversation_id":"short"}`, "bad_params"},
		{"limit 超限", "list", `{"uid":"glm-x","limit":101}`, "bad_params"},
		{"负 offset", "list", `{"uid":"glm-x","offset":-1}`, "bad_params"},
		{"空标题", "rename", `{"uid":"glm-x","conversation_id":"` + hex24 + `","title":"  "}`, "bad_params"},
		{"删除未确认", "delete", `{"uid":"glm-x","conversation_id":"` + hex24 + `","confirm":false}`, "bad_params"},
		{"agent 未知", "list", `{"uid":"glm-x","agent":"bogus"}`, "bad_params"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, e := ch.convClient(json.RawMessage(c.params), c.method)
			if e == nil {
				t.Fatalf("应报错，实际通过")
			}
			if e.Kind != c.wantKind {
				t.Fatalf("kind 错: want=%s got=%s (%s)", c.wantKind, e.Kind, e.Message)
			}
		})
	}
}

const hex24 = "0123456789abcdef01234567"

// TestResolveAgentAliases 别名表与 IPC/CLI 共用一份（W3-84 下沉）。
func TestResolveAgentAliases(t *testing.T) {
	for alias, want := range map[string]string{
		"":        "",
		"main":    glm.DEFAULT_ASSISTANT,
		"drawing": glm.ASSISTANT_DRAWING,
		"search":  AssistantSearch,
		"ppt":     AssistantPPT,
	} {
		got, err := ResolveAgentID(alias)
		if err != nil {
			t.Fatalf("%q 解析失败: %v", alias, err)
		}
		if got != want {
			t.Fatalf("%q → %q，期望 %q", alias, got, want)
		}
	}
	if _, err := ResolveAgentID("bogus"); err == nil {
		t.Fatal("未知别名应报错（不能静默当默认）")
	}
	// 24 位 hex 原样透传
	if got, err := ResolveAgentID(hex24); err != nil || got != hex24 {
		t.Fatalf("24hex 应原样透传: %q %v", got, err)
	}
	if got := len(AgentAliases()); got != 7 {
		t.Fatalf("别名表应有 7 项，实际 %d", got)
	}
}

func hasStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
