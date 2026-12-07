(function () {
  'use strict';

  const needsReview = row => !row.work_item_id && (row.mode !== 'support' || row.kind === 'bug' || row.reply?.promoted);
  const needsReply = row => row.mode === 'support' && row.reply_state !== 'quoted_reply' &&
    !['sent', 'no_reply'].includes(row.reply?.state);
  window.workLogInboxNeedsReview = needsReview;
  window.workLogInboxNeedsReply = needsReply;

  window.mountWorkLogFeedback = ({
    invoke, escapeHTML: esc, today, editItem, scheduleItem, openLog,
    refreshPlan, itemSearch, revealWorkItem, readItems, cachedItems, showSchedule,
  }) => {
    const panel = document.getElementById('feedback-panel');
    const nav = [...document.querySelectorAll('[data-feedback-tab]')];
    const plan = document.getElementById('todo-plan');
    const list = document.getElementById('todo-list');
    const schedule = document.getElementById('todo-schedule');
    const call = (action, input = {}) => invoke('work-log.feedback.' + action, input);
    const state = { tab: 'items', data: null, projects: null, selected: new Set(), busy: false, pendingNavigation: null, item: '', detailOpen: false, group: '', editSource: false, question: '', mission: null, proposal: null, logs: null, inboxQuery: '' };
    let navigation = 0;
    let detailTimer;
    let draftForm;
    let feedbackRead;
    let projectRead;
    const items = () => cachedItems() || state.data?.items || [];
    const editing = () => draftForm?.isConnected && !draftForm.closest('[hidden]');
    const inboxTabs = ['pending', 'replies', 'live'];
    const settingsTabs = ['sources', 'settings-live'];
    const picker = window.buildWorkLogDingTalkPicker({ invoke, esc });
    const live = window.buildWorkLogLiveInbox({ invoke, esc, picker, action: (...args) => action(...args),
      projects: () => state.projects || [], sourceName: id => state.data?.sources?.[id]?.label,
      sourceFor: id => state.data?.sources?.[id],
      feedbackFor: requestId => state.data?.feedback?.find(row => row.stream_origin?.request_id === requestId),
      storedMessages: () => state.data?.feedback || [], message,
      messageRow: (...args) => messageRow(...args), messageTime: value => messageTime(value) });
    const kinds = { follow_up: '项目跟进', bug: 'Bug', requirement: '需求' };
    const statuses = { todo: '待办', in_progress: '进行中', waiting: '等待他人', blocked: '受阻', done: '已完成', cancelled: '已取消' };
    const missionStatuses = {
      draft: '草稿', awaiting_assignment: '待指派', planned: '已规划', awaiting_confirmation: '待确认计划',
      active: '执行中', waiting: '等待处理', completed: '已通过验收', failed: '执行失败', canceled: '已取消',
    };
    const workItem = id => items().find(item => item.id === id);
    const action = (name, label, value = '', css = '') =>
      '<button class="btn ' + css + '" type="button" data-feedback-action="' + name + '" data-value="' + esc(value) + '">' + label + '</button>';
    const option = (value, label, current) =>
      '<option value="' + esc(value) + '"' + (value === current ? ' selected' : '') + '>' + esc(label) + '</option>';
    function projectOptions(current, blank) {
      const projects = state.projects || [];
      return option('', blank, current) +
        (current && !projects.some(project => project.id === current) ? option(current, '已绑定项目', current) : '') +
        projects.map(project => option(project.id, project.name, current)).join('');
    }
    function workspaceOptions(project, current = '') {
      const paths = (state.projects?.find(entry => entry.id === project)?.paths || []).filter(path => path.workspace_id);
      return option('', '交接时选择目录', current) +
        (current && !paths.some(path => path.workspace_id === current) ? option(current, '已绑定目录', current) : '') +
        paths.map(path => option(path.workspace_id, path.path, current)).join('');
    }
    const groupName = source => source?.label || source?.conversation || (source?.private_material ? '私聊' : '钉钉群聊');
    const streamActionLabels = {
      product_answer: '产品答疑拟稿', small_talk: '闲聊拟稿', follow_up: '项目跟进', feedback: '反馈收集',
    };
    const groupActions = source => source.actions || {
      product_answer: source.mode === 'support', small_talk: false, follow_up: source.mode !== 'support', feedback: true,
    };
    const productScope = source => [source?.product, source?.product_version].filter(Boolean).join(' · ');
    const matchesInbox = (...values) => {
      const query = state.inboxQuery.trim().toLowerCase();
      return !query || values.some(value => String(value || '').toLowerCase().includes(query));
    };
    const messageTime = value => {
      const date = new Date(value);
      if (!value || !Number.isFinite(date.getTime())) return '';
      return new Intl.DateTimeFormat('zh-CN', {month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false}).format(date);
    };
    const conversation = row => row.private_material ? '私聊' :
      row.conversation || state.data?.sources?.[row.conversation_id]?.label || '钉钉群聊';
    const messageRow = (title, source, time, preview, states = []) =>
      '<span class="message-row-top"><strong>' + esc(title) + '</strong>' + (time ? '<small>' + esc(time) + '</small>' : '') +
      '</span><span class="message-row-meta">' + esc(source) + '</span>' +
      (preview && preview !== title ? '<span class="message-row-preview">' + esc(preview) + '</span>' : '') +
      (states.length ? '<span class="message-row-states">' + states.map(label => '<span>' + esc(label) + '</span>').join('') + '</span>' : '');
    function message(data, open = false, inRecords = false) {
      const title = data.private_material ? (data.stream_origin?.organized ? '私聊来源' : '私聊摘录') : '原始消息';
      const meta = [conversation(data), data.sender, messageTime(data.occurred_at)].filter(Boolean).join(' · ');
      const identifiers = data.private_material ? [] : [['会话 ID', data.conversation_id], ['消息 ID', data.message_id]];
      return '<details class="message-card"' + (open ? ' open' : '') + '><summary><strong>' + title +
        '</strong><span>' + esc(meta) + '</span></summary><div class="message-card-body"><p class="feedback-text">' +
        esc(data.text || (data.private_material ? '原文可在个人收件箱查看。' : '这条消息没有文本。')) + '</p>' +
        (data.reply_excerpt ? '<div class="message-quote"><strong>' + (data.reply_state === 'quoted_reply' ? '钉钉回复' : '附近的回复') +
          '</strong><p class="feedback-text">' + esc(data.reply_excerpt) + '</p></div>' : '') +
        '<div class="message-card-actions">' + (data.original_url ? action('original', '打开钉钉原文', data.original_url) : '') +
        (!inRecords && data.stream_origin ? action('stream-source', '在消息记录中查看', data.id) : '') + '</div>' +
        (identifiers.some(([, value]) => value) ? '<details class="message-identifiers"><summary>来源标识</summary><dl>' +
          identifiers.filter(([, value]) => value).map(([label, value]) => '<dt>' + label + '</dt><dd>' + esc(value) + '</dd>').join('') +
          '</dl></details>' : '') + '</div></details>';
    }

    function readFeedback(refresh = false, afterWrite = false) {
      if (afterWrite) feedbackRead = null;
      if (feedbackRead) return feedbackRead;
      if (!refresh && state.data) return Promise.resolve(state.data);
      const request = call('list').then(data => {
        if (feedbackRead !== request) return feedbackRead || state.data;
        state.data = data;
        return data;
      }).finally(() => {
        if (feedbackRead === request) feedbackRead = null;
      });
      feedbackRead = request;
      return request;
    }

    function readProjects(refresh = false) {
      if (!refresh && state.projects) return Promise.resolve(state.projects);
      projectRead ??= invoke('work-log.project.list', { include_stats: false }).then(result => {
        state.projects = (result.projects || []).filter(project => project.status !== 'archived');
        return state.projects;
      }).finally(() => { projectRead = null; });
      return projectRead;
    }

    async function read(updateItems = false) {
      await Promise.all([
        readFeedback(true, true),
        updateItems && readItems(true, true),
      ]);
    }

    function renderSources() {
      const sources = Object.values(state.data.sources || {});
      const source = state.data.sources?.[state.group] || (!state.editSource && sources[0]) || {};
      const articles = (state.data.articles?.[source.conversation_id] || []).filter(a => (a.product || '') === (source.product || ''));
      const actions = groupActions(source);
      const isSupport = source.mode === 'support' || actions.product_answer;
      const boundProject = item => state.projects?.find(project => project.id === item.project_id);
      const modeLabel = item => item.mode === 'support' ? '产品答疑与需求' : '项目待办';
      const sourceList = '<div class="feedback-split"><div class="feedback-pane feedback-inbox"><header class="feedback-pane-head"><h2>待办来源</h2>' +
        action('source-add', '添加反馈群') + '</header><div class="todo-scroll message-list-pane">' +
        (sources.length ? '<ul class="support-questions">' + sources.map(group =>
          '<li><button type="button" class="support-question message-row" data-feedback-action="source" data-value="' + esc(group.conversation_id) +
          '" aria-pressed="' + String(group.conversation_id === source.conversation_id) + '">' +
          messageRow(groupName(group), [boundProject(group)?.name, productScope(group)].filter(Boolean).join(' · ') || '钉钉群聊',
            '', '', [modeLabel(group)]) + '</button></li>').join('') + '</ul>' : '<p class="todo-empty">添加一个钉钉群，设置其项目和处理规则。</p>') +
        '</div></div>';
      const articleList = articles.length ? '<ul class="feedback-list">' + articles.map(article =>
        '<li><span>' + esc(article.title + (article.version ? ' · ' + article.version : '')) + '</span>' +
        action('original', '打开资料', article.url) + '</li>').join('') + '</ul>' : '<p class="meta">尚未登记资料。</p>';
      if (!state.editSource) {
        if (!source.conversation_id) return sourceList + '<section class="feedback-pane"></section></div>';
        const project = boundProject(source);
        const directory = project?.paths?.find(path => path.workspace_id === source.workspace_id);
        const enabledActions = Object.entries(streamActionLabels).filter(([key]) => actions[key]).map(([, label]) => label);
        return sourceList + '<section class="feedback-pane"><header class="feedback-pane-head"><h2>' + esc(groupName(source)) + '</h2>' +
          action('source-edit', '编辑', source.conversation_id) + '</header><div class="todo-scroll feedback-pane-body source-overview">' +
          '<dl class="source-fields"><div><dt>处理方式</dt><dd>' + modeLabel(source) + '</dd></div>' +
          '<div><dt>项目</dt><dd>' + esc(project?.name || (source.project_id ? (state.projects ? '项目暂不可用' : '正在读取项目…') : '未绑定')) + '</dd></div>' +
          '<div><dt>登记目录</dt><dd>' + esc(directory?.path || (source.workspace_id ? (state.projects ? '目录暂不可用' : '正在读取目录…') : '交接时选择')) + '</dd></div>' +
          (isSupport ? '<div><dt>产品范围</dt><dd>' + esc(productScope(source) || '未设置') + '</dd></div>' : '') +
          '</dl><section><h3>实时消息处理</h3><p class="message-row-states">' +
          (enabledActions.length ? enabledActions.map(label => '<span>' + esc(label) + '</span>').join('') : '未配置') + '</p></section>' +
          (isSupport ? '<section><h3>对外引用资料</h3>' + articleList + '</section>' : '') + '</div></section></div>';
      }
      return sourceList + '<section class="feedback-pane"><header class="feedback-pane-head"><h2>' + esc(source.conversation_id ? '编辑 ' + groupName(source) : '新增反馈群') +
        '</h2>' + action('source-cancel', '取消') + '<button class="btn primary" type="submit" form="feedback-source-form">保存反馈群</button></header>' +
        '<div class="todo-scroll feedback-pane-body"><form id="feedback-source-form" data-feedback-form="source" class="feedback-form">' +
        (source.conversation_id ? '<input type="hidden" name="conversation_id" value="' + esc(source.conversation_id) + '">' :
          picker.render('group') + '<p class="meta feedback-wide" data-picker-account></p>') +
        '<label class="field"><span>名称</span><input name="label" maxlength="160" value="' + esc(source.label || '') + '"></label>' +
        '<label class="field"><span>处理方式</span><select name="mode">' + option('project', '项目待办', source.mode || 'project') +
        option('support', '产品答疑与需求', source.mode) + '</select></label>' +
        '<fieldset class="feedback-wide"><legend>实时消息处理</legend>' + Object.entries(streamActionLabels).map(([key, label]) =>
          '<label><input type="checkbox" name="action_' + key + '"' + (actions[key] ? ' checked' : '') + '> ' + label + '</label>').join(' ') + '</fieldset>' +
        '<div class="feedback-form feedback-wide" data-product-scope' + (isSupport ? '' : ' hidden') + '>' +
        '<label class="field"><span>产品</span><input name="product" maxlength="120" value="' + esc(source.product || '') + '"></label>' +
        '<label class="field"><span>产品版本</span><input name="product_version" maxlength="48" value="' + esc(source.product_version || '') + '"></label></div>' +
        '<label class="field"><span>绑定项目</span><select name="project_id">' + projectOptions(source.project_id || '', '交接时选择项目') + '</select></label>' +
        '<label class="field"><span>绑定目录</span><select name="workspace_id">' +
        workspaceOptions(source.project_id || '', source.workspace_id || '') + '</select></label></form>' +
        (isSupport && source.conversation_id ? '<details class="support-knowledge"><summary>管理对外引用资料</summary>' +
          '<form class="feedback-form" data-feedback-form="knowledge"><input type="hidden" name="conversation_id" value="' + esc(state.group) + '">' +
          '<label class="field"><span>资料标题</span><input name="title" maxlength="120" required></label>' +
          '<label class="field"><span>适用版本</span><input name="version" maxlength="48" placeholder="通用资料可留空"></label>' +
          '<label class="field"><span>公开链接</span><input name="url" type="url" maxlength="400" required></label>' +
          '<label class="field feedback-wide"><span>公开资料摘录</span><textarea name="text" rows="3" maxlength="3000" required></textarea></label>' +
          '<button class="btn" type="submit">登记为可对外引用</button></form>' +
          articleList + '</details>' : '') +
        '</div></section></div>';
    }

    function renderCollect(sources) {
      return sources.length ? '<form data-feedback-form="collect" class="feedback-form"><label class="field"><span>反馈群</span><select name="conversation_id">' +
        sources.map(group => option(group.conversation_id, groupName(group), state.group)).join('') +
        '</select></label><label class="field"><span>回溯天数</span><input name="days" type="number" min="1" max="30" value="7" required></label>' +
        '<button class="btn" type="submit">采集 @我的反馈</button></form>' : action('configure', '设置待办来源');
    }

    function renderPending() {
      const candidates = (state.data.feedback || []).filter(row => needsReview(row) &&
        matchesInbox(row.title, row.text, row.sender, conversation(row)));
      const selected = candidates.filter(row => state.selected.has(row.id));
      const first = selected[0];
      const selectedProjects = new Set(selected.map(row => state.data.sources?.[row.conversation_id]?.project_id || ''));
      const projectId = selectedProjects.size === 1 ? [...selectedProjects][0] : '';
      const canMerge = selected.length >= 2 && selected.length <= 12 &&
        selected.every(row => row.mode === 'support' && row.conversation_id === first.conversation_id);
      const proposal = state.proposal;
      const priorities = ['P0', 'P1', 'P2', 'P3'];
      return '<div class="feedback-split"><div class="feedback-pane feedback-inbox"><header class="feedback-pane-head"><h2>转待办</h2>' +
        '<span class="meta">' + candidates.length + ' 条</span></header>' +
        '<div class="todo-scroll message-list-pane">' +
        (candidates.length ? '<ul class="support-questions">' + candidates.map(row =>
          '<li class="message-select-row"><label class="message-check"><input type="checkbox" data-feedback-id="' + esc(row.id) + '"' +
          ' aria-label="' + esc('选择用于合并 ' + row.title) + '"' + (state.selected.has(row.id) ? ' checked' : '') + '></label>' +
          '<button type="button" class="support-question message-row" data-feedback-action="select-feedback" data-value="' + esc(row.id) +
          '" aria-pressed="' + String(state.selected.has(row.id)) + '">' +
          messageRow(row.title, [conversation(row), row.sender].filter(Boolean).join(' · '), messageTime(row.occurred_at), row.text,
            [kinds[row.kind], row.missing?.length ? '待补信息' : ''].filter(Boolean)) + '</button></li>').join('') + '</ul>' :
          '<p class="todo-empty">' + (state.inboxQuery ? '没有符合筛选的消息。' : '暂无需要确认的待办。') + '</p>') +
        '</div></div><section class="feedback-pane">' +
        (first ? '<header class="feedback-pane-head"><h2>' + (selected.length > 1 ? '合并 ' + selected.length + ' 条消息' : '转为待办') + '</h2>' +
          (canMerge ? action('propose', '拟定归并建议') : '') +
          '<button class="btn primary" type="submit" form="feedback-confirm-form">创建工作项</button></header>' +
          '<div class="todo-scroll feedback-pane-body"><div class="message-source-stack">' +
          selected.map(row => message(row, selected.length === 1)).join('') + '</div>' +
          '<form id="feedback-confirm-form" data-feedback-form="confirm" class="feedback-form">' +
          selected.map(row => '<input type="hidden" name="feedback_id" value="' + esc(row.id) + '">').join('') +
          '<label class="field"><span>关联工作项</span><select name="work_item_id">' + option('', '新建工作项', '') +
          items().map(item => option(item.id, (item.project ? item.project + ' · ' : '') + item.title, '')).join('') +
          '</select></label><div class="feedback-form" data-new-work-item>' +
          '<label class="field feedback-wide"><span>标题</span><input name="title" value="' + esc(proposal?.title || first.title) + '" required></label>' +
          '<label class="field"><span>项目</span><select name="project_id">' + projectOptions(projectId, '交接时选择项目') + '</select></label>' +
          '<label class="field"><span>类型</span><select name="kind">' + Object.keys(kinds).map(kind =>
            option(kind, kinds[kind], !proposal && first.reply?.follow_up ? 'follow_up' : proposal ? 'requirement' : first.kind)).join('') + '</select></label>' +
          '<label class="field"><span>优先级</span><select name="priority">' +
          priorities.map(priority => option(priority, priority, proposal?.priority || 'P2')).join('') + '</select></label>' +
          '<label class="field"><span>待补</span><input name="missing" value="' + esc([...new Set(selected.flatMap(row => row.missing || []))].join('、')) + '"></label>' +
          '<label class="field feedback-wide"><span>整理后的说明</span><textarea name="notes" rows="4">' + esc(proposal?.notes || first.reply?.follow_up || '') + '</textarea></label>' +
          '<label class="field feedback-wide"><span>优先级依据</span><textarea name="priority_reason" rows="2" maxlength="600">' + esc(proposal?.priority_reason || '') +
          '</textarea></label></div></form></div>' : '<p class="todo-empty">选择一条消息，在这里核对原文并创建工作项。</p>') +
        '</section></div>';
    }

    function renderReplies() {
      const rows = (state.data.feedback || []).filter(row => needsReply(row) &&
        matchesInbox(row.title, row.text, row.sender, conversation(row)));
      const current = rows.find(row => row.id === state.question) || rows[0];
      const replyStatus = row => ({ sent: '已发送', unknown: '待核对发送结果', draft: '草稿', manual_review: '待人工处理', no_reply: '已收集建议' })[row.reply?.state] ||
        (row.reply_state === 'quoted_reply' ? '钉钉已回复' : '待回复');
      const editable = current && !['sent', 'unknown'].includes(current.reply?.state) && current.reply_state !== 'quoted_reply';
      const canAnalyze = editable && !['draft', 'no_reply'].includes(current.reply?.state);
      const canPromote = current && !current.work_item_id && !current.reply?.promoted;
      return '<div class="feedback-split"><div class="feedback-pane feedback-inbox"><header class="feedback-pane-head"><h2>审阅回复</h2>' +
        '<span class="meta">' + rows.length + ' 条</span></header><div class="todo-scroll message-list-pane">' +
        (!current ? '<p class="todo-empty">暂无符合条件的回复。</p>' :
        '<ul class="support-questions" aria-label="产品答疑消息">' + rows.map(row =>
          '<li><button type="button" class="support-question message-row" data-feedback-action="question" data-value="' + esc(row.id) +
          '" aria-pressed="' + String(row === current) + '">' +
          messageRow(row.title, [conversation(row), row.sender].filter(Boolean).join(' · '), messageTime(row.occurred_at), row.text, [replyStatus(row)]) +
          '</button></li>').join('') +
        '</ul>') + '</div></div><section class="feedback-pane support-editor" aria-label="引用回复">' +
        (!current ? '<p class="todo-empty">选择一条消息审阅引用回复。</p>' :
        '<header class="feedback-pane-head"><h2>引用回复</h2><span class="meta">' + replyStatus(current) + '</span>' +
        (canAnalyze ? action('generate', current.reply?.state === 'manual_review' ? '重新分析' : '分析并拟稿', current.id, 'primary') : '') +
        (editable ? '<button class="btn" type="submit" form="feedback-reply-form">保存草稿</button>' : '') +
        (canPromote ? action('promote', '转为待办', current.id) :
          (current.reply?.promoted && !current.work_item_id ? action('review-pending', '继续转待办', current.id) : '')) +
        (current.work_item_id ? action('linked-item', '查看工作项', current.work_item_id) : '') +
        '</header><div class="todo-scroll feedback-pane-body"><h3>' + esc(current.title) + '</h3>' +
        '<p class="meta">' + esc(productScope(state.data.sources[current.conversation_id])) + '</p>' +
        message(current, true) +
        (current.reply?.chat_draft ? '<h3>闲聊草稿</h3><p class="feedback-text">' + esc(current.reply.chat_draft) + '</p>' : '') +
        (current.reply?.follow_up ? '<h3>项目跟进</h3><p class="feedback-text">' + esc(current.reply.follow_up) + '</p>' : '') +
        (current.reply?.review_reason ? '<p class="feedback-review-reason">' + esc(current.reply.review_reason) + '</p>' : '') +
        (editable ?
          '<form id="feedback-reply-form" data-feedback-form="reply"><input type="hidden" name="feedback_id" value="' + esc(current.id) + '">' +
          '<label class="field"><span>回复草稿</span><textarea name="text" rows="6" maxlength="1500">' + esc(current.reply?.text || '') + '</textarea></label>' +
          '</form>' :
          '<p class="feedback-text">' + esc(current.reply?.text || current.reply_excerpt || '') + '</p>') +
        (current.reply?.references?.length ? '<section class="support-knowledge"><h3>答复依据</h3><ul class="feedback-list">' + current.reply.references.map(a =>
          '<li><div><strong>' + esc(a.title + (a.version ? ' · ' + a.version : '')) + '</strong><p class="feedback-text">' +
          esc(a.text) + '</p></div>' + action('original', '打开资料', a.url) + '</li>').join('') + '</ul></section>' : '') +
        (editable && current.reply?.state === 'draft' && current.sender_id ? '<details class="support-send"><summary>手动发送</summary>' +
          '<form data-feedback-form="send"><input type="hidden" name="feedback_id" value="' + esc(current.id) +
          '"><label><input type="checkbox" name="confirmed" required> 确认以当前钉钉账号回复原群</label>' +
          '<button class="btn" type="submit">发送已保存的引用回复</button></form></details>' : '') +
        '</div>') + '</section></div>';
    }

    function renderItem(item) {
      const refs = (state.data?.feedback || []).filter(row => row.work_item_id === item.id);
      const handoffs = item.feedback_handoffs || {};
      const meta = [item.project, kinds[item.feedback_kind], statuses[item.status], item.priority,
        item.scheduled_for && '计划处理 ' + item.scheduled_for, item.due_date && '截止 ' + item.due_date,
        item.follow_up_date && '跟进 ' + item.follow_up_date].filter(Boolean);
      const mission = state.mission?.itemId === item.id ? state.mission : null;
      const linked = Boolean(mission?.mission_id);
      const closed = ['done', 'cancelled'].includes(item.status);
      const waiting = item.status === 'waiting';
      const result = linked
        ? '<div class="todo-mission-status"><strong>Mission</strong> · ' +
          esc(missionStatuses[mission.status] || mission.status) + '</div>'
        : (mission?.unavailable ? '<p class="meta">暂时读不到 Mission 状态</p>' : '');
      const deliveries = mission?.verified_deliveries ?? [];
      const logs = state.logs?.itemId === item.id ? state.logs : null;
      return '<article id="feedback-work-item" class="todo-detail" aria-labelledby="todo-detail-title">' +
        '<header class="todo-detail-head">' + action('back', '返回工作项', '', 'todo-back') +
        '<h2 id="todo-detail-title" tabindex="-1" title="' + esc(item.title) + '">' + esc(item.title) +
        '</h2><p class="meta">' + esc(meta.join(' · ')) + '</p>' +
        '<div data-item-background="mission-status">' + result + '</div><div class="todo-detail-actions">' +
        (!closed ? action('complete-item', '完成工作项', item.id, 'primary') : '') +
        action('record-result', closed ? '补记进展' : '记录进展', item.id) +
        (waiting ? action('resume-item', '恢复待办', item.id) + action('wait-item', '更新等待信息', item.id) : '') +
        (!closed && !waiting ? action('wait-item', '等待他人', item.id) : '') +
        '<span data-item-background="mission-link">' +
        (linked ? action('mission-open', mission.status === 'completed' ? '查看正式结果' : '打开 Mission', item.id) : '') + '</span>' +
        action('edit', '编辑', item.id, 'subtle') +
        (!closed && !waiting ? '<details class="todo-agent-actions"><summary class="btn subtle">更多</summary><div class="feedback-actions">' +
          action('schedule-item', '添加时间块', item.id) + '</div></details>' : '') +
        '<details class="todo-agent-actions"><summary class="btn subtle">Agent 协助</summary><div class="feedback-actions" data-item-background="agent-actions">' +
        action('conversation', handoffs.conversation ? '打开项目对话' : '在项目对话中处理', item.id) +
        (!linked ? action('mission', handoffs.mission ? '打开或重试 Mission' : '创建 Mission 草稿', item.id) : '') +
        (linked || mission?.unavailable ? action('mission-refresh', '刷新 Mission 状态', item.id, 'subtle') : '') + '</div></details>' +
        '</div></header><div class="todo-scroll todo-detail-body">' +
        '<div data-feedback-handoff></div>' +
        '<section class="feedback-waiting" hidden><h3>等待他人</h3><form data-feedback-form="waiting" class="feedback-form">' +
        '<input type="hidden" name="work_item_id" value="' + esc(item.id) + '">' +
        '<label class="field"><span>等谁</span><input name="waiting_on" required maxlength="120" value="' + esc(item.waiting_on || '') + '"></label>' +
        '<label class="field"><span>跟进日期（选填）</span><input name="follow_up_date" type="date" value="' + esc(item.follow_up_date || '') + '"></label>' +
        '<label class="field feedback-wide"><span>等什么</span><textarea name="waiting_for" required rows="2" maxlength="600">' + esc(item.waiting_for || '') + '</textarea></label>' +
        '<button class="btn primary" type="submit">保存等待信息</button>' +
        action('cancel-wait', '取消', item.id) + '</form></section>' +
        '<section class="feedback-log" hidden><h3>跟进结果</h3><form data-feedback-form="log" class="feedback-form">' +
        '<input type="hidden" name="work_item_id" value="' + esc(item.id) + '"><label class="field"><span>日期</span><input name="date" type="date" value="' + today() + '" required></label>' +
        '<label class="field"><span>阶段</span><select name="stage"><option>跟进</option><option>复现</option><option>修复</option><option>验证</option><option>交付</option></select></label>' +
        '<label class="field feedback-wide"><span>实际结果或证据</span><textarea name="evidence" required rows="3"></textarea></label>' +
        '<button class="btn primary" type="submit">保存进展</button>' +
        action('cancel-result', '取消', item.id) + '</form></section>' +
        (waiting ? '<section><h3>等待 ' + esc(item.waiting_on) + '</h3><p class="feedback-text">' + esc(item.waiting_for) + '</p>' +
          (item.follow_up_date ? '<p class="meta">跟进日期 ' + esc(item.follow_up_date) + '</p>' : '') + '</section>' : '') +
        '<section class="todo-result" data-item-background="deliveries"' + (deliveries.length ? '' : ' hidden') +
        '><h3>验收结果</h3><ul>' + deliveries.map(delivery =>
          '<li><span>' + esc(delivery.title) + '</span><span class="meta">' + esc(delivery.evidence_count) +
          ' 条证据</span></li>').join('') + '</ul></section>' +
        (item.notes ? '<section><h3>备注</h3><p class="feedback-text">' + esc(item.notes) + '</p></section>' : '') +
        (item.svn_diagnosis ? '<section><h3>诊断记录</h3><p class="feedback-text">' + esc(item.svn_diagnosis) + '</p></section>' : '') +
        (item.feedback_priority_reason ? '<section><h3>优先级依据</h3><p class="feedback-text">' + esc(item.feedback_priority_reason) + '</p></section>' : '') +
        (item.feedback_missing?.length ? '<p class="meta">待补 ' + esc(item.feedback_missing.join('、')) + '</p>' : '') +
        '<section class="feedback-originals" data-item-background="sources"' + (refs.length ? '' : ' hidden') +
        '><h3>消息来源</h3>' + refs.map(row => message(row)).join('') + '</section>' +
        '<section class="support-knowledge" data-item-background="logs"><h3>跟进记录</h3>' + (logs?.error ? '<p class="meta">读取日志失败，请刷新重试。</p>' :
          logs ? (logs.entries.length ? '<ul class="feedback-list">' + logs.entries.map(entry =>
            '<li><div><strong>' + esc(entry.title) + '</strong><p class="meta">' + esc(entry.date) +
            '</p><p class="feedback-text">' + esc(entry.summary) + '</p></div>' +
            action('open-item-log', '查看日志', JSON.stringify([entry.date, entry.entry_id])) + '</li>').join('') +
            '</ul>' : '<p class="meta">还没有跟进记录。</p>') : '<p class="meta">正在读取日志…</p>') + '</section>' +
        '</div></article>';
    }

    function render() {
      nav.forEach(button => {
        const active = button.dataset.feedbackTab === state.tab ||
          (button.dataset.feedbackTab === 'pending' && inboxTabs.includes(state.tab));
        button.classList.toggle('active', active);
        button.setAttribute('aria-pressed', String(active));
      });
      const workItems = state.tab === 'items';
      const inInbox = inboxTabs.includes(state.tab);
      document.getElementById('plan-add-item').hidden = !workItems;
      document.getElementById('plan-open-schedule').hidden = !workItems;
      document.getElementById('workbench-settings').setAttribute('aria-pressed', String(settingsTabs.includes(state.tab)));
      if (!document.getElementById('plan-view').hidden) {
        const search = document.getElementById('search');
        const label = inInbox ? '筛选消息' : '筛选工作项';
        search.placeholder = label + '…';
        search.setAttribute('aria-label', label);
        search.value = inInbox ? state.inboxQuery : itemSearch();
        document.getElementById('search-box').title = label;
        document.getElementById('search-box').hidden = !(workItems || inInbox);
      }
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
      const selectedItem = workItem(state.item);
      if (workItems) {
        panel.innerHTML = statusLine + (selectedItem ? renderItem(selectedItem) :
          '<p class="todo-empty">' + (!cachedItems() ? '正在读取工作项…' :
            items().length ? '选择一个工作项查看详情' : '新增工作项后在这里处理') + '</p>');
      } else {
        const tabs = settingsTabs.includes(state.tab) ? [['sources', '待办来源'], ['settings-live', '接收与规则']] : [];
        const subnav = tabs.length ? '<nav class="inbox-filters" aria-label="' + (inInbox ? '收件箱视图' : '设置') + '">' +
          tabs.map(([key, label]) => '<button class="btn subtle" type="button" data-feedback-action="subview" data-value="' + key +
            '" aria-pressed="' + String(key === state.tab) + '">' + label + '</button>').join('') + '</nav>' : '';
        const body = state.tab === 'settings-live' ? live.render({ settings: true, matches: matchesInbox }) :
          state.tab === 'live' ? live.render({ matches: matchesInbox }) :
          !state.data && state.tab !== 'schedule' ? '<p class="todo-empty">正在读取…</p>' :
          state.tab === 'sources' ? renderSources() : state.tab === 'replies' ? renderReplies() :
          state.tab === 'pending' ? renderPending() : '';
        panel.innerHTML = statusLine + (inInbox ? renderInboxNavigation() : subnav) + body;
      }
      syncBusy();
    }

    function renderInboxNavigation() {
      const rows = state.data?.feedback || [];
      const queue = state.tab !== 'live';
      const tab = (value, label, active) => '<button class="btn subtle" type="button" data-feedback-action="subview" data-value="' +
        value + '" aria-pressed="' + String(active) + '">' + label + '</button>';
      const count = predicate => state.data ? ' ' + rows.filter(predicate).length : '';
      const collect = state.tab === 'live' && state.data ? '<details class="history-collect"><summary class="btn subtle">补采历史</summary>' +
        '<div>' + renderCollect(Object.values(state.data.sources || {})) + '</div></details>' : '';
      return '<div class="inbox-toolbar"><nav class="inbox-filters" aria-label="收件箱视图">' +
        tab(queue ? state.tab : 'pending', '待处理' + count(row => needsReview(row) || needsReply(row)), queue) +
        tab('live', '消息记录', !queue) + '</nav>' +
        (queue ? '<nav class="inbox-filters queue-filters" aria-label="处理方式">' +
          tab('pending', '转待办' + count(needsReview), state.tab === 'pending') +
          tab('replies', '审阅回复' + count(needsReply), state.tab === 'replies') + '</nav>' : collect) + '</div>';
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

    function refreshItemRegions(id, ...regions) {
      const item = workItem(id);
      if (!item) return;
      const template = document.createElement('template');
      template.innerHTML = renderItem(item);
      for (const region of regions) {
        const selector = '[data-item-background="' + region + '"]';
        const current = panel.querySelector(selector);
        const next = template.content.querySelector(selector);
        if (current && next && current.outerHTML !== next.outerHTML) current.replaceWith(next);
      }
    }

    async function load(tab = state.tab, id, refresh = false) {
      if (state.busy) {
        state.pendingNavigation = { tab, id, refresh };
        return;
      }
      clearTimeout(detailTimer);
      const request = ++navigation;
      const sameTab = tab === state.tab;
      state.tab = tab;
      if (id) {
        state.item = id;
        state.detailOpen = true;
      }
      if (!refresh || !sameTab) render();
      const current = () => request === navigation && state.tab === tab && !state.busy;
      const loadingError = error => {
        if (current()) status(String(error?.message || error), true);
      };
      if (tab === 'schedule') {
        await showSchedule(refresh);
        return;
      }
      if (tab === 'items') {
        const alreadyVisible = workItem(state.item);
        if (id && alreadyVisible) {
          revealWorkItem(alreadyVisible);
          document.getElementById('todo-detail-title')?.focus({ preventScroll: true });
        }
        const sources = !state.data || refresh ? readFeedback(refresh).then(() => {
          if (current()) refreshItemRegions(state.item, 'sources');
        }).catch(loadingError) : null;
        try {
          if (!cachedItems() || refresh) await readItems(refresh);
          if (!current()) return;
          if (!state.item) state.item = items().find(item => !['done', 'cancelled'].includes(item.status))?.id || '';
          const selected = workItem(id);
          const active = workItem(state.item);
          if ((!alreadyVisible || active !== alreadyVisible) && !editing() &&
              !panel.querySelector('.feedback-log:not([hidden]), .feedback-waiting:not([hidden]), [data-feedback-form="handoff"]')) render();
          if (id && !alreadyVisible && selected) {
            revealWorkItem(selected);
            document.getElementById('todo-detail-title')?.focus({ preventScroll: true });
          }
          if (id && !selected) status('关联的工作项已不存在。', true);
          if (!active) return;
          detailTimer = setTimeout(() => {
            if (!current()) return;
            const isSelected = () => current() && state.item === active.id;
            if (refresh || state.logs?.itemId !== active.id) {
              void readItemLog(active.id, isSelected).then(() => {
                if (isSelected()) refreshItemRegions(active.id, 'logs');
              });
            }
            if (refresh || state.mission?.itemId !== active.id) {
              void readMission(active.id, isSelected).then(() => {
                if (isSelected()) refreshItemRegions(active.id, 'mission-status', 'mission-link', 'agent-actions', 'deliveries');
              });
            }
          }, 120);
        } catch (error) {
          loadingError(error);
        }
        await sources;
        return;
      }
      const showLoaded = () => {
        if (current() && !editing()) {
          const key = document.activeElement?.dataset.feedbackAction === 'subview' ? document.activeElement.dataset.value : '';
          render();
          if (key) [...panel.querySelectorAll('[data-feedback-action="subview"]')]
            .find(button => button.dataset.value === key)?.focus({ preventScroll: true });
        }
      };
      const showData = tab !== 'settings-live' && (!state.data || refresh);
      const reads = [];
      if (showData) reads.push(readFeedback(refresh).then(showLoaded).catch(loadingError));
      if (tab === 'live' || tab === 'settings-live') {
        reads.push(live.refresh({ settings: tab === 'settings-live' }).then(() => {
          showLoaded();
          if (tab === 'live' && current()) refreshReceipt(live.readRuns(), current);
        }).catch(loadingError));
      }
      if (settingsTabs.includes(tab)) {
        reads.push(readProjects(refresh).then(showLoaded).catch(loadingError));
      }
      await Promise.all(reads);
    }

    function refreshReceipt(request, current) {
      void request.then(() => {
        if (!current() || state.busy) return;
        const receipt = panel.querySelector('[data-live-receipt]');
        if (receipt) receipt.innerHTML = live.selectedReceipt(matchesInbox);
      });
    }

    function loadConfirmationChoices() {
      if (!state.selected.size) return;
      const request = navigation;
      void Promise.all([readProjects(), readItems()]).then(() => {
        if (request !== navigation || state.tab !== 'pending' || state.busy) return;
        const form = panel.querySelector('#feedback-confirm-form');
        if (!form) return;
        const project = form.elements.project_id;
        const linked = form.elements.work_item_id;
        const projectIDs = new Set(state.data.feedback.filter(row => state.selected.has(row.id))
          .map(row => state.data.sources?.[row.conversation_id]?.project_id || ''));
        const projectID = project.value || (projectIDs.size === 1 ? [...projectIDs][0] : '');
        project.innerHTML = projectOptions(projectID, '交接时选择项目');
        const linkedID = linked.value;
        linked.innerHTML = option('', '新建工作项', linkedID) + items()
          .map(item => option(item.id, (item.project ? item.project + ' · ' : '') + item.title, linkedID)).join('');
      }).catch(error => {
        if (request === navigation && state.tab === 'pending') status(String(error?.message || error), true);
      });
    }

    async function readItemLog(id, current = () => true) {
      let logs;
      try {
        const result = await invoke('work-log.entry.list', { work_item_id: id, limit: 100 });
        logs = { itemId: id, entries: result.entries || [] };
      } catch {
        logs = { itemId: id, error: true };
      }
      if (current()) state.logs = logs;
    }

    async function readMission(id, current = () => true) {
      let mission;
      try {
        const result = await invoke('host.work-item.handoff.v1', { operation: 'read_mission', work_item_id: id });
        mission = { itemId: id, ...result };
      } catch {
        mission = { itemId: id, unavailable: true };
      }
      if (current()) state.mission = mission;
    }

    async function handoff(item, route, values = {}) {
      const request = { work_item_id: item.id, route, ...values };
      const data = await call('handoff', request);
      if (data.handoff) {
        const result = await invoke('host.work-item.handoff.v1', data.handoff);
        await read(true);
        if (route === 'mission') await readMission(item.id);
        render();
        status(result.mission_id ? '已打开关联的 Mission。' : result.session_id ? '已打开关联的项目对话。' : '请在 Agent 主对话中审阅草稿。');
        return;
      }
      const container = panel.querySelector('[data-feedback-handoff]');
      if (!container) return;
      await readProjects();
      container.innerHTML = '<form class="feedback-form" data-feedback-form="handoff"><input type="hidden" name="work_item_id" value="' +
        esc(item.id) + '"><input type="hidden" name="route" value="' + esc(route) + '">' +
        '<label class="field"><span>项目</span><select name="project_id" required>' +
        projectOptions(values.project_id || item.project_id, '选择项目') + '</select></label>' +
        '<label class="field"><span>登记目录</span><select name="workspace_id" required>' + option('', '选择目录', data.suggested || '') +
        (data.workspaces || []).map(workspace => option(workspace.id, workspace.path, data.suggested)).join('') + '</select></label>' +
        (route === 'mission' ? '<label class="field"><span>权限意图</span><select name="permission" required><option value="">选择权限</option><option value="workspace_write">工作区开发</option><option value="full_access">完全访问</option></select></label>' : '') +
        '<button class="btn primary" type="submit">' + (route === 'mission' ? '创建待指派草稿' : '打开待发送草稿') + '</button></form>';
      container.scrollIntoView({ block: 'nearest' });
      container.querySelector('select').focus({ preventScroll: true });
    }

    nav.forEach(button => button.addEventListener('click', () => {
      const tab = button.dataset.feedbackTab;
      if (tab === 'items') state.detailOpen = false;
      void load(tab);
    }));
    panel.addEventListener('input', event => { if (event.target.form) draftForm = event.target.form; });
    panel.addEventListener('change', event => {
      const input = event.target;
      if (input.form) draftForm = input.form;
      if (input.dataset.feedbackId) {
        if (input.checked) state.selected.add(input.dataset.feedbackId);
        else state.selected.delete(input.dataset.feedbackId);
        state.proposal = null;
        render();
        const id = input.dataset.feedbackId;
        [...panel.querySelectorAll('[data-feedback-id]')].find(node => node.dataset.feedbackId === id)?.focus();
        loadConfirmationChoices();
      } else if (input.name === 'work_item_id') {
        const fields = panel.querySelector('[data-new-work-item]');
        if (fields) {
          fields.hidden = Boolean(input.value);
          fields.querySelector('[name="title"]').required = !input.value;
          panel.querySelector('[form="feedback-confirm-form"]').textContent = input.value ? '关联工作项' : '创建工作项';
        }
      } else if (input.name === 'mode' && input.form?.dataset.feedbackForm === 'source') {
        input.form.querySelector('[data-product-scope]').hidden = input.value !== 'support' && !input.form.elements.action_product_answer.checked;
      } else if (input.name === 'action_product_answer') {
        input.form.querySelector('[data-product-scope]').hidden = !input.checked && input.form.elements.mode.value !== 'support';
      } else if (input.name === 'kind' && input.form?.dataset.feedbackForm === 'live-config') {
        input.form.querySelector('[data-live-group]').hidden = input.value === 'direct';
        input.form.elements.conversation_id.required = input.value === 'group';
        picker.clearPeople(input.form.querySelector('[data-dingtalk-picker="person"]'));
      } else if (input.name === 'conversation_id' && input.form?.dataset.feedbackForm === 'stream-workflow') {
        input.form.querySelector('[data-workflow-senders]').innerHTML = live.senderOptions(input.value);
      } else if (input.name === 'project_id' && input.form?.dataset.feedbackForm === 'stream-workflow') {
        input.form.elements.workspace_id.innerHTML = live.workspaceOptions(input.value);
      } else if (input.name === 'response_route' && input.form?.dataset.feedbackForm === 'live-response') {
        void run(async () => {
          await live.response.choose(input.value);
          render();
          panel.querySelector('[name="response_route"]')?.focus();
        });
      } else if (input.name === 'project_id' && input.form?.dataset.feedbackForm === 'source') {
        input.form.querySelector('[name="workspace_id"]').innerHTML = workspaceOptions(input.value);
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
      const pick = event.target.closest('[data-picker-action]');
      if (pick) {
        return void run(() => picker.act(pick.closest('[data-dingtalk-picker]'), pick.dataset.pickerAction));
      }
      const button = event.target.closest('[data-feedback-action]');
      if (!button) return;
      const { feedbackAction: name, value } = button.dataset;
      if (name === 'subview') return void load(value);
      if (name === 'review-reply') {
        state.inboxQuery = '';
        state.question = value;
        return void load('replies');
      }
      if (name === 'open-item-log') return void run(async () => {
        const [date, entryId] = JSON.parse(value);
        await openLog(date, entryId);
      });
      if (name === 'live-response-add' || name === 'live-response-remove') {
        const data = new FormData(button.form);
        return void run(() => {
          live.response.changeRules(data, value);
          render();
          const index = live.response.state.policy.rules.length - 1;
          if (name === 'live-response-add') panel.querySelector('[name="title_' + index + '"]')?.focus();
        });
      }
      if (name === 'stream-source') return void run(async () => {
        const origin = state.data.feedback.find(row => row.id === value)?.stream_origin;
        if (!origin) throw new Error('找不到实时收件箱来源。');
        await live.openSource(origin);
        state.inboxQuery = '';
        state.tab = 'live';
        render();
      });
      if (name === 'stream-stage') return void run(async () => {
        const row = await call('stream.stage', { material: await live.material(value) });
        if (row.can_analyze) await call('reply.generate', { feedback_id: row.feedback_id });
        await read();
        const staged = state.data.feedback.find(candidate => candidate.id === row.feedback_id);
        const source = state.data.sources?.[staged?.conversation_id];
        const reply = staged?.reply;
        if (source?.mode === 'project' && !staged.work_item_id &&
            reply?.state === 'no_reply' && reply.promoted && !reply.chat_draft) {
          state.tab = 'pending';
          state.selected = new Set([row.feedback_id]);
          state.proposal = null;
        } else {
          state.tab = 'replies';
          state.question = row.feedback_id;
        }
        render();
        if (state.tab === 'pending') loadConfirmationChoices();
      }, '正在整理消息…');
      if (name === 'live-message') {
        const revision = ++navigation;
        void live.selectMessage(value).then(() => {
          if (revision !== navigation || state.tab !== 'live') return;
          render();
          [...panel.querySelectorAll('[data-feedback-action="live-message"]')]
            .find(row => row.dataset.value === value)?.focus({ preventScroll: true });
        }).catch(error => status(String(error?.message || error), true));
        return;
      }
      if (name.startsWith('live-')) return void run(async () => {
        const message = await live.act(name, value);
        render();
        if (message) status(message);
      });
      if (name === 'back') {
        state.detailOpen = false;
        render();
        list.querySelector('[aria-current="true"]')?.focus();
        return;
      }
      if (name === 'configure') return void load('sources');
      if (['source', 'source-add', 'source-edit', 'source-cancel'].includes(name)) {
        if (name !== 'source-cancel') state.group = value;
        state.editSource = name === 'source-add' || name === 'source-edit';
        render();
        panel.querySelector(state.editSource ? '#feedback-source-form [name="label"]' :
          '[data-feedback-action="source"][aria-pressed="true"]')?.focus({ preventScroll: true });
        return;
      }
      if (name === 'select-feedback') {
        state.selected = new Set([value]);
        state.proposal = null;
        render();
        [...panel.querySelectorAll('[data-feedback-action="select-feedback"]')]
          .find(row => row.dataset.value === value)?.focus({ preventScroll: true });
        loadConfirmationChoices();
        return;
      }
      if (name === 'question') { state.question = value; return render(); }
      if (name === 'linked-item') return void load('items', value);
      if (name === 'review-pending' || name === 'promote') return void run(async () => {
        if (name === 'promote') {
          await call('reply.promote', { feedback_id: value });
          await read();
        }
        state.tab = 'pending';
        state.inboxQuery = '';
        state.selected = new Set([value]);
        state.proposal = null;
        render();
        loadConfirmationChoices();
        if (name === 'promote') status('消息已加入待确认。');
      });
      if (name === 'generate') return void run(async () => {
        const result = await call('reply.generate', { feedback_id: value });
        state.question = value;
        await read(); render();
        status(result.state === 'draft' ? '引用回复草稿已生成。' :
          result.state === 'no_reply' ? '建议已加入待确认。' : '消息已标为待人工处理。');
      }, '正在分析消息并查找公开资料…');
      if (name === 'propose') return void run(async () => {
        const feedbackIDs = [...panel.querySelectorAll('#feedback-confirm-form [name="feedback_id"]')].map(input => input.value);
        const proposal = await call('requirement.propose', { feedback_ids: feedbackIDs });
        if (!proposal.related) {
          status('未发现可归并的同一诉求，请核对原文。', true);
          return;
        }
        state.proposal = proposal;
        render();
        status('已拟定归并建议，请审阅后确认。');
      }, '正在归并所选反馈…');
      if (name === 'mission-refresh') return void run(async () => { await readMission(value); render(); });
      if (name === 'mission-open') return void run(async () => {
        const result = await invoke('host.work-item.handoff.v1', { operation: 'open_mission', work_item_id: value });
        if (!result.mission_id) throw new Error('关联的 Mission 已不可用。');
        state.mission = { itemId: value, ...result };
        render();
      });
      const item = workItem(value);
      const agentActions = button.closest('.todo-agent-actions');
      if (agentActions) agentActions.open = false;
      if (name === 'edit' && item) return editItem(item);
      if (name === 'resume-item' && item) return void run(async () => {
        await invoke('work-log.item.update', { work_item_id: item.id, patch: { status: 'todo' } });
        await readItems(true, true);
        render();
        refreshPlan();
        status('已恢复待办。');
      });
      if (['record-result', 'complete-item', 'cancel-result', 'wait-item', 'cancel-wait'].includes(name)) {
        const waiting = name === 'wait-item' || name === 'cancel-wait';
        const editor = panel.querySelector(waiting ? '.feedback-waiting' : '.feedback-log');
        const other = panel.querySelector(waiting ? '.feedback-log' : '.feedback-waiting');
        editor.hidden = name.startsWith('cancel-');
        if (editor.hidden) {
          editor.querySelector('form').reset();
          panel.querySelector(waiting ? '[data-feedback-action="wait-item"]' : '[data-feedback-action="record-result"]').focus();
        } else {
          other.hidden = true;
          if (!waiting) {
            const complete = name === 'complete-item';
            editor.querySelector('form').dataset.complete = String(complete);
            editor.querySelector('h3').textContent = complete ? '完成工作项' : '跟进结果';
            editor.querySelector('button[type="submit"]').textContent = complete ? '保存结果并完成' : '保存进展';
          }
          editor.scrollIntoView({ block: 'nearest' });
          editor.querySelector(waiting ? '[name="waiting_on"]' : 'textarea').focus({ preventScroll: true });
        }
        return;
      }
      if (name === 'schedule-item' && item) return scheduleItem(item);
      if (name === 'original' && /^https:\/\//i.test(value)) {
        return void run(() => invoke('work-log.link.open', { url: value }));
      }
      if (item && ['conversation', 'mission'].includes(name)) return void run(() => handoff(item, name));
    });
    panel.addEventListener('keydown', event => {
      if (event.key === 'Enter' && !event.isComposing && event.target.matches('[data-picker-query]')) {
        event.preventDefault();
        void run(() => picker.act(event.target.closest('[data-dingtalk-picker]'), 'search'));
      }
    });
    panel.addEventListener('submit', event => {
      event.preventDefault();
      const form = event.target;
      const data = new FormData(form);
      const fields = Object.fromEntries(data);
      switch (form.dataset.feedbackForm) {
        case 'live-response':
          void run(async () => {
            const message = await live.response.submit(data, event.submitter?.dataset.responseAction);
            render();
            status(message);
          });
          break;
        case 'stream-workflow':
          void run(async () => {
            await live.configureWorkflow(data);
            render();
            status('已提交规则审批。审批通过后可在此启用。');
          });
          break;
        case 'private-material':
          void run(async () => {
            const material = await live.material(fields.request_id, fields.excerpt);
            const row = await call('stream.stage', { material });
            await read();
            state.tab = 'pending';
            state.selected = new Set([row.feedback_id]);
            state.proposal = null;
            render();
            loadConfirmationChoices();
            status('摘录已加入待确认。');
          });
          break;
        case 'live-config':
          void run(async () => {
            await live.configure(form);
            render();
            status('已提交接收范围审批。批准后可启用。');
          });
          break;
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
            const actions = Object.fromEntries(Object.keys(streamActionLabels).map(key => [key, Boolean(fields['action_' + key])]));
            const source = Object.fromEntries(Object.entries(fields).filter(([key]) => !key.startsWith('action_')));
            if (form.dingtalkAccount) {
              const { account_id, organization_id } = form.dingtalkAccount;
              const group = form.elements.conversation_id.selectedOptions[0];
              Object.assign(source, { account_id, organization_id, label: source.label.trim() || group.textContent });
            }
            const result = await call('source.save', { source: { ...source, actions } });
            state.group = result.conversation_id;
            state.editSource = false;
            await read(); render();
            status('反馈群已保存。');
          });
          break;
        case 'collect':
          void run(async () => {
            const result = await call('collect', { conversation_id: fields.conversation_id, days: Number(fields.days) });
            state.group = fields.conversation_id;
            await read(); render();
            status('读取 ' + result.seen + ' 条 @我的消息，新增 ' + result.added + ' 条待确认。' + (result.warnings || []).join(' '));
          }, '正在按群分页采集…');
          break;
        case 'confirm':
          void run(async () => {
            const { feedback_id, ...work } = fields;
            const item = await call('confirm', { ...work, feedback_ids: data.getAll('feedback_id'),
              missing: fields.missing.split(/[、,，]/).map(value => value.trim()).filter(Boolean) });
            state.selected.clear();
            state.proposal = null;
            state.tab = 'items';
            state.item = item.id;
            state.detailOpen = true;
            await read(true); render(); refreshPlan();
            revealWorkItem(item);
            document.getElementById('todo-detail-title')?.focus();
            status(work.work_item_id ? '消息已关联到工作项。' : '已创建工作项。');
          });
          break;
        case 'handoff': {
          const item = workItem(fields.work_item_id);
          if (item) void run(() => handoff(item, fields.route, fields));
          break;
        }
        case 'log':
          void run(async () => {
            const complete = form.dataset.complete === 'true';
            await call('log', { ...fields, complete });
            if (complete) await readItems(true, true);
            state.logs = null;
            render();
            void readItemLog(fields.work_item_id, () => state.tab === 'items' && state.item === fields.work_item_id).then(() => {
              if (state.tab === 'items' && state.item === fields.work_item_id) refreshItemRegions(fields.work_item_id, 'logs');
            });
            refreshPlan();
            if (complete && workItem(fields.work_item_id)) revealWorkItem(workItem(fields.work_item_id));
            status(complete ? '结果已记入工作日志，工作项已完成。' : '进展已记入工作日志。');
          });
          break;
        case 'waiting':
          void run(async () => {
            const { work_item_id, ...waiting } = fields;
            await invoke('work-log.item.update', { work_item_id, patch: { ...waiting, status: 'waiting' } });
            await readItems(true, true);
            render();
            refreshPlan();
            status('已保存等待信息。');
          });
          break;
      }
    });
    async function openLocation(location) {
      if (state.busy || editing()) throw new Error('请先完成当前操作，再从收件箱重新打开。');
      const revision = ++navigation;
      state.inboxQuery = '';
      if (location.destination === 'message') {
        await live.openSource(location);
        if (revision !== navigation) return;
        state.tab = 'live';
        render();
        void readFeedback(true).then(() => {
          if (revision === navigation && state.tab === 'live' && !editing()) render();
        }).catch(() => {});
        return;
      }
      if (location.destination === 'work_item') {
        await load('items', location.reference, true);
        return;
      }
      await readFeedback(true);
      if (revision !== navigation) return;
      const row = state.data?.feedback?.find(item => item.id === location.reference &&
        item.stream_origin?.request_id === location.request_id &&
        item.stream_origin?.subscription_id === location.subscription_id);
      if (!row) throw new Error('关联的消息处理记录已不存在。');
      if (location.destination === 'pending' && needsReview(row)) {
        state.selected = new Set([row.id]);
        state.proposal = null;
        state.tab = 'pending';
        render();
        loadConfirmationChoices();
      } else if (location.destination === 'reply' && needsReply(row)) {
        state.question = row.id;
        state.tab = 'replies';
        render();
      } else {
        throw new Error('消息的处理状态已更新。');
      }
    }

    return { load, readFeedback, openLocation, selectedItem: () => state.item, filterInbox: query => {
      if (!inboxTabs.includes(state.tab)) return;
      state.inboxQuery = query;
      state.proposal = null;
      if (!state.busy) render();
    } };
  };
})();
