// cmd_serve.go —— serve 命令（ui.main dashboard 插槽宿主，W3-84）。
//
// 这是与 chatgpt-cli 对齐的插槽包装层：不改动原有 CLI 命令，只在 manifest 声明
// ui.main 后让 gateway 按需拉起本进程做 Web 面板。共享底座在
// `ww3-protocol/cli/serve.go`（ListenLoopback / WriteReady / ServeWeb）。
package cli

import (
	"fmt"
	"os"
	"time"

	"wild-work3/chatglm-cli/internal/channel"
	"wild-work3/chatglm-cli/internal/dash"
	pcli "github.com/wild-work3/ww3-protocol/cli"
)

func registerServe(app *pcli.App, reg map[string]handler) {
	c := app.Cmd("serve", "起插件 Web 面板（dashboard 插槽：会话列表/历史/改名/删除）")
	data := c.Str("data", "", "数据目录（缺省 $WW3_DATA → exe 所在目录）")
	listen := c.Str("listen", "127.0.0.1:0", "监听地址（只允许 127.0.0.1；端口 0=系统分配）")
	reg["serve"] = func(*pcli.Command) int {
		dataDir := pcli.ResolveData(*data)
		ch, err := channel.New(dataDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "打开数据目录失败: %v\n", err)
			return 1
		}
		// W3-58：日志平铺 <data>/logs/，前缀与插件 ID 同名（glm.log）。
		log, lerr := pcli.NewLogger(channel.ID, pcli.DefaultLogPath(dataDir, channel.ID))
		if lerr != nil {
			fmt.Fprintf(os.Stderr, "打开日志失败: %v\n", lerr)
			log = nil // 日志失败不阻断面板
		}
		ln, addr, err := pcli.ListenLoopback(*listen)
		if err != nil {
			if log != nil {
				log.Errorf("监听失败: %v", err)
			}
			fmt.Fprintf(os.Stderr, "监听失败: %v\n", err)
			return 1
		}
		if log != nil {
			log.Infof("serve 面板启动于 %s", addr)
		}
		if err := pcli.ServeWeb(ln, addr, dash.Handler(ch), log, 3*time.Second); err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			return 1
		}
		return 0
	}
}
