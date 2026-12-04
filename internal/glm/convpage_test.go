package glm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestConvListPageDoesNotFetchAll 锁定 W3-84：面板只取一页。
//
// 上游分页单位是 page/page_size（固定 20），面板要 offset/limit 语义，
// 所以 ConvListPage 做一次适配。这里断言两件容易写错的事：
//  1. **只打必要次数的上游请求**（旧 ConvListAll 会把 has_more 一路翻到底）；
//  2. offset 不落在页边界时能正确丢弃页内前 N 条。
func TestConvListPageDoesNotFetchAll(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		// 第 N 页返回 20 条，共 100 条（5 页）
		start := (pages - 1) * 20
		items := make([]string, 0, 20)
		for i := 0; i < 20; i++ {
			items = append(items, fmt.Sprintf(`{"conversation_id":"%024x","title":"P%d-%d"}`, start+i+1, pages, i))
		}
		fmt.Fprintf(w, `{"status":0,"result":{"has_more":%v,"conversation_list":[%s]}}`,
			pages < 5, strings.Join(items, ","))
	}))
	defer srv.Close()

	cl := newTestClient(t, srv.URL)

	// 第一页 20 条：应该只打 1 次上游请求
	p, err := cl.ConvListPage(0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 1 {
		t.Fatalf("首页应只打 1 次上游请求，实际 %d 次（旧实现会翻到底）", pages)
	}
	if len(p.Items) != 20 || p.HasPrev || !p.HasNext {
		t.Fatalf("首页元数据错: len=%d prev=%v next=%v", len(p.Items), p.HasPrev, p.HasNext)
	}
	if p.Total != -1 {
		t.Fatalf("上游无 total，应为 -1（不臆造），实际 %d", p.Total)
	}

	// 非页边界 offset（25）：需要两页，且第一页的后 5 条要被丢掉
	pages = 0
	p2, err := cl.ConvListPage(25, 20)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 {
		t.Fatalf("offset=25 limit=20 只需 2 页，实际 %d 页", pages)
	}
	if len(p2.Items) != 20 {
		t.Fatalf("应返回 20 条，实际 %d", len(p2.Items))
	}
	// 第 26 条（全局 index 25）应是结果第一条：它在第 1 页的第 6 个位置（0-based 5），
	// 正好验证「页内丢弃前 N 条」这一半逻辑（不只看页数）。
	if !strings.Contains(string(p2.Items[0]), `"title":"P1-5"`) {
		t.Fatalf("页内丢弃错，第一条是 %s", p2.Items[0])
	}
	if !p2.HasPrev || !p2.HasNext {
		t.Fatalf("中间页应 prev+next 都有，实际 prev=%v next=%v", p2.HasPrev, p2.HasNext)
	}
}

// TestConvListPageLastPage 末页 has_next=false（否则面板会永远显示「下一页」）。
func TestConvListPageLastPage(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		fmt.Fprintf(w, `{"status":0,"result":{"has_more":false,"conversation_list":[`+
			`{"conversation_id":"%024x","title":"only"}]}}`, 1)
	}))
	defer srv.Close()
	cl := newTestClient(t, srv.URL)
	p, err := cl.ConvListPage(0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 1 || p.HasNext || p.HasPrev {
		t.Fatalf("单页数据应 prev=next=false，实际 len=%d prev=%v next=%v",
			len(p.Items), p.HasPrev, p.HasNext)
	}
	// limit 大于本页条目数且上游 has_more=false ⇒ 不应再翻页
	if pages != 1 {
		t.Fatalf("上游已 has_more=false，不该继续翻页，实际 %d 次", pages)
	}
}
