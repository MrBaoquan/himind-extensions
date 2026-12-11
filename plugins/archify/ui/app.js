(function () {
  'use strict';

  const state = {
    items: [],
    filtered: [],
    selectedKey: '',
    sources: [],
    libraryDir: '',
    workspaceRoot: '',
    summary: null,
    grouped: true,
    loading: false,
    retry: null,
  };

  const el = (id) => document.getElementById(id);

  const TYPE_LABELS = {
    architecture: '架构图',
    workflow: '工作流',
    sequence: '时序图',
    dataflow: '数据流',
    lifecycle: '状态机',
    erd: 'ERD',
    tree: '树',
    class: '类图',
    timeline: '时间线',
    waterfall: '瀑布图',
    report: '分析报告',
    findings: '发现清单',
    explainer: '讲解页',
    story: 'Story',
    pr: 'PR 评审包',
    compare: '版本对比',
  };

  const FAMILY_LABELS = {
    diagram: '图',
    analysis: '代码分析',
    explainer: '讲解页',
    story: 'Story',
    pr: 'PR',
    compare: '对比',
  };

  const REVIEW_LABELS = {
    'not-requested': '未请求',
    skipped: '已跳过',
    done: '已完成',
  };

  const GATE_LABELS = {
    validate: '校验',
    deliver: '交付',
    check: '检查',
    'browser-check': '浏览器',
    export: 'SVG',
    analysis: '分析',
  };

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

  function notify(message, tone, retry) {
    const node = el('notice');
    const text = el('notice-text');
    const retryButton = el('notice-retry');
    state.retry = typeof retry === 'function' ? retry : null;
    if (!message) {
      node.hidden = true;
      text.textContent = '';
      retryButton.hidden = true;
      return;
    }
    node.hidden = false;
    node.className = 'notice' + (tone ? ' ' + tone : '');
    node.setAttribute('role', tone === 'error' ? 'alert' : 'status');
    node.setAttribute('aria-live', tone === 'error' ? 'assertive' : 'polite');
    text.textContent = message;
    retryButton.hidden = !state.retry;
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
    if (item.missing) return { label: '文件缺失', tone: 'missing', rank: 0 };
    const gates = item.gates || {};
    const values = Object.values(gates);
    if (!values.length) return { label: '未校验', tone: 'muted', rank: 2 };
    if (values.some((value) => value === 'fail' || value === 'failed')) {
      return { label: '失败', tone: 'fail', rank: 1 };
    }
    if (values.every((value) => value === 'pass')) {
      return { label: '通过', tone: 'pass', rank: 3 };
    }
    return { label: '注意', tone: 'attention', rank: 1 };
  }

  function chipTone(value) {
    if (value === 'pass') return 'pass';
    if (value === 'fail' || value === 'failed') return 'fail';
    if (value === 'skipped' || value === 'not-run' || value === 'attention') return 'attention';
    return 'muted';
  }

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
    const entries = Object.entries(gates || {});
    if (!entries.length) return '<span class="muted">没有门禁记录</span>';
    return entries.map(([key, value]) => (
      '<span class="chip ' + chipTone(value) + '">' + escapeHtml(GATE_LABELS[key] || key) + ' ' + escapeHtml(value) + '</span>'
    )).join('');
  }

  function typeLabel(item) {
    return TYPE_LABELS[item.type] || item.type || FAMILY_LABELS[item.family] || item.family || '产物';
  }

  function familyLabel(item) {
    return FAMILY_LABELS[item.family] || item.family || '产物';
  }

  function reviewLabel(value) {
    return REVIEW_LABELS[value] || value || '—';
  }

  function gateCount(item) {
    const count = Object.keys(item.gates || {}).length;
    return count ? count + ' 项门禁' : '未校验';
  }

  function computeSummary(items) {
    const summary = {
      total: items.length,
      projects: new Set(items.map((item) => (item.project || {}).id).filter(Boolean)).size,
      pass: 0,
      attention: 0,
      missing: 0,
      unverified: 0,
      families: {},
      last_indexed_at: '',
    };
    for (const item of items) {
      summary.families[item.family] = (summary.families[item.family] || 0) + 1;
      if ((item.indexed_at || '') > summary.last_indexed_at) summary.last_indexed_at = item.indexed_at || '';
      const tone = gateInfo(item).tone;
      if (tone === 'pass') summary.pass += 1;
      else if (tone === 'missing') summary.missing += 1;
      else if (tone === 'attention' || tone === 'fail') summary.attention += 1;
      else summary.unverified += 1;
    }
    return summary;
  }

  function updateOverview() {
    const summary = state.summary || computeSummary(state.items);
    el('stat-total').textContent = summary.total || 0;
    el('stat-projects').textContent = summary.projects || 0;
    el('stat-attention').querySelector('strong').textContent = summary.attention || 0;
    el('stat-missing').querySelector('strong').textContent = summary.missing || 0;
    el('last-scan').textContent = summary.last_indexed_at ? fmtDate(summary.last_indexed_at) : '尚未扫描';
    el('stat-attention').setAttribute('aria-pressed', el('gate-filter').value === 'attention' ? 'true' : 'false');
    el('stat-missing').setAttribute('aria-pressed', el('gate-filter').value === 'missing' ? 'true' : 'false');
  }

  function setBusy(busy) {
    state.loading = busy;
    el('refresh').disabled = busy;
    el('sources-button').disabled = busy;
    el('rescan-all').disabled = busy;
    el('list').setAttribute('aria-busy', busy ? 'true' : 'false');
  }

  function renderSkeleton() {
    el('list').innerHTML = Array.from({ length: 4 }).map(() => (
      '<div class="skeleton-card" aria-hidden="true">'
      + '<div class="skeleton-line w70"></div>'
      + '<div class="skeleton-line w40"></div>'
      + '<div class="skeleton-line w50"></div>'
      + '</div>'
    )).join('');
  }

  async function load() {
    try {
      setBusy(true);
      renderSkeleton();
      const result = await bridgeInvoke('archify.library.list', { limit: 500 });
      state.items = Array.isArray(result.items) ? result.items : [];
      state.summary = result.summary || computeSummary(state.items);
      state.sources = Array.isArray(result.sources) ? result.sources : [];
      state.libraryDir = result.library_dir || '';
      el('library-path').textContent = state.libraryDir || '';
      el('library-path-panel').textContent = state.libraryDir || '';
      renderProjectFilter();
      renderSources();
      updateOverview();
      applyFilters();
      notify(state.items.length ? '' : '还没有索引产物。先在项目里渲染一张图或跑一次分析，再在“数据源”里添加并扫描项目目录。', 'info', null);
    } catch (error) {
      notify(describe(error), 'error', load);
      el('list').innerHTML = '<div class="list-empty">产物库加载失败<span>点击“重试”重新读取索引。</span></div>';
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

  function sortItems(items) {
    const sort = el('sort-filter').value;
    const copy = items.slice();
    copy.sort((left, right) => {
      if (sort === 'oldest') return String(left.created_at || '').localeCompare(String(right.created_at || ''));
      if (sort === 'project') {
        const byProject = String((left.project || {}).name || '').localeCompare(String((right.project || {}).name || ''), 'zh-CN');
        if (byProject) return byProject;
      }
      if (sort === 'attention') {
        const byRank = gateInfo(left).rank - gateInfo(right).rank;
        if (byRank) return byRank;
      }
      return String(right.created_at || '').localeCompare(String(left.created_at || ''));
    });
    return copy;
  }

  function applyFilters() {
    const query = el('search').value.trim().toLowerCase();
    const project = el('project-filter').value;
    const family = el('family-filter').value;
    const gate = el('gate-filter').value;
    const filtered = state.items.filter((item) => {
      if (project && (item.project || {}).id !== project) return false;
      if (family && item.family !== family) return false;
      if (query) {
        const haystack = [item.title, item.type, item.artifact_id, (item.project || {}).name, typeLabel(item)]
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
    state.filtered = sortItems(filtered);
    const count = state.filtered.length;
    el('result-count').textContent = count === state.items.length
      ? count + ' 条'
      : count + ' / ' + state.items.length + ' 条';
    updateOverview();
    renderList();
  }

  function cardHtml(item) {
    const info = gateInfo(item);
    const project = (item.project || {}).name || '未命名项目';
    const selected = item.record_key === state.selectedKey;
    return '<button type="button" class="card' + (selected ? ' selected' : '') + '" data-key="' + escapeHtml(item.record_key) + '" aria-pressed="' + (selected ? 'true' : 'false') + '">'
      + '<div class="card-top"><span class="type-dot ' + escapeHtml(item.family || '') + '"></span>'
      + '<span class="card-title">' + escapeHtml(item.title || item.artifact_id) + '</span>'
      + '<span class="chip ' + info.tone + '">' + escapeHtml(info.label) + '</span></div>'
      + '<div class="card-meta"><span>' + escapeHtml(project) + '</span><span class="sep">·</span>'
      + '<span>' + escapeHtml(typeLabel(item)) + '</span><span class="sep">·</span>'
      + '<span>' + escapeHtml(fmtDate(item.created_at)) + '</span></div>'
      + '<div class="card-bottom"><span class="counts">' + escapeHtml(formatCounts(item)) + '</span>'
      + '<span class="muted">' + escapeHtml(gateCount(item)) + '</span></div>'
      + '</button>';
  }

  function renderList() {
    const list = el('list');
    if (!state.filtered.length) {
      list.innerHTML = '<div class="list-empty">' + (state.items.length ? '没有符合筛选的产物' : '还没有产物')
        + '<span>在项目里生成图或运行分析后，在“数据源”里添加并扫描项目目录。</span></div>';
      return;
    }
    if (state.grouped) {
      const groups = new Map();
      for (const item of state.filtered) {
        const project = item.project || {};
        const key = project.id || 'unknown';
        if (!groups.has(key)) groups.set(key, { project, items: [] });
        groups.get(key).items.push(item);
      }
      const ordered = Array.from(groups.values()).sort((left, right) => {
        const byName = String(left.project.name || '').localeCompare(String(right.project.name || ''), 'zh-CN');
        if (byName) return byName;
        return String(left.project.id || '').localeCompare(String(right.project.id || ''));
      });
      list.innerHTML = ordered.map((group) => {
        const attention = group.items.filter((item) => ['attention', 'fail', 'missing'].includes(gateInfo(item).tone)).length;
        return '<section class="group" aria-label="' + escapeHtml(group.project.name || '未命名项目') + '">'
          + '<div class="group-head"><h2 class="group-name">' + escapeHtml(group.project.name || '未命名项目') + '</h2>'
          + '<span class="group-meta">' + group.items.length + ' 条' + (attention ? ' · ' + attention + ' 需注意' : '') + '</span></div>'
          + '<div class="group-body">' + group.items.map(cardHtml).join('') + '</div></section>';
      }).join('');
    } else {
      list.innerHTML = state.filtered.map(cardHtml).join('');
    }
    list.querySelectorAll('.card').forEach((card) => {
      card.addEventListener('click', () => selectItem(card.dataset.key));
    });
    if (state.selectedKey) {
      const selected = state.items.find((item) => item.record_key === state.selectedKey);
      if (selected) renderDetail(selected);
      else closeDetail();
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

  function closeDetail() {
    state.selectedKey = '';
    el('workspace').classList.remove('detail-open');
    const detail = el('detail');
    detail.setAttribute('aria-hidden', 'true');
    detail.innerHTML = '';
  }

  function renderDetail(item) {
    const info = gateInfo(item);
    const project = item.project || {};
    const primary = item.primary || {};
    const candidate = item.candidate || {};
    const commit = item.commit || {};
    el('workspace').classList.add('detail-open');
    const detail = el('detail');
    detail.setAttribute('aria-hidden', 'false');
    detail.innerHTML = ''
      + '<div class="detail-scroll">'
      + '<div class="detail-head"><div><span class="eyebrow">' + escapeHtml(typeLabel(item)) + '</span>'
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
      + '<div><dt>计数</dt><dd>' + escapeHtml(formatCounts(item)) + '</dd></div>'
      + '<div><dt>可视复核</dt><dd>' + escapeHtml(reviewLabel(item.visual_review)) + '</dd></div>'
      + '</dl>'
      + '<div class="gates">' + renderGates(item.gates) + '</div>'
      + '</div>'
      + '<div class="detail-actions">'
      + '<button class="button primary" data-action="open" type="button">打开</button>'
      + '<button class="button" data-action="reveal" type="button">定位</button>'
      + '<button class="button" data-action="copy" type="button">复制路径</button>'
      + '<button class="button danger" data-action="remove" type="button">从库移除</button>'
      + '</div>'
      + '<div class="detail-note">只移除索引，不删除项目里的文件。</div>';
  }

  async function copyPath() {
    const item = currentItem();
    if (!item) return;
    const value = ((item.primary || {}).path) || '';
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(value);
      } else {
        const area = document.createElement('textarea');
        area.value = value;
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        document.execCommand('copy');
        area.remove();
      }
      notify('路径已复制。', 'success');
    } catch (error) {
      notify('复制失败：' + describe(error), 'error');
    }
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
      notify(describe(error), 'error', () => openArtifact(action));
    }
  }

  async function removeArtifact() {
    const item = currentItem();
    if (!item) return;
    if (!window.confirm('从产物库移除这条索引？项目里的文件不会被删除。')) return;
    try {
      const result = await bridgeInvoke('archify.library.remove', { record_key: item.record_key });
      if (!result || !result.ok) throw new Error((result && result.error) || '移除失败');
      closeDetail();
      await load();
      notify('已从产物库移除索引。', 'success');
    } catch (error) {
      notify(describe(error), 'error', removeArtifact);
    }
  }

  function toggleGate(gate) {
    const select = el('gate-filter');
    select.value = select.value === gate ? 'any' : gate;
    applyFilters();
  }

  function clearFilters() {
    el('search').value = '';
    el('project-filter').value = '';
    el('family-filter').value = '';
    el('gate-filter').value = 'any';
    el('sort-filter').value = 'newest';
    applyFilters();
  }

  function toggleGrouping() {
    state.grouped = !state.grouped;
    const button = el('group-toggle');
    button.setAttribute('aria-pressed', state.grouped ? 'true' : 'false');
    button.textContent = state.grouped ? '按项目分组' : '平铺列表';
    renderList();
  }

  function renderSources() {
    const list = el('sources-list');
    if (!state.sources.length) {
      list.innerHTML = '<div class="sources-empty">还没有配置数据源<span>添加项目目录后，会扫描该目录下的 <code>.archify/</code>。</span></div>';
      return;
    }
    list.innerHTML = state.sources.map((root) => (
      '<div class="source-row"><span class="mono path">' + escapeHtml(root) + '</span>'
      + '<button class="button small danger" type="button" data-source="' + escapeHtml(root) + '">移除</button></div>'
    )).join('');
    list.querySelectorAll('[data-source]').forEach((button) => {
      button.addEventListener('click', () => removeSource(button.dataset.source));
    });
  }

  function openSources() {
    el('sources-panel').hidden = false;
    el('sources-backdrop').hidden = false;
    if (!el('source-input').value && state.workspaceRoot) {
      el('source-input').value = state.workspaceRoot;
    }
    renderSources();
    el('source-input').focus();
  }

  function closeSources() {
    el('sources-panel').hidden = true;
    el('sources-backdrop').hidden = true;
    el('sources-button').focus();
  }

  async function addSource() {
    const value = el('source-input').value.trim();
    if (!value) {
      el('source-input').focus();
      return;
    }
    try {
      setBusy(true);
      const added = await bridgeInvoke('archify.library.sources.update', { action: 'add', roots: [value] });
      if (!added || !added.ok) throw new Error((added && added.error) || '添加数据源失败');
      const reindexed = await bridgeInvoke('archify.library.reindex', {
        roots: [value],
        workspace_root: state.workspaceRoot || undefined,
      });
      if (!reindexed || !reindexed.ok) throw new Error((reindexed && reindexed.error) || '扫描失败');
      el('source-input').value = '';
      await load();
      notify('已添加数据源并完成扫描。', 'success');
    } catch (error) {
      notify(describe(error), 'error', addSource);
    } finally {
      setBusy(false);
    }
  }

  async function removeSource(root) {
    if (!window.confirm('移除数据源？已索引的产物记录不会自动删除。')) return;
    try {
      const result = await bridgeInvoke('archify.library.sources.update', { action: 'remove', roots: [root] });
      if (!result || !result.ok) throw new Error((result && result.error) || '移除数据源失败');
      state.sources = Array.isArray(result.roots) ? result.roots : [];
      renderSources();
      notify('已移除数据源。', 'success');
    } catch (error) {
      notify(describe(error), 'error', () => removeSource(root));
    }
  }

  async function rescanAll() {
    try {
      setBusy(true);
      const result = await bridgeInvoke('archify.library.reindex', {
        roots: state.sources,
        workspace_root: state.workspaceRoot || undefined,
      });
      if (!result || !result.ok) throw new Error((result && result.error) || '扫描失败');
      const summary = result.result || {};
      const missing = Array.isArray(summary.missing_roots) ? summary.missing_roots.length : 0;
      await load();
      notify('扫描完成：新增 ' + (summary.added || 0) + '，更新 ' + (summary.updated || 0)
        + (missing ? '，缺失目录 ' + missing : ''), 'success');
    } catch (error) {
      notify(describe(error), 'error', rescanAll);
    } finally {
      setBusy(false);
    }
  }

  async function loadContext() {
    try {
      const context = await window.__TAURI_INTERNALS__.invoke('get_plugin_view_context', {});
      state.workspaceRoot = (context && context.workspace_root) || '';
    } catch (_) {
      state.workspaceRoot = '';
    }
  }

  function bind() {
    el('refresh').addEventListener('click', load);
    el('sources-button').addEventListener('click', openSources);
    el('sources-close').addEventListener('click', closeSources);
    el('sources-backdrop').addEventListener('click', closeSources);
    el('source-add').addEventListener('click', addSource);
    el('source-input').addEventListener('keydown', (event) => {
      if (event.key === 'Enter') addSource();
    });
    el('rescan-all').addEventListener('click', rescanAll);
    el('notice-retry').addEventListener('click', () => {
      const retry = state.retry;
      if (retry) retry();
    });
    el('search').addEventListener('input', applyFilters);
    el('project-filter').addEventListener('change', applyFilters);
    el('family-filter').addEventListener('change', applyFilters);
    el('gate-filter').addEventListener('change', applyFilters);
    el('sort-filter').addEventListener('change', applyFilters);
    el('group-toggle').addEventListener('click', toggleGrouping);
    el('clear-filters').addEventListener('click', clearFilters);
    el('stat-attention').addEventListener('click', () => toggleGate('attention'));
    el('stat-missing').addEventListener('click', () => toggleGate('missing'));
    el('detail').addEventListener('click', (event) => {
      const button = event.target.closest('[data-action]');
      if (!button) return;
      const action = button.dataset.action;
      if (action === 'open') openArtifact('open');
      if (action === 'reveal') openArtifact('reveal');
      if (action === 'copy') copyPath();
      if (action === 'remove') removeArtifact();
    });
    el('list').addEventListener('keydown', (event) => {
      if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
      const cards = Array.from(el('list').querySelectorAll('.card'));
      const index = cards.indexOf(document.activeElement);
      if (index < 0) return;
      event.preventDefault();
      const next = cards[index + (event.key === 'ArrowDown' ? 1 : -1)];
      if (next) next.focus();
    });
  }

  async function init() {
    bind();
    await loadContext();
    await load();
  }

  init();
})();
