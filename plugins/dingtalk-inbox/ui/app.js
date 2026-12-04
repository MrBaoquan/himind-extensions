// 钉钉待办清单 · 视图脚本
//
// 三条能力：environment.status（能不能跑）、auth.*（登录授权）、inbox.list（挖清单）。
// 宿主桥接优先用 HiMindView.callCapability，旧宿主回落到 Tauri invoke。

const CAPABILITY = {
  environment: 'dingtalk.environment.status',
  authStatus: 'dingtalk.auth.status',
  authStart: 'dingtalk.auth.start',
  authCancel: 'dingtalk.auth.cancel',
  inbox: 'dingtalk.inbox.list',
};

const TRIAGE = [
  { key: 'now', title: '今天该回', hint: '近两天内，或对方给了明确时间压力' },
  { key: 'week', title: '本周跟进', hint: '是待办性质，但不急于今天' },
  { key: 'stale', title: '超期未回', hint: '超过一周没回，可能已线下解决，需要确认后关闭' },
  { key: 'notify', title: '机器通知', hint: '自动推送，不需要逐条回' },
  { key: 'fragment', title: '上下文碎片', hint: '只有「可以了」「不是」这类短语，需回看上文' },
];

const state = {
  days: 30,
  env: null,
  auth: null,
  inbox: null,
  loading: false,
  error: null,
  polling: null,
};

const elements = {
  subtitle: document.getElementById('subtitle'),
  days: document.getElementById('days'),
  refresh: document.getElementById('refresh'),
  live: document.getElementById('live'),
  auth: document.getElementById('auth'),
  overview: document.getElementById('overview'),
  list: document.getElementById('list'),
  footnote: document.getElementById('footnote'),
};

// ---------- 宿主桥接 ----------

function callCapability(id, input) {
  const host = window.HiMindView;
  if (host && typeof host.callCapability === 'function') {
    return host.callCapability(id, input || {});
  }
  const internals = window.__TAURI_INTERNALS__ || {};
  if (typeof internals.invoke === 'function') {
    return internals.invoke('invoke_plugin_view_capability', {
      capabilityId: id,
      input: input || {},
    });
  }
  return Promise.reject(new Error('当前宿主不支持能力调用，请在 HiMind Agent 的插件视图中打开'));
}

function mayPoll() {
  const host = window.HiMindView;
  return !document.hidden && !(host && host.visible === false);
}

// ---------- 工具 ----------

function escapeHtml(text) {
  return String(text == null ? '' : text)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function announce(message) {
  elements.live.textContent = message || '';
}

function shortTime(iso) {
  if (!iso || iso.length < 16) return '';
  return `${iso.slice(5, 10).replace('-', '/')} ${iso.slice(11, 16)}`;
}

function errorText(error) {
  const message = (error && (error.message || error.data || error)) || '未知错误';
  return String(message).replace(/^Error:\s*/, '');
}

function isAuthRequired(message) {
  return /DINGTALK_AUTH_REQUIRED|未登录|not_authenticated/i.test(String(message || ''));
}

function isDwsMissing(message) {
  return /DWS_UNAVAILABLE|找不到 dws/i.test(String(message || ''));
}

// ---------- 渲染 ----------

function renderAuth() {
  const env = state.env || {};
  const auth = state.auth || {};
  const ready = Boolean(env.ready);
  const authenticated = Boolean(auth.authenticated);
  const login = auth.login || null;
  const pending = Boolean(auth.pending) && login && login.url;

  if (authenticated && ready) {
    elements.auth.hidden = false;
    elements.auth.className = 'card card-ok';
    elements.auth.innerHTML = `
      <div class="identity">
        <span class="avatar" aria-hidden="true">${escapeHtml((auth.user_name || '钉').slice(0, 1))}</span>
        <div>
          <strong>${escapeHtml(auth.user_name || '已登录')}</strong>
          <small>${escapeHtml(auth.corp_name || '')}</small>
        </div>
      </div>
      <p class="hint">钉钉 CLI 已就绪${env.dws && env.dws.version ? ` · ${escapeHtml(env.dws.version)}` : ''}</p>
    `;
    return;
  }

  elements.auth.hidden = false;
  elements.auth.className = 'card card-attention';

  if (!ready) {
    const command = (env.next_action || '').match(/npm install -g [\w-]+/);
    elements.auth.innerHTML = `
      <h2>先补齐运行环境</h2>
      <p class="hint">${escapeHtml(env.next_action || '钉钉 CLI 尚不可用')}</p>
      ${command ? `<div class="command"><code>${escapeHtml(command[0])}</code><button type="button" class="btn btn-quiet" data-copy="${escapeHtml(command[0])}">复制</button></div>` : ''}
      <div class="row">
        <button type="button" class="btn" data-action="recheck">重新检测</button>
      </div>
    `;
    return;
  }

  if (pending) {
    elements.auth.innerHTML = `
      <h2>等待你在浏览器里授权</h2>
      <p class="hint">已打开一次性的钉钉授权链接。完成后回到这里点「我已授权」。</p>
      <div class="command command-link">
        <a href="${escapeHtml(login.url)}" target="_blank" rel="noreferrer noopener">在浏览器中打开授权页</a>
        <button type="button" class="btn btn-quiet" data-copy="${escapeHtml(login.url)}">复制链接</button>
      </div>
      <div class="row">
        <button type="button" class="btn btn-primary" data-action="confirm">我已授权，刷新</button>
        <button type="button" class="btn btn-quiet" data-action="cancel">取消</button>
      </div>
    `;
    return;
  }

  elements.auth.innerHTML = `
    <h2>钉钉还没登录</h2>
    <p class="hint">登录由钉钉 CLI 自己完成，凭据不经过这个插件。授权一次即可长期复用。</p>
    ${login && login.state === 'failed' && login.message ? `<p class="error-line">${escapeHtml(login.message)}</p>` : ''}
    <div class="row">
      <button type="button" class="btn btn-primary" data-action="login">登录钉钉</button>
    </div>
  `;
}

function renderOverview() {
  const inbox = state.inbox;
  if (!inbox || !inbox.summary) {
    elements.overview.hidden = true;
    return;
  }
  const counts = inbox.summary.by_triage || {};
  const chips = [
    { key: 'now', label: '今天该回', tone: 'hot' },
    { key: 'week', label: '本周跟进', tone: 'warm' },
    { key: 'stale', label: '超期未回', tone: 'muted' },
    { key: 'notify', label: '机器通知', tone: 'quiet' },
    { key: 'done', label: '我已回过', tone: 'ok' },
  ];
  elements.overview.hidden = false;
  elements.overview.innerHTML = `
    <div class="chips">
      ${chips
        .map(
          (chip) => `<span class="chip chip-${chip.tone}"><b>${counts[chip.key] || 0}</b>${chip.label}</span>`,
        )
        .join('')}
    </div>
    <p class="overview-meta">采集于 ${escapeHtml(shortTime(inbox.summary.generated_at))} · 共 ${inbox.summary.total || 0} 条候选</p>
  `;
}

function renderItem(item) {
  const tags = [];
  if (item.is_broadcast) tags.push('群发');
  if ((item.signals || []).includes('含时间压力')) tags.push('有时间压力');
  if ((item.signals || []).includes('需决策/确认')) tags.push('需决策');
  if ((item.signals || []).includes('附媒体待看')) tags.push('有图/附件');
  if (item.reply_state === 'quoted_reply' || item.reply_state === 'after_message') tags.push('我已回');

  const where = item.single_chat ? `${item.conversation_title || '单聊'}（单聊）` : item.conversation_title || '未知会话';
  const meta = [shortTime(item.occurred_at), item.actor, where].filter(Boolean).map(escapeHtml).join(' · ');

  return `
    <li class="item">
      <p class="item-meta">${meta}</p>
      <p class="item-body">${escapeHtml(item.excerpt || item.title || '')}</p>
      ${tags.length ? `<p class="item-tags">${tags.map((tag) => `<span>${tag}</span>`).join('')}</p>` : ''}
    </li>
  `;
}

function renderList() {
  if (state.loading) {
    elements.list.innerHTML = '<div class="placeholder"><span class="spinner" aria-hidden="true"></span>正在采集钉钉信息…</div>';
    return;
  }
  if (state.error) {
    const message = errorText(state.error);
    elements.list.innerHTML = `
      <div class="placeholder placeholder-error">
        <p>${escapeHtml(message)}</p>
        ${isAuthRequired(message) ? '<button type="button" class="btn" data-action="login">去登录</button>' : ''}
        ${isDwsMissing(message) ? '<p class="hint">先安装钉钉 CLI，再点右上角刷新。</p>' : ''}
      </div>
    `;
    return;
  }
  const inbox = state.inbox;
  if (!inbox || !Array.isArray(inbox.items)) {
    elements.list.innerHTML = `
      <div class="placeholder">
        <p>还没有清单。</p>
        <p class="hint">点「刷新」开始采集；只读采集，不会改动钉钉里的任何数据。</p>
      </div>
    `;
    return;
  }

  const groups = TRIAGE.map((group) => ({
    ...group,
    items: inbox.items.filter((item) => item.triage === group.key),
  })).filter((group) => group.items.length > 0);

  if (groups.length === 0) {
    elements.list.innerHTML = '<div class="placeholder"><p>这段时间没有需要你回的事。</p></div>';
    return;
  }

  elements.list.innerHTML = groups
    .map(
      (group) => `
      <section class="group">
        <header class="group-head">
          <h2>${group.title}<span class="count">${group.items.length}</span></h2>
          <p>${group.hint}</p>
        </header>
        <ul class="items">${group.items.map(renderItem).join('')}</ul>
      </section>`,
    )
    .join('');
}

function renderFoot() {
  const inbox = state.inbox;
  if (!inbox) {
    elements.footnote.textContent = '';
    return;
  }
  const parts = [`来源 ${inbox.sources ? inbox.sources.join(' / ') : '全部'}`];
  if (inbox.truncated) parts.push('列表已截断，可用「范围」缩小后再看');
  if (inbox.summary && inbox.summary.warnings && inbox.summary.warnings.length) {
    parts.push(`采集告警 ${inbox.summary.warnings.length} 条`);
  }
  elements.footnote.textContent = parts.join(' · ');
}

function renderAll() {
  renderAuth();
  renderOverview();
  renderList();
  renderFoot();
  const username = state.auth && state.auth.user_name;
  elements.subtitle.textContent = username
    ? `${username} · 先看今天该回，再看超期未回`
    : '先确认登录与环境，再整理与我相关的事项';
}

// ---------- 交互 ----------

async function loadEnvironment() {
  try {
    state.env = await callCapability(CAPABILITY.environment, {});
  } catch (error) {
    state.env = { ready: false, next_action: errorText(error) };
  }
}

async function loadAuth() {
  try {
    state.auth = await callCapability(CAPABILITY.authStatus, {});
  } catch (error) {
    state.auth = { authenticated: false, reason: errorText(error) };
  }
}

async function loadInbox() {
  state.loading = true;
  state.error = null;
  renderAll();
  try {
    state.inbox = await callCapability(CAPABILITY.inbox, {
      workspace_root: '',
      days: state.days,
      max_items: 120,
    });
    announce(`已整理 ${state.inbox.summary ? state.inbox.summary.total : 0} 条候选`);
  } catch (error) {
    state.error = error;
    state.inbox = null;
    announce('采集失败');
  } finally {
    state.loading = false;
    renderAll();
  }
}

async function bootstrap() {
  await Promise.all([loadEnvironment(), loadAuth()]);
  renderAll();
  if (state.env && state.env.ready && state.auth && state.auth.authenticated) {
    await loadInbox();
  }
}

function startPolling() {
  stopPolling();
  state.polling = window.setInterval(async () => {
    if (!mayPoll()) return;
    await loadAuth();
    renderAll();
    if (state.auth && state.auth.authenticated) {
      stopPolling();
      announce('授权完成');
      await loadInbox();
    }
  }, 3000);
}

function stopPolling() {
  if (state.polling) {
    window.clearInterval(state.polling);
    state.polling = null;
  }
}

async function handleAction(action) {
  if (action === 'login') {
    announce('正在打开授权页');
    try {
      const result = await callCapability(CAPABILITY.authStart, {});
      await loadAuth();
      renderAll();
      if (result && result.state === 'pending') startPolling();
      if (result && result.state === 'done') await loadInbox();
    } catch (error) {
      state.error = error;
      state.auth = { authenticated: false, reason: errorText(error) };
      renderAll();
    }
    return;
  }
  if (action === 'confirm') {
    await loadAuth();
    renderAll();
    if (state.auth && state.auth.authenticated) {
      stopPolling();
      await loadInbox();
    } else {
      announce('还没检测到授权完成，稍等几秒再试');
    }
    return;
  }
  if (action === 'cancel') {
    stopPolling();
    try {
      await callCapability(CAPABILITY.authCancel, {});
    } catch (error) {
      // 取消失败不阻断界面，下一次状态刷新会收敛。
    }
    await loadAuth();
    renderAll();
    announce('已取消登录');
    return;
  }
  if (action === 'recheck') {
    await Promise.all([loadEnvironment(), loadAuth()]);
    renderAll();
    announce('已重新检测环境');
    return;
  }
}

document.addEventListener('click', async (event) => {
  const actionTarget = event.target.closest('[data-action]');
  if (actionTarget) {
    await handleAction(actionTarget.dataset.action);
    return;
  }
  const copyTarget = event.target.closest('[data-copy]');
  if (copyTarget) {
    try {
      await navigator.clipboard.writeText(copyTarget.dataset.copy);
      announce('已复制');
      copyTarget.textContent = '已复制';
      window.setTimeout(() => {
        copyTarget.textContent = '复制';
      }, 1500);
    } catch (error) {
      announce('复制失败，请手动选中文本');
    }
  }
});

elements.days.addEventListener('change', async (event) => {
  state.days = Number(event.target.value) || 30;
  if (state.auth && state.auth.authenticated) await loadInbox();
});

elements.refresh.addEventListener('click', async () => {
  await loadEnvironment();
  await loadAuth();
  renderAll();
  if (state.env && state.env.ready && state.auth && state.auth.authenticated) {
    await loadInbox();
  }
});

document.addEventListener('visibilitychange', () => {
  if (!document.hidden && state.auth && state.auth.pending) {
    loadAuth().then(renderAll);
  }
});

bootstrap();
