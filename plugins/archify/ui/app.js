(function () {
  'use strict';

  const state = {
    items: [],
    filtered: [],
    selectedKey: '',
    sources: [],
    libraryDir: '',
    workspaceRoot: '',
    busy: false,
  };

  const el = (id) => document.getElementById(id);

  function bridgeInvoke(capabilityId, input) {
    const internals = window.__TAURI_INTERNALS__ || {};
    if (typeof internals.invoke !== 'function') {
      const error = new Error('当前不在 HiMind Agent 工作台内，产物库需要扩展视图环境。');
      error.code = 'bridge_unavailable';
      return Promise.reject(error);
    }
    return internals.invoke('invoke_plugin_view_capability', {
      capabilityId: capabilityId,
      input: input || {},
    });
  }

  function describe(error) {
    if (error && error.code === 'bridge_unavailable') return error.message;
    if (typeof error === 'string') return error;
    if (error && error.message) return error.message;
    return '未知错误';
  }

  function notify(message, tone) {
    const node = el('notice');
    if (!message) {
      node.hidden = true;
      node.textContent = '';
      node.className = 'notice';
      return;
    }
    node.hidden = false;
    node.className = 'notice' + (tone ? ' ' + tone : '');
    node.textContent = message;
  }

  function escapeHtml(value) {
    return String(value == null ? '' : value)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function fmtDate(value) {
    if (!value) return '—';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return String(value);
    return date.toLocaleString('zh-CN', {
      year: 'numeric', month: '2-digit', day: '2-digit',
      hour: '2-digit', minute: '2-digit',
    });
  }

  function formatBytes(value) {
    const size = Number(value || 0);
    if (!size) return '—';
    if (size < 1024) return size + ' B';
    if (size < 1024 * 1024) return (size / 1024).toFixed(0) + ' KB';
    return (size / 1024 / 1024).toFixed(1) + ' MB';
  }

  function gateInfo(item) {
    if (item.missing) return { label: '文件缺失', tone: 'missing' };
    const gates = item.gates || {};
    const values = Object.values(gates);
    if (!values.length) return { label: '未校验', tone: 'muted' };
    if (values.some((value) => value === 'fail' || value === 'failed')) {
      return { label: '失败', tone: 'fail' };
    }
    if (values.every((value) => value === 'pass')) {
      return { label: '通过', tone: 'pass' };
    }
    return { label: '注意', tone: 'attention' };
  }

  function chipTone(value) {
    if (value === 'pass') return 'pass';
    if (value === 'fail' || value === 'failed') return 'fail';
    if (value === 'skipped' || value === 'not-run' || value === 'attention') return 'attention';
    return 'muted';
  }

  const COUNT_LABELS = {
    components: '组件',
    connections: '关系',
    boundaries: '边界',
    entities: '实体',
    relationships: '关系',
    participants: '参与者',
    messages: '消息',
    steps: '步骤',
    nodes: '节点',
    edges: '边',
    findings: '发现',
    warning: '警告',
    error: '错误',
    info: '信息',
  };

  function formatCounts(item) {
    const counts = item.counts || {};
    const parts = [];
    for (const [key, value] of Object.entries(counts)) {
      if (typeof value === 'number' && value > 0) {
        parts.push(value + ' ' + (COUNT_LABELS[key] || key));
      }
      if (parts.length >= 3) break;
    }
    return parts.join(' · ') || '—';
  }

  function renderGates(gates) {
    const labels = {
      validate: '校验',
      deliver: '交付',
      check: '检查',
      'browser-check': '浏览器',
      export: 'SVG',
      analysis: '分析',
    };
    const entries = Object.entries(gates || {});
    if (!entries.length) return '<span class="muted">没有门禁记录</span>';
    return entries.map(([key, value]) => (
      '<span class="chip ' + chipTone(value) + '">' + escapeHtml(labels[key] || key) + ' ' + escapeHtml(value) + '</span>'
    )).join('');
  }

  function setBusy(busy) {
    state.busy = busy;
    el('refresh').disabled = busy;
    el('scan').disabled = busy;
  }

  async function load() {
    try {
      setBusy(true);
      const result = await bridgeInvoke('archify.library.list', { limit: 500 });
      state.items = Array.isArray(result.items) ? result.items : [];
      state.libraryDir = result.library_dir || '';
      state.sources = Array.isArray(result.sources) ? result.sources : [];
      el('library-path').textContent = state.libraryDir || '';
      renderProjectFilter();
      applyFilters();
      if (!state.items.length) {
        notify('还没有索引产物。先在项目里渲染一张图或跑一次分析，再扫描项目目录。', 'info');
      } else {
        notify('');
      }
    } catch (error) {
      notify(describe(error), 'error');
    } finally {
      setBusy(false);
    }
  }

  function renderProjectFilter() {
    const select = el('project-filter');
    const current = select.value;
    const projects = new Map();
    for (const item of state.items) {
      const project = item.project || {};
      if (project.id) projects.set(project.id, project.name || project.id);
    }
    select.innerHTML = '<option value="">全部项目</option>' + Array.from(projects.entries())
      .map(([id, name]) => '<option value="' + escapeHtml(id) + '">' + escapeHtml(name) + '</option>')
      .join('');
    if (Array.from(projects.keys()).includes(current)) select.value = current;
  }

  function applyFilters() {
    const query = el('search').value.trim().toLowerCase();
    const project = el('project-filter').value;
    const family = el('family-filter').value;
    const gate = el('gate-filter').value;
    state.filtered = state.items.filter((item) => {
      if (project && (item.project || {}).id !== project) return false;
      if (family && item.family !== family) return false;
      if (query) {
        const haystack = [item.title, item.type, item.artifact_id, (item.project || {}).name]
          .join(' ').toLowerCase();
        if (!haystack.includes(query)) return false;
      }
      if (gate && gate !== 'any') {
        const info = gateInfo(item);
        if (gate === 'pass' && info.tone !== 'pass') return false;
        if (gate === 'attention' && info.tone !== 'attention' && info.tone !== 'fail') return false;
        if (gate === 'missing' && !item.missing) return false;
      }
      return true;
    });
    renderList();
  }

  function renderList() {
    const list = el('list');
    if (!state.filtered.length) {
      list.innerHTML = '<div class="list-empty">' + (state.items.length ? '没有符合筛选的产物' : '还没有产物')
        + '<span>在项目里生成图或运行分析后，点击“扫描目录”。</span></div>';
      return;
    }
    list.innerHTML = state.filtered.map((item) => {
      const info = gateInfo(item);
      const project = (item.project || {}).name || '未命名项目';
      const selected = item.record_key === state.selectedKey ? ' selected' : '';
      return '<button type="button" class="card' + selected + '" data-key="' + escapeHtml(item.record_key) + '">'
        + '<div class="card-top"><span class="type-dot ' + escapeHtml(item.family || '') + '"></span>'
        + '<span class="card-title">' + escapeHtml(item.title || item.artifact_id) + '</span>'
        + '<span class="chip ' + info.tone + '">' + escapeHtml(info.label) + '</span></div>'
        + '<div class="card-meta"><span>' + escapeHtml(project) + '</span><span class="sep">·</span>'
        + '<span>' + escapeHtml(item.type || item.family || '') + '</span><span class="sep">·</span>'
        + '<span>' + escapeHtml(fmtDate(item.created_at)) + '</span></div>'
        + '<div class="card-bottom"><span class="counts">' + escapeHtml(formatCounts(item)) + '</span>'
        + '<span class="mono small">' + escapeHtml(item.artifact_id || '') + '</span></div>'
        + '</button>';
    }).join('');
    list.querySelectorAll('.card').forEach((card) => {
      card.addEventListener('click', () => selectItem(card.dataset.key));
    });
    if (state.selectedKey) {
      const selected = state.filtered.find((item) => item.record_key === state.selectedKey);
      if (selected) renderDetail(selected);
    }
  }

  function selectItem(key) {
    state.selectedKey = key;
    renderList();
    const item = state.items.find((entry) => entry.record_key === key);
    if (item) renderDetail(item);
  }

  function currentItem() {
    return state.items.find((entry) => entry.record_key === state.selectedKey) || null;
  }

  function renderDetail(item) {
    const info = gateInfo(item);
    const project = item.project || {};
    const primary = item.primary || {};
    const candidate = item.candidate || {};
    const commit = item.commit || {};
    const detail = el('detail');
    detail.innerHTML = ''
      + '<div class="detail-head"><div><span class="eyebrow">'
      + escapeHtml(item.family || '') + ' / ' + escapeHtml(item.type || '') + '</span>'
      + '<h2>' + escapeHtml(item.title || item.artifact_id) + '</h2></div>'
      + '<span class="chip ' + info.tone + '">' + escapeHtml(info.label) + '</span></div>'
      + '<div class="detail-meta">' + escapeHtml(project.name || '未命名项目')
      + '<span class="sep">·</span>' + escapeHtml(fmtDate(item.created_at)) + '</div>'
      + '<dl class="facts">'
      + '<div><dt>主产物</dt><dd class="path">' + escapeHtml(primary.path || '—') + '</dd></div>'
      + '<div><dt>候选 JSON</dt><dd class="path">' + escapeHtml(candidate.path || '—') + '</dd></div>'
      + '<div><dt>项目根</dt><dd class="path">' + escapeHtml(project.root || '—') + '</dd></div>'
      + '<div><dt>提交</dt><dd>' + escapeHtml(commit.revision ? commit.revision.slice(0, 12) : '—') + '</dd></div>'
      + '<div><dt>大小</dt><dd>' + escapeHtml(formatBytes(primary.bytes)) + '</dd></div>'
      + '<div><dt>可视复核</dt><dd>' + escapeHtml(item.visual_review || '—') + '</dd></div>'
      + '</dl>'
      + '<div class="gates">' + renderGates(item.gates) + '</div>'
      + '<div class="detail-actions">'
      + '<button class="button primary" data-action="open" type="button">打开</button>'
      + '<button class="button" data-action="reveal" type="button">定位</button>'
      + '<button class="button danger" data-action="remove" type="button">从库移除</button>'
      + '</div>'
      + '<div class="detail-note">只移除索引，不删除项目里的文件。</div>';
  }

  async function openArtifact(action) {
    const item = currentItem();
    if (!item) return;
    try {
      const result = await bridgeInvoke('archify.library.open', {
        record_key: item.record_key,
        action: action,
      });
      if (!result || !result.ok) throw new Error((result && result.error) || '打开失败');
    } catch (error) {
      notify(describe(error), 'error');
    }
  }

  async function removeArtifact() {
    const item = currentItem();
    if (!item) return;
    if (!window.confirm('从产物库移除这条索引？项目里的文件不会被删除。')) return;
    try {
      const result = await bridgeInvoke('archify.library.remove', { record_key: item.record_key });
      if (!result || !result.ok) throw new Error((result && result.error) || '移除失败');
      state.selectedKey = '';
      await load();
      notify('已从产物库移除索引。', 'success');
    } catch (error) {
      notify(describe(error), 'error');
    }
  }

  async function scanRoots() {
    const raw = el('scan-root').value.trim();
    const roots = raw
      ? raw.split(/[\n,;]+/).map((value) => value.trim()).filter(Boolean)
      : [];
    try {
      setBusy(true);
      const result = await bridgeInvoke('archify.library.reindex', { roots: roots });
      if (!result || !result.ok) throw new Error((result && result.error) || '扫描失败');
      const summary = result.result || {};
      const missing = Array.isArray(summary.missing_roots) ? summary.missing_roots.length : 0;
      notify('扫描完成：新增 ' + (summary.added || 0) + '，更新 ' + (summary.updated || 0)
        + (missing ? '，缺失目录 ' + missing : ''), 'success');
      await load();
    } catch (error) {
      notify(describe(error), 'error');
    } finally {
      setBusy(false);
    }
  }

  async function loadContext() {
    try {
      const context = await window.__TAURI_INTERNALS__.invoke('get_plugin_view_context', {});
      state.workspaceRoot = (context && context.workspace_root) || '';
      if (state.workspaceRoot) el('scan-root').value = state.workspaceRoot;
    } catch (_) {
      state.workspaceRoot = '';
    }
  }

  function bind() {
    el('refresh').addEventListener('click', load);
    el('scan').addEventListener('click', scanRoots);
    el('search').addEventListener('input', applyFilters);
    el('project-filter').addEventListener('change', applyFilters);
    el('family-filter').addEventListener('change', applyFilters);
    el('gate-filter').addEventListener('change', applyFilters);
    el('detail').addEventListener('click', (event) => {
      const button = event.target.closest('[data-action]');
      if (!button) return;
      const action = button.dataset.action;
      if (action === 'open') openArtifact('open');
      if (action === 'reveal') openArtifact('reveal');
      if (action === 'remove') removeArtifact();
    });
  }

  async function init() {
    bind();
    await loadContext();
    await load();
  }

  init();
})();
