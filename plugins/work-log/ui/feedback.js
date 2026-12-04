(function () {
  'use strict';

  window.mountWorkLogFeedback = ({ invoke, escapeHTML: esc, today, editItem, openLog, refreshPlan }) => {
    const panel = document.getElementById('feedback-panel');
    const nav = [...document.querySelectorAll('[data-feedback-tab]')];
    const plan = document.getElementById('todo-plan');
    const call = (action, input = {}) => invoke('work-log.feedback.' + action, input);
    const state = { tab: 'items', data: null, projects: [], items: [], selected: new Set(), busy: false, item: '', group: '' };
    const kinds = { bug: 'Bug', requirement: '需求' };
    const statuses = { todo: '待办', in_progress: '进行中', blocked: '受阻', done: '已完成', cancelled: '已取消' };
    const action = (name, label, value = '', css = '') =>
      '<button class="btn ' + css + '" type="button" data-feedback-action="' + name + '" data-value="' + esc(value) + '">' + label + '</button>';
    const option = (value, label, current) =>
      '<option value="' + esc(value) + '"' + (value === current ? ' selected' : '') + '>' + esc(label) + '</option>';
    const projectOptions = (current, blank) => option('', blank, current) +
      state.projects.map(project => option(project.id, project.name, current)).join('');
    const groupName = source => source.label || source.conversation_id;
    const message = (data) => '<details><summary>原文与来源</summary><p class="feedback-text">' +
      esc(data.text || '原消息没有文本') + '</p><p class="meta">' +
      esc([data.organization || data.organization_id, data.account || data.account_id, data.conversation || data.conversation_id, data.sender, data.occurred_at].filter(Boolean).join(' · ')) +
      '</p><p class="meta">会话 ' + esc(data.conversation_id) + ' · 消息 ' + esc(data.message_id) + '</p>' +
      (data.original_url ? action('original', '打开钉钉原文', data.original_url) : '') +
      (data.reply_excerpt ? '<p class="meta">' + (data.reply_state === 'quoted_reply' ? '已引用回复' : '附近的回复') + ' · ' + esc(data.reply_excerpt) + '</p>' : '') + '</details>';

    async function read() {
      state.data = await call('list');
      const [projects, items] = await Promise.allSettled([
        invoke('work-log.project.list', { include_stats: false }),
        invoke('work-log.item.list', { include_done: true, limit: 500 }),
      ]);
      state.projects = projects.status === 'fulfilled' ? (projects.value.projects || []).filter(project => project.status !== 'archived') : [];
      state.items = items.status === 'fulfilled' ? items.value.items || [] : [];
    }

    function renderSources() {
      const sources = Object.values(state.data.sources || {});
      const source = state.data.sources?.[state.group] || {};
      return '<h2>待办来源</h2><form data-feedback-form="source" class="feedback-form">' +
        '<label class="field"><span>反馈群 ID</span><input name="conversation_id" required maxlength="512" value="' + esc(source.conversation_id || '') + '"></label>' +
        '<label class="field"><span>名称</span><input name="label" maxlength="160" value="' + esc(source.label || '') + '"></label>' +
        '<label class="field"><span>绑定项目</span><select name="project_id">' + projectOptions(source.project_id || '', '未绑定') + '</select></label>' +
        '<button class="btn primary" type="submit">保存反馈群</button></form>' +
        (sources.length ? '<ul class="feedback-list">' + sources.map(group =>
          '<li><div><strong>' + esc(groupName(group)) + '</strong><p class="meta">' +
          esc(state.projects.find(project => project.id === group.project_id)?.name || '未绑定') +
          (group.account_id ? ' · ' + esc(group.organization_id) + ' / ' + esc(group.account_id) : '') +
          '</p></div>' + action('source', '编辑', group.conversation_id) + '</li>').join('') + '</ul>' : '');
    }

    function renderPending() {
      const sources = Object.values(state.data.sources || {});
      const candidates = (state.data.feedback || []).filter(row => !row.work_item_id);
      const selected = candidates.filter(row => state.selected.has(row.id));
      const first = selected[0];
      const selectedProjects = new Set(selected.map(row => state.data.sources?.[row.conversation_id]?.project_id || ''));
      const projectId = selectedProjects.size === 1 ? [...selectedProjects][0] : '';
      return '<h2>待确认</h2>' + (sources.length
        ? '<form data-feedback-form="collect" class="feedback-form"><label class="field"><span>反馈群</span><select name="conversation_id">' +
          sources.map(group => option(group.conversation_id, groupName(group), state.group)).join('') +
          '</select></label><label class="field"><span>回溯天数</span><input name="days" type="number" min="1" max="30" value="7" required></label>' +
          '<button class="btn" type="submit">采集 @我的反馈</button></form>'
        : '<p class="meta">还没有反馈群。</p>' + action('configure', '设置待办来源')) +
        (candidates.length ? '<ul class="feedback-list">' + candidates.map(row =>
          '<li><div><label class="feedback-choice"><input type="checkbox" data-feedback-id="' + esc(row.id) + '"' +
          (state.selected.has(row.id) ? ' checked' : '') + '><strong>' + esc(row.title) + '</strong></label>' +
          '<p class="meta">' + kinds[row.kind] + (row.missing?.length ? ' · 待补 ' + esc(row.missing.join('、')) : '') + '</p>' + message(row) +
          '</div></li>').join('') + '</ul>' : '<p class="meta">当前没有待确认的反馈。</p>') +
        (first ? '<form data-feedback-form="confirm" class="feedback-form feedback-review"><h3>确认 ' + selected.length + ' 条反馈</h3>' +
          '<label class="field"><span>关联工作项</span><select name="work_item_id">' + option('', '新建工作项', '') +
          state.items.map(item => option(item.id, (item.project ? item.project + ' · ' : '') + item.title, '')).join('') +
          '</select></label><div class="feedback-form" data-new-work-item>' +
          '<label class="field"><span>标题</span><input name="title" value="' + esc(first.title) + '"></label>' +
          '<label class="field"><span>项目</span><select name="project_id">' + projectOptions(projectId, '选择项目') + '</select></label>' +
          '<label class="field"><span>类型</span><select name="kind">' + Object.keys(kinds).map(kind => option(kind, kinds[kind], first.kind)).join('') + '</select></label>' +
          '<label class="field"><span>待补</span><input name="missing" value="' + esc([...new Set(selected.flatMap(row => row.missing || []))].join('、')) + '"></label>' +
          '<label class="field feedback-wide"><span>整理后的说明</span><textarea name="notes" rows="2"></textarea></label></div>' +
          '<button class="btn primary" type="submit">确认所选反馈</button></form>' : '');
    }

    function renderItem(item) {
      const refs = (state.data.feedback || []).filter(row => row.work_item_id === item.id);
      const handoffs = item.feedback_handoffs || {};
      const title = '<strong>' + esc(item.title) + '</strong><p class="meta">' +
        esc([item.project, kinds[item.feedback_kind], statuses[item.status], item.scheduled_for, refs.length + ' 条反馈'].filter(Boolean).join(' · ')) + '</p>';
      if (state.item !== item.id) return '<li><div>' + title + '</div>' + action('item', '查看工作项', item.id) + '</li>';
      return '<li class="feedback-expanded" id="feedback-work-item" tabindex="-1"><div>' + title +
        (item.notes ? '<p class="feedback-text">' + esc(item.notes) + '</p>' : '') +
        (item.feedback_missing?.length ? '<p class="meta">待补 ' + esc(item.feedback_missing.join('、')) + '</p>' : '') +
        '<div class="feedback-actions">' + action('edit', '编辑工作项', item.id) +
        action('conversation', handoffs.conversation ? '打开项目对话 / 结果' : '在项目对话中处理', item.id, 'primary') +
        action('mission', handoffs.mission ? '打开 Mission / 结果' : '创建 Mission 草稿', item.id) + '</div>' +
        '<div data-feedback-handoff></div><div class="feedback-originals">' + refs.map(message).join('') + '</div>' +
        '<details class="feedback-log"><summary>记录实际进度</summary><form data-feedback-form="log" class="feedback-form">' +
        '<input type="hidden" name="work_item_id" value="' + esc(item.id) + '"><label class="field"><span>日期</span><input name="date" type="date" value="' + today() + '" required></label>' +
        '<label class="field"><span>阶段</span><select name="stage"><option>复现</option><option>修复</option><option>验证</option><option>交付</option></select></label>' +
        '<label class="field feedback-wide"><span>实际证据</span><textarea name="evidence" required rows="3"></textarea></label>' +
        '<button class="btn" type="submit">保存并查看工作日志</button></form></details></div></li>';
    }

    function render() {
      nav.forEach(button => {
        const active = button.dataset.feedbackTab === state.tab;
        button.classList.toggle('active', active);
        button.setAttribute('aria-pressed', String(active));
      });
      plan.hidden = state.tab !== 'items';
      if (!state.data) {
        panel.innerHTML = '<p class="meta">正在读取反馈工作项…</p><p class="feedback-status" role="status"></p>';
        return;
      }
      const items = state.data.items || [];
      const body = state.tab === 'sources' ? renderSources() : state.tab === 'pending' ? renderPending() : items.length
        ? '<h2>反馈工作项</h2><ul class="feedback-list">' + items.map(renderItem).join('') + '</ul>' : '';
      panel.innerHTML = '<p class="feedback-status" role="status"></p>' + body;
      syncBusy();
    }

    function syncBusy() {
      panel.setAttribute('aria-busy', String(state.busy));
      panel.querySelectorAll('button, input, select, textarea').forEach(control => {
        control.disabled = state.busy;
      });
    }

    function status(text, error = false) {
      const node = panel.querySelector('.feedback-status');
      if (node) {
        node.textContent = text;
        node.classList.toggle('feedback-error', error);
      }
    }

    async function run(operation, progress = '') {
      if (state.busy) return;
      state.busy = true;
      syncBusy();
      status(progress);
      try { await operation(); }
      catch (error) { status(String(error?.message || error), true); }
      finally {
        state.busy = false;
        syncBusy();
      }
    }

    async function load(tab = state.tab, id, refresh = true) {
      state.tab = tab;
      if (id) state.item = id;
      render();
      if (state.data && !refresh) return;
      await run(async () => {
        await read();
        render();
        if (id) {
          const current = document.getElementById('feedback-work-item');
          if (current) { current.focus(); current.scrollIntoView({ block: 'nearest' }); }
          else status('关联的工作项已不存在。', true);
        }
      });
    }

    async function handoff(item, route, values = {}) {
      const request = { work_item_id: item.id, route, ...values };
      const data = await call('handoff', request);
      if (data.handoff) {
        const result = await invoke('host.personal-workbench.handoff.v1', data.handoff);
        await read();
        render();
        status(result.mission_id ? '已打开关联的 Mission。' : result.session_id ? '已打开关联的项目对话。' : '请在 Agent 主对话中审阅草稿。');
        return;
      }
      const container = panel.querySelector('[data-feedback-handoff]');
      if (!container) return;
      container.innerHTML = '<form class="feedback-form" data-feedback-form="handoff"><input type="hidden" name="work_item_id" value="' +
        esc(item.id) + '"><input type="hidden" name="route" value="' + esc(route) + '">' +
        '<label class="field"><span>项目</span><select name="project_id">' +
        projectOptions(values.project_id || item.project_id, '选择项目') + '</select></label>' +
        '<label class="field"><span>登记目录</span><select name="workspace_id" required>' + option('', '选择目录', data.suggested || '') +
        (data.workspaces || []).map(workspace => option(workspace.id, workspace.path, data.suggested)).join('') + '</select></label>' +
        (route === 'mission' ? '<label class="field"><span>权限意图</span><select name="permission" required><option value="">选择权限</option><option value="workspace_write">工作区开发</option><option value="full_access">完全访问</option></select></label>' : '') +
        '<button class="btn primary" type="submit">' + (route === 'mission' ? '创建待指派草稿' : '打开待发送草稿') + '</button></form>';
      container.querySelector('select').focus();
    }

    nav.forEach(button => button.addEventListener('click', () => void load(button.dataset.feedbackTab, undefined, false)));
    panel.addEventListener('change', event => {
      const input = event.target;
      if (input.dataset.feedbackId) {
        if (input.checked) state.selected.add(input.dataset.feedbackId);
        else state.selected.delete(input.dataset.feedbackId);
        render();
        const id = input.dataset.feedbackId;
        [...panel.querySelectorAll('[data-feedback-id]')].find(node => node.dataset.feedbackId === id)?.focus();
      } else if (input.name === 'work_item_id') {
        const fields = panel.querySelector('[data-new-work-item]');
        if (fields) fields.hidden = Boolean(input.value);
      } else if (input.name === 'project_id' && input.form?.dataset.feedbackForm === 'handoff') {
        const form = Object.fromEntries(new FormData(input.form));
        const item = state.data.items.find(row => row.id === form.work_item_id);
        if (item && input.value) {
          input.form.querySelector('[name="workspace_id"]').replaceChildren(new Option('读取目录…', ''));
          void run(() => handoff(item, form.route, { project_id: input.value }));
        }
      }
    });
    panel.addEventListener('click', event => {
      const button = event.target.closest('[data-feedback-action]');
      if (!button) return;
      const { feedbackAction: name, value } = button.dataset;
      if (name === 'configure') return void load('sources', undefined, false);
      if (name === 'source') { state.group = value; return render(); }
      if (name === 'item') {
        state.item = value;
        render();
        document.getElementById('feedback-work-item')?.focus();
        return;
      }
      const item = state.data.items.find(row => row.id === value);
      if (name === 'edit' && item) return editItem(item);
      if (name === 'original' && /^https:\/\//i.test(value)) {
        return void run(() => invoke('work-log.link.open', { url: value }));
      }
      if (item && ['conversation', 'mission'].includes(name)) return void run(() => handoff(item, name));
    });
    panel.addEventListener('submit', event => {
      event.preventDefault();
      const form = event.target;
      const fields = Object.fromEntries(new FormData(form));
      switch (form.dataset.feedbackForm) {
        case 'source':
          void run(async () => {
            const result = await call('source.save', { source: fields });
            state.group = result.conversation_id;
            await read(); render();
            status('反馈群已保存。');
          });
          break;
        case 'collect':
          void run(async () => {
            const result = await call('collect', { conversation_id: fields.conversation_id, days: Number(fields.days) });
            state.group = fields.conversation_id;
            await read(); render();
            status('新增 ' + result.added + ' 条反馈。' + (result.warnings || []).join(' '));
          }, '正在按群分页采集…');
          break;
        case 'confirm':
          void run(async () => {
            const item = await call('confirm', { ...fields, feedback_ids: [...state.selected], missing: fields.missing.split(/[、,，]/).map(value => value.trim()).filter(Boolean) });
            state.selected.clear();
            state.tab = 'items';
            state.item = item.id;
            await read(); render(); refreshPlan();
            document.getElementById('feedback-work-item')?.focus();
            status('反馈已关联至工作项。');
          });
          break;
        case 'handoff': {
          const item = state.data.items.find(row => row.id === fields.work_item_id);
          if (item) void run(() => handoff(item, fields.route, fields));
          break;
        }
        case 'log':
          void run(async () => {
            await call('log', fields);
            await openLog(fields.date);
          });
          break;
      }
    });
    return { load };
  };
})();
