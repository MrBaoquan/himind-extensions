(function () {
  'use strict';

  window.buildWorkLogLiveInbox = ({ invoke, esc, action }) => {
    const call = (operation, fields = {}) => invoke('host.channel.stream.v1', { operation, ...fields });
    const state = { subscriptions: [], inbox: [], id: '', message: '', config: false, draft: null };
    const connector = 'com.himind.dingtalk-inbox';
    const kinds = { group: '群内 @我', direct: '指定私聊' };
    const statuses = { stopped: '已停用', connecting: '正在连接', listening: '接收中', unavailable: '连接异常，等待重试' };
    const approvals = { pending: '待批准', rejected: '已拒绝', expired: '已过期' };
    const textInput = (label, key, input = '', required = true) =>
      '<label class="field"><span>' + label + '</span><input name="' + key + '" value="' + esc(input) + '" maxlength="512"' +
        (required ? ' required' : '') + '></label>';
    const current = () => state.subscriptions.find(row => row.id === state.id);

    async function refresh() {
      const response = await call('list');
      state.subscriptions = (response.subscriptions || []).filter(row => row.connector_id === connector);
      state.id = current()?.id || state.subscriptions[0]?.id || '';
      if (!state.id && state.subscriptions.length === 0) state.config = true;
      state.inbox = state.id ? (await call('inbox', { id: state.id })).inbox : [];
    }

    async function configure(fields) {
      const value = name => String(fields.get(name) || '').trim();
      const pending = {
        version: 1, kind: value('kind'), organization_id: value('organization_id'), account_id: value('account_id'),
        routes: [{ conversation_id: value('conversation_id'), sender_ids: value('sender_ids').split(/[\s,，]+/).filter(Boolean) }],
      };
      if (pending.kind === 'direct') pending.peer_id = value('peer_id');
      if (pending.kind === 'direct' && !pending.peer_id) throw new Error('请填写私聊对端的钉钉通讯录用户 ID。');
      const prior = state.subscriptions.find(row => row.scopes[0]?.account_id === pending.account_id &&
        row.scopes[0]?.organization_id === pending.organization_id);
      const scopes = (prior?.scopes || []).filter(scope => scope.kind !== pending.kind || pending.kind === 'group' ||
        scope.peer_id !== pending.peer_id);
      if (pending.kind === 'group') {
        const original = prior?.scopes.find(scope => scope.kind === 'group');
        pending.routes.push(...(original?.routes || []).filter(route => route.conversation_id !== pending.routes[0].conversation_id));
      }
      scopes.push(pending);
      const configured = await call('configure', { connector_id: connector, scopes });
      state.id = configured.id;
      state.draft = null;
      state.config = false;
      await refresh();
    }

    async function act(name, value) {
      switch (name) {
        case 'live-add':
          state.config = true;
          state.draft = null;
          return '';
        case 'live-edit':
          state.config = true;
          state.draft = current()?.scopes[0] || null;
          return '';
        case 'live-message':
          state.message = value;
          state.config = false;
          return '';
        case 'live-account':
          state.id = value;
          state.message = '';
          state.config = false;
          break;
        case 'live-enable':
          await call('enable', { id: state.id });
          break;
        case 'live-disable':
          await call('disable', { id: state.id });
          break;
      }
      await refresh();
      return name === 'live-enable' ? '已启用实时接收。' : name === 'live-disable' ? '已撤销实时接收。' : '';
    }

    function renderConfig() {
      const draft = state.draft;
      return '<header class="feedback-pane-head"><h2>设置接收来源</h2>' +
        '<button class="btn primary" type="submit" form="feedback-live-config">申请接收审批</button></header>' +
        '<div class="todo-scroll feedback-pane-body"><form id="feedback-live-config" class="feedback-form" data-feedback-form="live-config">' +
        '<label class="field"><span>来源类型</span><select name="kind"><option value="group">群内 @我</option>' +
        '<option value="direct"' + (draft?.kind === 'direct' ? ' selected' : '') + '>指定私聊</option></select></label>' +
        textInput('组织 ID', 'organization_id', draft?.organization_id) +
        textInput('接收账号 ID', 'account_id', draft?.account_id) +
        textInput('会话 ID', 'conversation_id', draft?.routes[0]?.conversation_id) +
        textInput('允许的发送者开放 ID', 'sender_ids', draft?.routes[0]?.sender_ids.join(', ')) +
        textInput('私聊对端通讯录用户 ID', 'peer_id', draft?.peer_id, false) +
        '</form><p class="meta">配置变更后需重新批准接收范围。私聊仅在此处供本人审阅。</p></div>';
    }

    function render() {
      const connection = current();
      const messages = state.inbox.flatMap(group => (group.messages || []).map(message => ({ ...message, kind: group.kind })));
      messages.sort((a, b) => b.received_at - a.received_at);
      const selected = messages.find(row => row.request_id === state.message) || messages[0];
      const command = connection?.enabled ? action('live-disable', '撤销接收') :
        connection?.approval === 'approved' ? action('live-enable', '启用接收', '', 'primary') : '';
      const inbox = messages.length ? '<ul class="support-questions">' + messages.map(row =>
        '<li><button type="button" class="support-question" data-feedback-action="live-message" data-value="' +
        esc(row.request_id) + '" aria-pressed="' + String(row === selected) + '"><strong>' +
        esc(row.text.split('\n')[0].slice(0, 60)) + '</strong><small>' + esc(kinds[row.kind]) +
        '</small></button></li>').join('') + '</ul>' : '<p class="meta">暂无实时消息。</p>';
      const details = '<header class="feedback-pane-head"><h2>消息与接收状态</h2>' + command +
        (connection ? action('live-edit', '编辑接收范围') : '') + '</header><div class="todo-scroll feedback-pane-body">' +
        (connection ? '<p class="meta">' + esc(connection.enabled ? statuses[connection.status] || '已启用' :
          approvals[connection.approval] || '已停用') + '</p>' : '') +
        (selected ? '<h3>' + esc(kinds[selected.kind]) + '</h3><p class="feedback-text">' + esc(selected.text) +
          '</p><p class="meta">会话 ' + esc(selected.conversation_id) + ' · 消息 ' + esc(selected.message_id) +
          '</p><p class="meta">发送者 ' + esc(selected.sender_id) + '</p>' +
          (selected.occurred_at_ms ? '<p class="meta">' + esc(new Date(selected.occurred_at_ms).toLocaleString('zh-CN')) + '</p>' :
            '<p class="meta">缺少原消息时间，待人工审阅。</p>') : '') + '</div>';
      const accounts = state.subscriptions.length > 1 ? '<ul class="feedback-list">' + state.subscriptions.map(row =>
        '<li>' + action('live-account', esc(row.scopes[0].account_id), row.id) + '</li>').join('') + '</ul>' : '';
      return '<div class="feedback-split"><section class="feedback-pane feedback-inbox"><header class="feedback-pane-head"><h2>实时收件箱</h2>' +
        action('live-refresh', '刷新') + action('live-add', '添加接收来源') + '</header><div class="todo-scroll feedback-pane-body">' +
        accounts + inbox + '</div></section><section class="feedback-pane">' + (state.config ? renderConfig() : details) + '</section></div>';
    }

    return { act, configure, refresh, render };
  };
})();
