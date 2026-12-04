(function () {
  'use strict';

  window.mountWorkLogFeedback = ({ invoke, escapeHTML: esc, today, editItem, scheduleItem, openLog, refreshPlan }) => {
    const panel = document.getElementById('feedback-panel');
    const nav = [...document.querySelectorAll('[data-feedback-tab]')];
    const plan = document.getElementById('todo-plan');
    const list = document.getElementById('todo-list');
    const schedule = document.getElementById('todo-schedule');
    const call = (action, input = {}) => invoke('work-log.feedback.' + action, input);
    const state = { tab: 'items', data: null, projects: [], items: [], selected: new Set(), busy: false, pendingNavigation: null, item: '', detailOpen: false, group: '', question: '', mission: null };
    const kinds = { bug: 'Bug', requirement: '需求' };
    const statuses = { todo: '待办', in_progress: '进行中', blocked: '受阻', done: '已完成', cancelled: '已取消' };
    const missionStatuses = {
      draft: '草稿', awaiting_assignment: '待指派', planned: '已规划', awaiting_confirmation: '待确认计划',
      active: '执行中', waiting: '等待处理', completed: '已通过验收', failed: '执行失败', canceled: '已取消',
    };
    const workItem = id => state.items.find(item => item.id === id) || state.data?.items.find(item => item.id === id);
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
        invoke('work-log.item.list', { include_done: true }),
      ]);
      state.projects = projects.status === 'fulfilled' ? (projects.value.projects || []).filter(project => project.status !== 'archived') : [];
      state.items = items.status === 'fulfilled' ? items.value.items || [] : [];
    }

    function renderSources() {
      const sources = Object.values(state.data.sources || {});
      const source = state.data.sources?.[state.group] || {};
      const articles = state.data.articles?.[state.group] || [];
      return '<h2>待办来源</h2><form data-feedback-form="source" class="feedback-form">' +
        '<label class="field"><span>反馈群 ID</span><input name="conversation_id" required maxlength="512" value="' + esc(source.conversation_id || '') + '"></label>' +
        '<label class="field"><span>名称</span><input name="label" maxlength="160" value="' + esc(source.label || '') + '"></label>' +
        '<label class="field"><span>处理方式</span><select name="mode">' + option('project', '项目待办', source.mode || 'project') +
        option('support', '产品答疑', source.mode) + '</select></label>' +
        '<label class="field"><span>绑定项目</span><select name="project_id">' + projectOptions(source.project_id || '', '未绑定') + '</select></label>' +
        '<button class="btn primary" type="submit">保存反馈群</button></form>' +
        (sources.length ? '<ul class="feedback-list">' + sources.map(group =>
          '<li><div><strong>' + esc(groupName(group)) + '</strong><p class="meta">' +
          (group.mode === 'support' ? '产品答疑' : '项目待办') + ' · ' + esc(state.projects.find(project => project.id === group.project_id)?.name || '未绑定项目') +
          (group.account_id ? ' · ' + esc(group.organization_id) + ' / ' + esc(group.account_id) : '') +
          '</p></div>' + action('source', '编辑', group.conversation_id) + '</li>').join('') + '</ul>' : '') +
        (source.mode === 'support' ? '<section class="support-knowledge"><h3>' + esc(groupName(source)) + ' · 公开答疑资料</h3>' +
          '<form class="feedback-form" data-feedback-form="knowledge"><input type="hidden" name="conversation_id" value="' + esc(state.group) + '">' +
          '<label class="field"><span>资料标题</span><input name="title" maxlength="120" required></label>' +
          '<label class="field"><span>适用版本</span><input name="version" maxlength="48" placeholder="通用资料可留空"></label>' +
          '<label class="field"><span>公开链接</span><input name="url" type="url" maxlength="400" required></label>' +
          '<label class="field feedback-wide"><span>公开资料摘录</span><textarea name="text" rows="3" maxlength="3000" required></textarea></label>' +
          '<button class="btn" type="submit">保存资料</button></form>' +
          '<ul class="feedback-list">' + articles.map(a => '<li><span>' + esc(a.title + (a.version ? ' · ' + a.version : '')) +
          '</span>' + action('original', '打开资料', a.url) + '</li>').join('') + '</ul></section>' : '');
    }

    function renderCollect(sources) {
      return sources.length ? '<form data-feedback-form="collect" class="feedback-form"><label class="field"><span>反馈群</span><select name="conversation_id">' +
        sources.map(group => option(group.conversation_id, groupName(group), state.group)).join('') +
        '</select></label><label class="field"><span>回溯天数</span><input name="days" type="number" min="1" max="30" value="7" required></label>' +
        '<button class="btn" type="submit">采集 @我的反馈</button></form>' : action('configure', '设置待办来源');
    }

    function renderPending() {
      const sources = Object.values(state.data.sources || {}).filter(group => group.mode !== 'support');
      const candidates = (state.data.feedback || []).filter(row => !row.work_item_id && (row.mode !== 'support' || row.kind === 'bug' || row.reply?.promoted));
      const selected = candidates.filter(row => state.selected.has(row.id));
      const first = selected[0];
      const selectedProjects = new Set(selected.map(row => state.data.sources?.[row.conversation_id]?.project_id || ''));
      const projectId = selectedProjects.size === 1 ? [...selectedProjects][0] : '';
      return '<h2>待确认</h2>' + renderCollect(sources) +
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

    function renderReplies() {
      const sources = Object.values(state.data.sources || {}).filter(group => group.mode === 'support');
      const rows = (state.data.feedback || []).filter(row => row.mode === 'support');
      const current = rows.find(row => row.id === state.question) || rows[0];
      const replyStatus = row => ({ sent: '已发送', unknown: '待核对发送结果', draft: '草稿' })[row.reply?.state] ||
        (row.reply_state === 'quoted_reply' ? '钉钉已回复' : '待回复');
      return '<h2>待回复</h2>' + renderCollect(sources) + (!current ? '<p class="meta">暂无产品答疑消息。</p>' :
        '<div class="support-layout"><ul class="support-questions" aria-label="产品答疑消息">' + rows.map(row =>
          '<li><button type="button" class="support-question" data-feedback-action="question" data-value="' + esc(row.id) +
          '" aria-pressed="' + String(row === current) + '"><strong>' + esc(row.title) + '</strong><small>' +
          esc(groupName(state.data.sources[row.conversation_id]) + ' · ' + replyStatus(row)) + '</small></button></li>').join('') +
        '</ul><section class="support-editor" aria-label="引用回复"><header><h3>' + esc(current.title) + '</h3><span class="meta">' + replyStatus(current) +
        '</span></header>' + message(current) +
        (!['sent', 'unknown'].includes(current.reply?.state) && current.reply_state !== 'quoted_reply' ?
          '<form data-feedback-form="reply"><input type="hidden" name="feedback_id" value="' + esc(current.id) + '">' +
          '<label class="field"><span>回复草稿</span><textarea name="text" rows="6" maxlength="1500">' + esc(current.reply?.text || '') + '</textarea></label>' +
          '<div class="feedback-actions">' + action('generate', '生成 AI 草稿', current.id, 'primary') +
          '<button class="btn" type="submit">保存草稿</button>' +
          (!current.work_item_id && !current.reply?.promoted ? action('promote', '转待确认', current.id) : '') +
          '</div></form>' +
          (current.reply?.state === 'draft' && current.sender_id ? '<form class="support-send" data-feedback-form="send"><input type="hidden" name="feedback_id" value="' +
            esc(current.id) + '"><label><input type="checkbox" name="confirmed" required> 确认以当前钉钉账号回复原群</label>' +
            '<button class="btn" type="submit">发送已保存的引用回复</button></form>' : '') :
          '<p class="feedback-text">' + esc(current.reply?.text || current.reply_excerpt || '') + '</p>') +
        (current.reply?.references?.length ? '<ul class="feedback-list">' + current.reply.references.map(a =>
          '<li><span>' + esc(a.title + (a.version ? ' · ' + a.version : '')) + '</span>' + action('original', '查看依据', a.url) + '</li>').join('') + '</ul>' : '') +
        '</section></div>');
    }

    function renderItem(item) {
      const refs = (state.data.feedback || []).filter(row => row.work_item_id === item.id);
      const handoffs = item.feedback_handoffs || {};
      const meta = [item.project, kinds[item.feedback_kind], statuses[item.status], item.due_date && '截止 ' + item.due_date].filter(Boolean);
      const mission = state.mission?.itemId === item.id ? state.mission : null;
      const linked = Boolean(mission?.mission_id);
      const result = linked
        ? '<div class="todo-mission-status"><strong>Mission</strong> · ' +
          esc(missionStatuses[mission.status] || mission.status) + '</div>'
        : (mission?.unavailable ? '<p class="meta">暂时读不到 Mission 状态</p>' : '');
      const deliveries = mission?.verified_deliveries ?? [];
      return '<article id="feedback-work-item" class="todo-detail" aria-labelledby="todo-detail-title">' +
        '<header class="todo-detail-head">' + action('back', '返回工作项', '', 'todo-back') +
        '<h2 id="todo-detail-title" tabindex="-1" title="' + esc(item.title) + '">' + esc(item.title) +
        '</h2><p class="meta">' + esc(meta.join(' · ')) + '</p>' +
        result + '<div class="todo-detail-actions">' +
        action(linked ? 'mission-open' : 'mission', linked ? (mission.status === 'completed' ? '查看正式结果' : '打开 Mission') :
          handoffs.mission ? '打开或重试 Mission' : '创建 Mission 草稿', item.id, 'primary') +
        action('conversation', handoffs.conversation ? '打开项目对话' : '在项目对话中处理', item.id) +
        action('edit', '编辑', item.id, 'subtle') +
        (['done', 'cancelled'].includes(item.status) ? '' : action('schedule-item', '排入时间块', item.id, 'subtle')) +
        (linked || mission?.unavailable ? action('mission-refresh', '刷新 Mission 状态', item.id, 'subtle') : '') +
        '</div></header><div class="todo-scroll todo-detail-body">' +
        '<div data-feedback-handoff></div>' +
        (deliveries.length ? '<section class="todo-result"><h3>验收结果</h3><ul>' + deliveries.map(delivery =>
          '<li><span>' + esc(delivery.title) + '</span><span class="meta">' + esc(delivery.evidence_count) +
          ' 条证据</span></li>').join('') + '</ul></section>' : '') +
        (item.notes ? '<section><h3>备注</h3><p class="feedback-text">' + esc(item.notes) + '</p></section>' : '') +
        (item.feedback_missing?.length ? '<p class="meta">待补 ' + esc(item.feedback_missing.join('、')) + '</p>' : '') +
        (refs.length ? '<section class="feedback-originals"><h3>钉钉反馈</h3>' + refs.map(message).join('') + '</section>' : '') +
        '<details class="feedback-log"><summary>记录实际进度</summary><form data-feedback-form="log" class="feedback-form">' +
        '<input type="hidden" name="work_item_id" value="' + esc(item.id) + '"><label class="field"><span>日期</span><input name="date" type="date" value="' + today() + '" required></label>' +
        '<label class="field"><span>阶段</span><select name="stage"><option>复现</option><option>修复</option><option>验证</option><option>交付</option></select></label>' +
        '<label class="field feedback-wide"><span>实际证据</span><textarea name="evidence" required rows="3"></textarea></label>' +
        '<button class="btn" type="submit">保存并查看工作日志</button></form></details></div></article>';
    }

    function render() {
      nav.forEach(button => {
        const active = button.dataset.feedbackTab === state.tab;
        button.classList.toggle('active', active);
        button.setAttribute('aria-pressed', String(active));
      });
      const workItems = state.tab === 'items';
      plan.dataset.section = state.tab;
      plan.classList.toggle('todo-detail-open', workItems && state.detailOpen);
      list.hidden = !workItems;
      schedule.hidden = state.tab !== 'schedule';
      panel.hidden = !schedule.hidden;
      panel.setAttribute('aria-label', workItems ? '工作项详情' : nav.find(button => button.dataset.feedbackTab === state.tab)?.textContent || '钉钉反馈');
      list.querySelectorAll('[data-plan-item-details]').forEach(row => {
        row.setAttribute('aria-current', String(row.dataset.planItemDetails === state.item));
      });
      const statusLine = '<p class="feedback-status" role="status"></p>';
      if (!state.data) {
        panel.innerHTML = statusLine + '<p class="todo-empty">正在读取…</p>';
        return;
      }
      const selectedItem = workItem(state.item);
      if (workItems) {
        panel.innerHTML = statusLine + (selectedItem ? renderItem(selectedItem) :
          '<p class="todo-empty">' + (state.items.length ? '选择一个工作项查看详情' : '新增工作项后在这里处理') + '</p>');
      } else {
        const body = state.tab === 'sources' ? renderSources() : state.tab === 'replies' ? renderReplies() : state.tab === 'pending' ? renderPending() : '';
        panel.innerHTML = statusLine + '<div class="todo-scroll todo-feedback-body">' + body + '</div>';
      }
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
        const next = state.pendingNavigation;
        state.pendingNavigation = null;
        if (next) void load(next.tab, next.id, next.refresh);
      }
    }

    async function load(tab = state.tab, id, refresh = true) {
      if (state.busy) {
        // A selection can arrive while the panel is reading or posting. Keep
        // the latest navigation so a click on the list cannot be lost.
        state.pendingNavigation = { tab, id, refresh };
        return;
      }
      state.tab = tab;
      if (id) {
        state.item = id;
        state.detailOpen = true;
      }
      render();
      if (state.data && !refresh) return;
      await run(async () => {
        await read();
        if (state.tab === 'items') {
          if (!state.item) state.item = state.items.find(item => !['done', 'cancelled'].includes(item.status))?.id || '';
          if (state.item) await readMission(state.item);
        }
        render();
        if (id && !workItem(id)) status('关联的工作项已不存在。', true);
      });
      if (id && !state.busy && state.tab === 'items' && state.item === id) {
        document.getElementById('todo-detail-title')?.focus({ preventScroll: true });
      }
    }

    async function readMission(id) {
      try {
        const result = await invoke('host.work-item.handoff.v1', { operation: 'read_mission', work_item_id: id });
        state.mission = { itemId: id, ...result };
      } catch {
        state.mission = { itemId: id, unavailable: true };
      }
    }

    async function handoff(item, route, values = {}) {
      const request = { work_item_id: item.id, route, ...values };
      const data = await call('handoff', request);
      if (data.handoff) {
        const result = await invoke('host.work-item.handoff.v1', data.handoff);
        await read();
        if (route === 'mission') await readMission(item.id);
        render();
        status(result.mission_id ? '已打开关联的 Mission。' : result.session_id ? '已打开关联的项目对话。' : '请在 Agent 主对话中审阅草稿。');
        return;
      }
      const container = panel.querySelector('[data-feedback-handoff]');
      if (!container) return;
      container.innerHTML = '<form class="feedback-form" data-feedback-form="handoff"><input type="hidden" name="work_item_id" value="' +
        esc(item.id) + '"><input type="hidden" name="route" value="' + esc(route) + '">' +
        '<label class="field"><span>项目</span><select name="project_id" required>' +
        projectOptions(values.project_id || item.project_id, '选择项目') + '</select></label>' +
        '<label class="field"><span>登记目录</span><select name="workspace_id" required>' + option('', '选择目录', data.suggested || '') +
        (data.workspaces || []).map(workspace => option(workspace.id, workspace.path, data.suggested)).join('') + '</select></label>' +
        (route === 'mission' ? '<label class="field"><span>权限意图</span><select name="permission" required><option value="">选择权限</option><option value="workspace_write">工作区开发</option><option value="full_access">完全访问</option></select></label>' : '') +
        '<button class="btn primary" type="submit">' + (route === 'mission' ? '创建待指派草稿' : '打开待发送草稿') + '</button></form>';
      container.querySelector('select').focus();
    }

    nav.forEach(button => button.addEventListener('click', () => {
      const tab = button.dataset.feedbackTab;
      if (tab === 'items') state.detailOpen = false;
      void load(tab, undefined, tab === 'items');
    }));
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
        const item = workItem(form.work_item_id);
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
      if (name === 'back') {
        state.detailOpen = false;
        render();
        list.querySelector('[aria-current="true"]')?.focus();
        return;
      }
      if (name === 'configure') return void load('sources', undefined, false);
      if (name === 'source') { state.group = value; return render(); }
      if (name === 'question') { state.question = value; return render(); }
      if (name === 'generate') return void run(async () => {
        await call('reply.generate', { feedback_id: value });
        state.question = value;
        await read(); render();
        status('AI 草稿已生成，请审阅。');
      }, '正在依据公开资料拟稿…');
      if (name === 'promote') return void run(async () => {
        await call('reply.promote', { feedback_id: value });
        await read();
        state.tab = 'pending'; state.selected.add(value); render();
        status('消息已加入待确认。');
      });
      if (name === 'mission-refresh') return void run(async () => { await readMission(value); render(); });
      if (name === 'mission-open') return void run(async () => {
        const result = await invoke('host.work-item.handoff.v1', { operation: 'open_mission', work_item_id: value });
        if (!result.mission_id) throw new Error('关联的 Mission 已不可用。');
        state.mission = { itemId: value, ...result };
        render();
      });
      const item = workItem(value);
      if (name === 'edit' && item) return editItem(item);
      if (name === 'schedule-item' && item) return scheduleItem(item);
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
        case 'knowledge':
          void run(async () => {
            const { conversation_id, ...article } = fields;
            await call('knowledge.save', { conversation_id, article });
            await read(); render();
            status('答疑资料已保存。');
          });
          break;
        case 'reply':
          void run(async () => {
            await call('reply.save', fields);
            await read(); render();
            status('回复草稿已保存。');
          });
          break;
        case 'send': {
          const current = state.data.feedback.find(row => row.id === fields.feedback_id);
          const editor = panel.querySelector('[data-feedback-form="reply"] textarea');
          if (!fields.confirmed || editor?.value.trim() !== current?.reply?.text) {
            status('请先保存当前回复，再确认发送。', true);
            break;
          }
          void run(async () => {
            const text = current.reply.text;
            const reply = {
              organization_id: current.organization_id, account_id: current.account_id,
              conversation_id: current.conversation_id, message_id: current.message_id,
              sender_id: current.sender_id, text,
            };
            try { await call('reply.send', { feedback_id: fields.feedback_id, text, confirmed: true, reply }); }
            finally { await read(); render(); }
            status('钉钉引用回复已发送。');
          }, '正在发送引用回复…');
          break;
        }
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
            state.detailOpen = true;
            await read(); render(); refreshPlan();
            document.getElementById('todo-detail-title')?.focus();
            status('反馈已关联至工作项。');
          });
          break;
        case 'handoff': {
          const item = workItem(fields.work_item_id);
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
    return { load, selectedItem: () => state.item };
  };
})();
