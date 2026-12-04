// 智谱清言 dashboard 面板前端（对标 chatgpt-cli 的 dash，W3-84）。
// 面板跑在 iframe 内（gateway 反代 /ext/<id>/*），**文档资源一律用相对路径**；
// 会话数据来自本插件 serve 的 /api/*（同源 fetch），不经宿主管理面。
const $$ = (sel) => document.querySelector(sel);
const $$all = (sel) => Array.from(document.querySelectorAll(sel));

// api 发起同源请求（相对路径）。
//
// **路径必须相对文档，不能用根绝对路径**（W3-61 红线）：面板被 gateway 反代到
// `/ext/<id>/`，`fetch('/api/xxx')` 会发到宿主 origin 的 `/api/xxx`（404），
// 而不是插件的 `/ext/<id>/api/xxx`。用 curl 直连网关看着是好的，一跳 iframe 就全 404。
async function api(path, opt) {
  const r = await fetch(path, Object.assign({ credentials: 'same-origin' }, opt || {}));
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || path + ' 请求失败');
  return data;
}

function esc(s) { return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])); }
// 上游时间形如 "2026-10-16 08:21:22"（本地时间），new Date 在 Chrome 下能解析，
// 解析失败就原样显示，不做二次格式化（免得把一个能看的字符串变成 "Invalid Date"）。
function fmtTime(s) {
  if (!s) return '';
  const d = new Date(String(s).replace(' ', 'T'));
  return isNaN(d) ? s : d.toLocaleString('zh-CN');
}

function showErr(msg) {
  const box = $$('#errBox');
  if (msg) { box.textContent = msg; box.hidden = false; } else box.hidden = true;
}
let toastTimer = null;
function toast(msg) {
  const t = $$('#toast');
  t.textContent = msg; t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 2600);
}

// ---------- 账号 / 助手选择 ----------
// 会话是**账号级**数据，不同账号看到各自上游的会话（W3-80）；
// glm 的会话还是 (assistant_id, conversation_id) 二元组，查历史/删除时
// assistant_id 必须匹配，否则上游静默返回空列表 —— 所以要显式选助手。
let authSel = '';
let agentSel = '';

async function loadAccounts() {
  const wrap = $$('#acctPickWrap'), sel = $$('#acctPick');
  wrap.hidden = true;
  let accounts = [];
  try { accounts = (await api('api/accounts')).accounts || []; } catch (e) { return; }
  if (!accounts.length) { showErr('没有可用凭据：先在本面板账号页或 CLI 登录一次'); return; }
  if (!authSel || !accounts.some((a) => a.auth === authSel)) authSel = accounts[0].auth;
  sel.innerHTML = accounts.map((a) => {
    const label = (a.name || a.auth) + (a.expired ? '（已过期）' : '');
    return `<option value="${esc(a.auth)}"${a.auth === authSel ? ' selected' : ''}>${esc(label)}</option>`;
  }).join('');
  wrap.hidden = false;
}

async function loadAgents() {
  const wrap = $$('#agentPickWrap'), sel = $$('#agentPick');
  let list = [];
  try { list = (await api('api/agents')).agents || []; } catch (e) { return; }
  if (!list.length) return;
  // 首项是「全部」（空值）：列表端点不过滤，能一次看到所有 agent 的会话。
  const opts = [{ alias: '', assistant_id: '' }].concat(list);
  if (!opts.some((a) => a.alias === agentSel)) agentSel = '';
  sel.innerHTML = opts.map((a) => {
    const label = a.alias ? a.alias : '全部助手';
    return `<option value="${esc(a.alias)}"${a.alias === agentSel ? ' selected' : ''}>${esc(label)}</option>`;
  }).join('');
  wrap.hidden = false;
}

// withAuth 把账号与助手拼进查询串（空则不带）。
function withAuth(path) {
  const q = [];
  if (authSel) q.push('auth=' + encodeURIComponent(authSel));
  if (agentSel) q.push('agent=' + encodeURIComponent(agentSel));
  if (!q.length) return path;
  return path + (path.includes('?') ? '&' : '?') + q.join('&');
}

// ---------- 列表视图 ----------
// 分页：一次只拉一页（W3-84）。上游 recent_list 无 total，只有 has_more，
// 因此 pager 只显示页码、不显示「共 N 条」——不臆造总数。
let convPage = { items: [], offset: 0, limit: 20, hasPrev: false, hasNext: false };

async function loadList(offset) {
  showErr('');
  const body = $$('#listBody');
  body.innerHTML = '<div class="empty">正在加载…</div>';
  try {
    const data = await api(withAuth('api/convs') + '&offset=' + (offset || 0) + '&limit=' + convPage.limit);
    convPage = {
      items: data.items || [], offset: data.offset || 0, limit: data.limit || convPage.limit,
      hasPrev: !!data.has_prev, hasNext: !!data.has_next,
    };
    renderList();
  } catch (e) {
    showErr(e.message);
    body.innerHTML = '<div class="empty">加载失败</div>';
    renderPager();
  }
}

function renderList() {
  const body = $$('#listBody');
  const grep = ($$('#grep').value || '').trim();
  const items = convPage.items.filter((it) => !grep || (it.title || '').includes(grep));
  body.innerHTML = items.length ? items.map((it) => `
    <div class="conv-card" data-id="${esc(it.conversation_id || it.id)}" data-agent="${esc(it.assistant_id || '')}">
      <div class="conv-main">
        <div class="conv-title">${esc(it.title || '(无标题)')}</div>
        <div class="conv-snippet">${esc(it.conversation_id || it.id)}</div>
      </div>
      <div class="conv-meta">${fmtTime(it.update_time || it.create_time)}</div>
    </div>`).join('') : `<div class="empty">${convPage.items.length ? '本页无匹配会话' : '暂无会话'}</div>`;
  $$all('.conv-card').forEach((c) => c.addEventListener('click', () => openConv(c.dataset.id, c.dataset.agent)));
  renderPager();
}

// renderPager 只在真的有多页或已经翻过时显示（单页账号不占地方）。
function renderPager() {
  const pager = $$('#pager');
  if (!pager) return;
  const { offset, limit, hasPrev, hasNext } = convPage;
  if (!hasPrev && !hasNext) { pager.hidden = true; return; }
  pager.hidden = false;
  const pageNo = Math.floor(offset / limit) + 1;
  pager.innerHTML = `
    <button class="btn" id="btnPrev" ${hasPrev ? '' : 'disabled'}>← 上一页</button>
    <span class="pager-info">第 ${pageNo} 页${hasNext ? '' : '（末页）'}</span>
    <button class="btn" id="btnNext" ${hasNext ? '' : 'disabled'}>下一页 →</button>`;
  const prev = $$('#btnPrev'), next = $$('#btnNext');
  if (prev) prev.addEventListener('click', () => loadList(Math.max(0, offset - limit)));
  if (next) next.addEventListener('click', () => loadList(offset + limit));
}

// ---------- 详情视图 ----------
let current = null;      // { conversation_id, title, count, turns, agent_id }
let currentAgent = '';   // 打开详情时用的 assistant_id（删/改名要用同一个）

async function openConv(id, agent) {
  showErr('');
  currentAgent = agent || agentSel;   // 列表项自带 assistant_id，优先用它
  $$('#listView').hidden = true;
  $$('#detailView').hidden = false;
  $$('#btnBack').hidden = false;
  $$('#detailTitle').textContent = '加载中…';
  $$('#detailMeta').textContent = '';
  const body = $$('#detailBody');
  body.innerHTML = '<div class="empty">正在加载…</div>';
  try {
    const data = await api(withAuth('api/convs/' + encodeURIComponent(id)));
    current = data;
    $$('#detailTitle').textContent = data.title || '(无标题)';
    $$('#detailMeta').textContent = `共 ${data.count} 轮 · ${data.conversation_id}`;
    if (!data.turns || !data.turns.length) {
      body.innerHTML = '<div class="empty">会话没有可读轮次（若确认有历史，多半是助手类型不匹配）</div>';
      return;
    }
    body.innerHTML = data.turns.map((t) => {
      const r = t.reasoning ? `<div class="turn-r">${esc(t.reasoning)}</div>` : '';
      const imgs = (t.images && t.images.length) ? `<div class="turn-meta">${t.images.length} 张图</div>` : '';
      const meta = t.created_at ? `<div class="turn-meta">${esc(fmtTime(t.created_at))}</div>` : '';
      return `<div class="turn">
        <div class="turn-q">${esc(t.user)}</div>
        ${r}
        <div class="turn-a">${esc(t.text || '(无回答)')}</div>
        ${imgs}${meta}
      </div>`;
    }).join('');
  } catch (e) {
    showErr(e.message);
    body.innerHTML = '<div class="empty">加载失败</div>';
  }
}

function backToList() {
  $$('#detailView').hidden = true;
  $$('#btnBack').hidden = true;
  $$('#listView').hidden = false;
}

// ---------- 写操作：改名 / 删除 ----------
async function renameCurrent() {
  if (!current) return;
  const title = prompt('新的会话标题', current.title || '');
  if (title == null) return;
  const t = title.trim();
  if (!t) { showErr('标题不能为空'); return; }
  try {
    await api('api/convs/' + encodeURIComponent(current.conversation_id) + '/rename', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ auth: authSel, agent: currentAgent, title: t }),
    });
    current.title = t;
    $$('#detailTitle').textContent = t;
    toast('已改名');
    // 列表里那一行的标题也要跟着变（不重新拉整页，省一次上游请求）
    const card = $$all('.conv-card').find((c) => c.dataset.id === current.conversation_id);
    if (card) { const el = card.querySelector('.conv-title'); if (el) el.textContent = t; }
  } catch (e) { showErr(e.message); }
}

async function deleteCurrent() {
  if (!current) return;
  // 删除不可恢复：二次确认，并明确写出会删哪个会话。
  const ok = confirm(`确认删除会话「${current.title || current.conversation_id}」？\n\n删除不可恢复。`);
  if (!ok) return;
  try {
    await api('api/convs/' + encodeURIComponent(current.conversation_id) + '/delete', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ auth: authSel, agent: currentAgent, confirm: true }),
    });
    toast('已删除');
    current = null;
    backToList();
    await loadList(convPage.offset); // 原地刷新当前页
  } catch (e) { showErr(e.message); }
}

// ---------- Markdown 导出 ----------
function toMarkdown(data) {
  const lines = ['# ' + (data.title || '智谱清言 会话'), '',
    '> 导出时间：' + new Date().toLocaleString('zh-CN'), ''];
  (data.turns || []).forEach((t, i) => {
    lines.push('## 第 ' + (i + 1) + ' 轮', '', '**用户：**', '', t.user || '', '');
    if (t.reasoning) {
      lines.push('<details><summary>思考过程</summary>', '', t.reasoning, '', '</details>', '');
    }
    lines.push('**助手：**', '', t.text || '(无回答)', '');
    if (t.images && t.images.length) {
      t.images.forEach((u) => lines.push('![](' + u + ')'));
      lines.push('');
    }
  });
  return lines.join('\n');
}

function exportMarkdown() {
  if (!current) return;
  const name = (current.title || 'glm-export').replace(/[\\/:*?"<>|]/g, '_') + '.md';
  const blob = new Blob([toMarkdown(current)], { type: 'text/markdown;charset=utf-8' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

// ---------- 事件绑定 ----------
$$('#btnRefresh').addEventListener('click', () => loadList(convPage.offset));
$$('#grep').addEventListener('input', renderList);
$$('#btnBack').addEventListener('click', backToList);
$$('#btnExport').addEventListener('click', exportMarkdown);
$$('#btnRename').addEventListener('click', renameCurrent);
$$('#btnDelete').addEventListener('click', deleteCurrent);
// 切账号/助手：会话列表与历史都变了，回列表从第一页重新拉
$$('#acctPick').addEventListener('change', async (e) => {
  authSel = e.target.value; backToList(); convPage.offset = 0; await loadList(0);
});
$$('#agentPick').addEventListener('change', async (e) => {
  agentSel = e.target.value; backToList(); convPage.offset = 0; await loadList(0);
});

// 主题跟随：同源读宿主 localStorage，storage 事件自动跟随；message 兜底广播。
try {
  const t = JSON.parse(localStorage.getItem('ww3.theme') || '{}');
  if (t.mode || t.accent) {
    const dark = t.mode === 'dark' || (t.mode === 'auto' && !window.matchMedia('(prefers-color-scheme: light)').matches);
    document.documentElement.setAttribute('data-mode', dark ? 'dark' : 'light');
    document.documentElement.setAttribute('data-accent', t.accent || 'blue');
  }
} catch (_) {}
window.addEventListener('storage', (e) => {
  if (e.key !== 'ww3.theme') return;
  try {
    const t = JSON.parse(e.newValue || '{}');
    const dark = t.mode === 'dark' || (t.mode === 'auto' && !window.matchMedia('(prefers-color-scheme: light)').matches);
    document.documentElement.setAttribute('data-mode', dark ? 'dark' : 'light');
    document.documentElement.setAttribute('data-accent', t.accent || 'blue');
  } catch (_) {}
});
window.addEventListener('message', (ev) => {
  const d = ev.data || {};
  if (d.type === 'ww3-theme') {
    const dark = d.mode === 'dark' || (d.mode === 'auto' && !window.matchMedia('(prefers-color-scheme: light)').matches);
    document.documentElement.setAttribute('data-mode', dark ? 'dark' : 'light');
    if (d.accent) document.documentElement.setAttribute('data-accent', d.accent);
  }
});

// 先取账号与助手（决定下拉框与后续请求带哪个参数），再拉会话列表。
(async () => { await Promise.all([loadAccounts(), loadAgents()]); await loadList(0); })();
