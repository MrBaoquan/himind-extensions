(function () {
  'use strict';

  window.buildWorkLogLiveInbox = ({
    invoke, esc, action, projects, picker, sourceName, sourceFor, sourceList = () => [], feedbackFor = () => null,
    storedMessages = () => [], messageTime, renderComposer = () => '', onGroupSaved = () => {},
  }) => {
    const call = (operation, fields = {}) => invoke('host.channel.stream.v1', { operation, ...fields });
    const state = { subscriptions: [], inbox: [], failedInboxCount: 0, id: '', message: '', previous: null, config: false, draft: null, rules: [], ruleForm: false, receipt: null, accountSettings: false, accountMentionsSupported: false, accountDirectSupported: false, configKind: '' };
    let inboxLoaded = false;
    let inboxRead;
    let conversationID = '';
    let receiptOpen = '';
    let receiptRequest = 0;
    const connector = 'com.himind.dingtalk-inbox';
    const autoReplyConversation = 'cid5OYDC7QYd+5/UhooPfM8Fw==';
    const venueUploadWorkflow = 'com.himind.workflow.wx-venue-upload';
    const kinds = { group: '群内 @我', direct: '私聊' };
    const statuses = { stopped: '已停用', connecting: '正在连接', listening: '接收中', unavailable: '连接异常，等待重试' };
    const approvals = { pending: '待批准', rejected: '已拒绝', expired: '已过期' };
    const textInput = (label, key, input = '', required = true) =>
      '<label class="field"><span>' + label + '</span><input name="' + key + '" value="' + esc(input) + '" maxlength="512"' +
        (required ? ' required' : '') + '></label>';
    const current = () => state.subscriptions.find(row => row.id === state.id);
    const sameAccount = (scope, account) => scope.account_id === account.account_id &&
      scope.organization_id === account.organization_id;
    const accountMention = subscription => Boolean(subscription?.scopes[0]?.account_mentions);
    const accountDirect = subscription => Boolean(subscription?.scopes[0]?.account_direct);
    const accountWide = subscription => accountMention(subscription) || accountDirect(subscription);
    const activeMentions = scope => state.subscriptions.find(row => row.enabled && accountMention(row) &&
      (!scope || sameAccount(row.scopes[0], scope)));
    const groupName = (id, account = current()?.scopes[0]?.account_id) =>
      sourceName(id) || picker.label('group', account, id, '已登记群聊');
    const personName = (id, index, account = current()?.scopes[0]?.account_id) =>
      picker.label('person', account, id, '已登记人员 ' + (index + 1));
    const material = (request_id, excerpt) => {
      const id = rows().find(row => row.request_id === request_id)?.subscription_id || state.id;
      return call('material', { id, request_id, excerpt }).then(result => ({ ...result, subscription_id: id }));
    };

    function readSource(subscription_id, request_id, mark_read) {
      return call('read_message', { id: subscription_id, request_id, mark_read }).catch(error => {
        // Installed hosts before the desktop inbox reject the new optional field.
        if (String(error).includes('unknown field `mark_read`')) {
          return call('read_message', { id: subscription_id, request_id });
        }
        throw error;
      });
    }

    async function openSource({ subscription_id, request_id }) {
      const request = ++receiptRequest;
      const source = await readSource(subscription_id, request_id, true);
      if (request !== receiptRequest) return;
      state.id = subscription_id;
      state.message = request_id;
      receiptOpen = '';
      conversationID = '';
      const scope = state.subscriptions.find(row => row.id === subscription_id)?.scopes[0];
      state.previous = { ...source.message, kind: source.kind, subscription_id,
        account_id: scope?.account_id || source.account_id,
        organization_id: scope?.organization_id || source.organization_id };
      state.config = false;
      state.accountSettings = false;
      state.ruleForm = false;
      state.receipt = { key: messageKey(state.previous), runs: source.workflow_runs || [] };
    }

    const workflowStates = {
      queued: '已受理', revoked: '授权已撤销或到期', accepted: '微信已接收上传',
      needs_reconciliation: '上传结果待核对', no_run: '没有关联的运行', pending_check: '待核对规则与交付环境',
    };
    const runStates = { queued: '排队中', running: '运行中', succeeded: '已完成', failed: '失败', waiting: '等待处理', canceled: '已取消' };
    const rows = () => {
      const byMessage = new Map();
      for (const group of state.inbox) {
        for (const message of group.messages || []) {
          const key = JSON.stringify([group.organization_id, group.account_id, group.kind, message.conversation_id,
            message.message_id || message.request_id]);
          const previous = byMessage.get(key);
          const candidate = { ...message, kind: group.kind, subscription_id: group.subscription_id,
            account_id: group.account_id, organization_id: group.organization_id };
          if (!previous) byMessage.set(key, candidate);
          else {
            const preferred = (!feedbackFor(previous.request_id) && feedbackFor(message.request_id)) ? candidate : previous;
            byMessage.set(key, {...preferred, response_draft: previous.response_draft || candidate.response_draft});
          }
        }
      }
      return [...byMessage.values()].sort((a, b) => b.received_at - a.received_at);
    };
    const selectedMessage = messages => messages.find(row => row.request_id === state.message) || messages[0];
    const messageKey = row => JSON.stringify([row.subscription_id, row.request_id]);
    const groupIdentity = row => row.organization_id && row.account_id && row.conversation_id && row.message_id
      ? JSON.stringify([row.organization_id, row.account_id, row.conversation_id, row.message_id]) : '';
    function records() {
      const available = rows();
      if (state.previous) {
        const index = available.findIndex(row => row.request_id === state.previous.request_id ||
          (row.kind === state.previous.kind && row.organization_id === state.previous.organization_id &&
            row.account_id === state.previous.account_id && row.conversation_id === state.previous.conversation_id &&
            row.message_id && row.message_id === state.previous.message_id));
        if (index < 0) available.unshift(state.previous);
        else available[index] = { ...available[index], ...state.previous,
          feedback: available[index].feedback,
          response_draft: available[index].response_draft || state.previous.response_draft };
      }
      const stored = new Map(storedMessages().filter(row => !row.private_material && groupIdentity(row))
        .map(row => [groupIdentity(row), row]));
      const linked = new Set();
      const merged = available.map(row => {
        const feedback = feedbackFor(row.request_id) || (row.kind === 'group' && stored.get(groupIdentity(row))) || null;
        if (feedback) linked.add(feedback.id);
        return { ...row, feedback };
      });
      for (const row of storedMessages()) {
        if (linked.has(row.id)) continue;
        merged.push({ request_id: 'stored:' + row.id, kind: row.private_material ? 'direct' : 'group',
          organization_id: row.organization_id, account_id: row.account_id, conversation_id: row.conversation_id, sender_id: row.sender_id,
          feedback: row, text: row.text || '', sender: row.sender, occurred_at_ms: Date.parse(row.occurred_at) || 0 });
      }
      return merged.sort((a, b) => (b.occurred_at_ms || b.received_at * 1000 || 0) - (a.occurred_at_ms || a.received_at * 1000 || 0));
    }
    const titleFor = row => row.feedback?.title || (row.text || '').split('\n')[0].slice(0, 60) || '无文本消息';
    const sourceForRow = row => row.kind === 'direct' ?
      (row.sender || row.feedback?.sender || (row.sender_id && picker.label('person', row.account_id, row.sender_id, '')) || '钉钉私聊') :
      (row.feedback?.conversation || groupName(row.feedback?.conversation_id || row.conversation_id, row.account_id));
    const workStatus = feedback => {
      const result = [];
      if (feedback?.work_item_id) result.push('已转待办');
      if (feedback?.reply?.state === 'sent' || feedback?.reply_state === 'quoted_reply') result.push('已回复');
      if (feedback && window.workLogInboxNeedsReview?.(feedback)) result.push('待转待办');
      if (feedback && window.workLogInboxNeedsReply?.(feedback)) result.push('待审阅回复');
      return result.length ? result : [feedback ? '已整理' : '已接收'];
    };
    const recordMatches = (row, matches) =>
      matches(titleFor(row), row.text, row.sender, kinds[row.kind], sourceForRow(row), ...workStatus(row.feedback));
    const threadKey = row => JSON.stringify([row.organization_id || '', row.account_id || '', row.kind,
      row.conversation_id || (row.kind === 'direct' && row.sender_id) || row.request_id]);
    const rowTime = row => row.occurred_at_ms || row.received_at * 1000 || 0;
    const responseNeedsReview = row => row.response_draft?.auto_send_state !== 'sent' &&
      ['manual_review', 'product_reply', 'prepared_reply', 'draft'].includes(row.response_draft?.state);
    const needsAction = row => responseNeedsReview(row) || row.feedback &&
      (window.workLogInboxNeedsReview(row.feedback) || window.workLogInboxNeedsReply(row.feedback));
    const initials = value => Array.from(value || '').filter(char => char.trim()).slice(0, 2).join('') || '钉';
    const bubbleTime = value => value ? new Date(value).toLocaleTimeString('zh-CN',
      {hour: '2-digit', minute: '2-digit', hour12: false}) : '';

    function renderConversation(matches, queue, filter) {
      const groups = new Map();
      for (const row of records()) {
        const id = threadKey(row);
        if (!groups.has(id)) groups.set(id, []);
        groups.get(id).push(row);
      }
      const actionable = row => filter === 'pending' ? row.feedback && window.workLogInboxNeedsReview(row.feedback) :
        filter === 'replies' ? responseNeedsReview(row) || row.feedback && window.workLogInboxNeedsReply(row.feedback) : needsAction(row);
      const threads = [...groups].filter(([, rows]) => rows.some(row => recordMatches(row, matches)) &&
        (!queue || rows.some(actionable)));
      const selected = threads.find(([id]) => id === conversationID) ||
        threads.find(([, rows]) => rows.some(row => row.request_id === state.message)) || threads[0];
      const activeRows = selected?.[1] || [];
      const latest = activeRows[0];
      const target = activeRows.find(row => row.request_id === state.message) ||
        activeRows.find(row => (!queue || actionable(row)) && recordMatches(row, matches)) ||
        (queue ? activeRows.find(actionable) : latest);
      const unavailable = state.failedInboxCount ? '<p class="todo-empty">部分接收范围读取失败，请刷新重试。</p>' : '';
      const list = threads.length ? '<ul class="support-questions">' + threads.map(([id, rows]) => {
        const recent = rows[0];
        const name = sourceForRow(recent);
        const count = rows.filter(needsAction).length;
        return '<li><button type="button" class="support-question im-conversation-row" data-feedback-action="inbox-conversation" data-value="' +
          esc(id) + '" aria-current="' + String(id === selected[0]) + '">' +
          '<span class="im-avatar" aria-hidden="true">' + esc(initials(name)) + '</span><span class="im-conversation-text">' +
          '<span class="im-conversation-top"><strong>' + esc(name) + '</strong><time>' + esc(messageTime(rowTime(recent))) + '</time></span>' +
          '<span class="im-conversation-bottom"><span>' + esc(titleFor(recent)) + '</span>' +
          (count ? '<span class="im-count" aria-label="' + count + ' 条待处理">' + count + '</span>' : '') + '</span></span>' +
          '</button></li>';
      }).join('') + '</ul>' : '<p class="todo-empty">' +
        (queue ? '没有待处理的会话。' : inboxLoaded ? '没有符合条件的消息。' : '正在读取消息记录…') + '</p>';
      const timeline = '<div class="todo-scroll im-timeline" aria-label="消息时间线">' +
        (latest ? renderMessages(activeRows, target) : '<p class="todo-empty">选择一个会话查看消息。</p>') + '</div>';
      return '<div class="feedback-split im-inbox"><section class="feedback-pane feedback-inbox"><header class="feedback-pane-head"><h2>会话</h2><span class="meta">' +
        threads.length + '</span></header>' +
        '<div class="todo-scroll message-list-pane">' + unavailable + list + '</div></section><section class="feedback-pane">' +
        '<header class="feedback-pane-head im-thread-head"><div><h2>' + esc(latest ? sourceForRow(latest) : '消息时间线') + '</h2>' +
        (latest ? '<span class="meta">' + (latest.kind === 'direct' ? '私聊' : '群内 @我') + ' · ' + activeRows.length + ' 条消息</span>' : '') + '</div>' +
        '</header>' + timeline + '</section></div>';
    }

    function renderMessages(rows, target) {
      let previousDay;
      return rows.slice().reverse().map(row => {
        const time = rowTime(row);
        const day = time ? new Date(time).toLocaleDateString('sv-SE') : '时间未知';
        const separator = day !== previousDay ? '<div class="im-day"><span>' + esc(day) + '</span></div>' : '';
        previousDay = day;
        const feedback = row.feedback;
        const subscription = state.subscriptions.find(item => item.id === row.subscription_id);
        const content = row.subscription_id ? row.text : feedback?.text;
        const person = row.sender || feedback?.sender || (row.kind === 'direct' ? sourceForRow(row) : '钉钉群消息');
        const selected = target === row;
        const primaryActions = (feedback?.work_item_id ? action('linked-item', '查看工作项', feedback.work_item_id) : '') +
          (feedback && window.workLogInboxNeedsReview(feedback) ? action('review-pending', '转为待办', feedback.id, 'primary') : '') +
          (feedback && window.workLogInboxNeedsReply(feedback) ? action('review-reply', '审阅回复', feedback.id,
            window.workLogInboxNeedsReview(feedback) ? '' : 'primary') : '') +
          (row.kind === 'group' && row.subscription_id && !feedback && !accountMention(subscription) && sourceFor?.(row.conversation_id) ?
            action('stream-stage', '整理这条消息', row.request_id, 'primary') : '');
        const secondaryActions =
          (row.kind === 'group' && row.subscription_id ? action('live-message', '执行回执', row.request_id, 'subtle') : '') +
          (feedback?.original_url ? action('original', '打开钉钉原文', feedback.original_url, 'subtle') : '') +
          (!row.subscription_id && feedback?.stream_origin ? action('stream-source', '查看接收原文', feedback.id, 'subtle') : '');
        const privateForm = selected && row.kind === 'direct' && row.subscription_id && !feedback?.work_item_id ?
          '<details class="message-private"><summary>提取到待办</summary><form class="feedback-form" data-feedback-form="private-material">' +
          '<label class="field feedback-wide"><span>仅复制项目所需的原文摘录</span><textarea name="excerpt" rows="3" maxlength="600" required></textarea></label>' +
          '<input type="hidden" name="request_id" value="' + esc(row.request_id) + '">' +
          '<button class="btn" type="submit">用这段摘录创建待办草稿</button></form></details>' : '';
        const reply = feedback?.reply?.state === 'sent' && feedback.reply.text ?
          '<div class="im-sent"><span class="meta">已发送的引用回复</span><p class="feedback-text">' + esc(feedback.reply.text) + '</p></div>' :
          (feedback?.reply_excerpt && feedback.reply_state === 'quoted_reply' ?
            '<blockquote class="message-quote">' + esc(feedback.reply_excerpt) + '</blockquote>' : '');
        const draft = row.response_draft;
        const autoSendLabel = {sending:'正在自动回复', sent:'已自动回复',
          unknown:'发送结果待核对', rejected:'自动回复已拦截'}[draft?.auto_send_state];
        const draftLabel = autoSendLabel || {generating:'正在拟稿', needs_reconciliation:'拟稿结果待核对',
          draft:'闲聊回复草稿', product_reply:'产品回复草稿', prepared_reply:'低风险回复草稿',
          work_suggestion:'待确认的工作建议', manual_review:'待人工处理'}[draft?.state];
        const context = draft?.quote_used ? ['引用消息'] : [];
        if (draft?.context_count) context.push(draft.context_count + ' 条同会话前文');
        const draftHtml = draftLabel ? '<section class="im-sent" aria-label="' + draftLabel + '">' +
          '<strong>' + draftLabel + '</strong>' +
          (draft.text ? '<p class="feedback-text">' + esc(draft.text) + '</p>' : '') +
          (draft.suggestion ? '<p class="feedback-text">' + esc(draft.suggestion) + '</p>' : '') +
          (draft.auto_send_receipt_id ? '<p class="meta">钉钉送达回执 · ' + esc(draft.auto_send_receipt_id) + '</p>' : '') +
          (draft.reason ? '<p class="meta">' + esc(draft.reason) + '</p>' : '') +
          (draft.state === 'draft' ? '<p class="meta">上下文 · ' + esc(context.length ? context.join('、') : '仅当前消息') +
            (draft.context_unavailable ? ' · 前文读取失败' : '') + '</p>' : '') +
          (draft.reference_url ? action('original', '查看核准依据', draft.reference_url, 'subtle') : '') + '</section>' : '';
        const statuses = workStatus(feedback).filter(label => label !== '已接收');
        return separator + '<article class="im-message" data-thread-message="' + esc(row.request_id) + '"' +
          (selected ? ' data-inbox-target' : '') + '><span class="im-avatar im-person-avatar" aria-hidden="true">' + esc(initials(person)) + '</span>' +
          '<div class="im-message-main"><div class="im-message-meta"><strong>' + esc(person) +
          '</strong><span class="meta">' + esc(bubbleTime(time)) + '</span></div>' +
          '<button class="im-bubble feedback-text" type="button" data-feedback-action="inbox-message" data-value="' +
          esc(row.request_id) + '" aria-pressed="' + String(selected) + '">' +
          esc(content || (feedback?.private_material ? '私聊原文保存在会话中。' : '无文本消息')) + '</button>' +
          (statuses.length ? '<div class="im-message-status">' + statuses.map(label => '<span>' + esc(label) + '</span>').join('') + '</div>' : '') +
          (selected && (primaryActions || secondaryActions) ? '<div class="im-message-actions">' + primaryActions +
            (secondaryActions ? '<details class="im-message-more"><summary class="btn subtle">更多</summary><div>' + secondaryActions + '</div></details>' : '') + '</div>' : '') +
          privateForm + reply + draftHtml +
          (selected && receiptOpen === row.request_id && row.kind === 'group' && row.subscription_id ?
            '<section data-live-receipt>' + renderRuns(row) + '</section>' : '') +
          renderComposer(feedback) + '</div></article>';
      }).join('');
    }
    const response = window.buildWorkLogResponseRules?.({ invoke, esc, action,
      replay: (replay_id, step) => call('draft_replay', {replay_id, step}),
      canReplay: () => state.draftReplaySupported,
      readAutoSendAuthorization: (entry, pilot) => call('action_status', { id: entry.subscriptionId,
        conversation_id: entry.scope.conversation_id, parent_capability: pilot ? 'work-log.feedback.response.pilot-send' : 'work-log.feedback.response.send',
        reply_capability: 'dingtalk.feedback.reply' }),
      refreshAgentState: () => readSubscriptions(true),
      configureAutoSend: (entry, enabled, pilot) => call('action_configure', { id: entry.subscriptionId,
        conversation_id: entry.scope.conversation_id, parent_capability: pilot ? 'work-log.feedback.response.pilot-send' : 'work-log.feedback.response.send',
        reply_capability: 'dingtalk.feedback.reply', enabled }),
      routeOptions: () => {
        const options = [];
        for (const subscription of state.subscriptions) {
          for (const scope of subscription.scopes || []) {
            if (scope.account_mentions) {
              for (const group of sourceList().filter(item => (item.group_audience || item.conversation_id === autoReplyConversation) &&
                sameAccount(item, scope))) {
                options.push({
                  key: JSON.stringify([scope.organization_id, scope.account_id, 'group', group.conversation_id]),
                  label: kinds.group + ' · ' + groupName(group.conversation_id, scope.account_id) +
                    ' · ' + picker.label('account', scope.account_id, scope.account_id, '钉钉账号'),
                  senderIds: [], accountMentions: true, subscriptionId: subscription.id,
                  product: group.product, version: group.product_version,
                  live: subscription.enabled, receiving: subscription.enabled && subscription.status === 'listening',
                  pilotSendSupported: !!group.group_audience,
                  legacySendSupported: group.conversation_id === autoReplyConversation,
                  scope: { kind: 'group', organization_id: scope.organization_id, account_id: scope.account_id,
                    conversation_id: group.conversation_id },
                });
              }
            }
            options.push(...(scope.routes || []).map((route, index) => {
              const conversation = scope.kind === 'group' ? groupName(route.conversation_id, scope.account_id) :
                personName(route.sender_ids[0], index, scope.account_id);
              const group = scope.kind === 'group' ? sourceFor?.(route.conversation_id) : null;
              return {
                key: JSON.stringify([scope.organization_id, scope.account_id, scope.kind, route.conversation_id]),
                label: kinds[scope.kind] + ' · ' + conversation, senderIds: route.sender_ids,
                accountMentions: false, subscriptionId: subscription.id,
                product: group?.product, version: group?.product_version,
                live: subscription.enabled && subscription.reply_drafts,
                scope: { kind: scope.kind, organization_id: scope.organization_id, account_id: scope.account_id,
                  conversation_id: route.conversation_id },
              };
            }));
          }
        }
        const byScope = new Map();
        for (const entry of options) {
          if (!byScope.get(entry.key)?.accountMentions || entry.accountMentions) {
            byScope.set(entry.key, entry);
          }
        }
        return [...byScope.values()];
      },
    });

    async function readRuns() {
      const request = ++receiptRequest;
      const selected = selectedMessage(records());
      if (selected?.kind !== 'group' || !selected.subscription_id) {
        state.receipt = null;
        return;
      }
      const key = messageKey(selected);
      try {
        const result = await readSource(selected.subscription_id, selected.request_id, true);
        if (request === receiptRequest) state.receipt = { key, runs: result.workflow_runs || [] };
      } catch {
        if (request === receiptRequest) state.receipt = { key, error: true };
      }
    }

    function refresh({ settings = false } = {}) {
      if (settings) return readSubscriptions(true);
      inboxRead ??= readSubscriptions(false).finally(() => { inboxRead = null; });
      return inboxRead;
    }

    async function readSubscriptions(settings) {
      const response = await call('list');
      state.replyDraftsSupported = response.reply_drafts_supported === true;
      state.draftReplaySupported = response.draft_replay_supported === true;
      state.accountMentionsSupported = response.account_mentions_supported === true;
      state.accountDirectSupported = response.account_direct_supported === true;
      state.subscriptions = (response.subscriptions || []).filter(row => row.connector_id === connector);
      state.id = current()?.id || state.subscriptions[0]?.id || '';
      if (!state.id && state.subscriptions.length === 0) state.config = true;
      if (settings) {
        const id = state.id;
        const rules = id ? await call('workflow_list', { id }).catch(() => null) : { rules: [] };
        if (state.id === id) state.rules = rules ? rules.rules || [] : null;
        return;
      }
      const inboxes = await Promise.allSettled(state.subscriptions.map(async subscription => {
        const inbox = await call('inbox', { id: subscription.id });
        const { organization_id, account_id } = subscription.scopes[0];
        return (inbox.inbox || []).map(group => ({ ...group, subscription_id: subscription.id, organization_id, account_id }));
      }));
      state.failedInboxCount = inboxes.filter(result => result.status === 'rejected').length;
      state.inbox = inboxes.flatMap(result => result.status === 'fulfilled' ? result.value : []);
      inboxLoaded = true;
    }

    function selectMessage(value) {
      state.message = value;
      receiptOpen = value;
      return readRuns();
    }

    function focusMessage(value) {
      const row = records().find(row => row.request_id === value);
      if (!row) return;
      conversationID = threadKey(row);
      state.message = value;
      receiptOpen = '';
      if (row.subscription_id) {
        void readSource(row.subscription_id, row.request_id, true).catch(() => {});
      }
    }

    function selectConversation(id) {
      conversationID = id;
      state.message = '';
      receiptOpen = '';
    }

    function focusFeedback(id) {
      const row = records().find(row => row.feedback?.id === id);
      if (row) {
        conversationID = threadKey(row);
        state.message = row.request_id;
      }
    }

    async function configure(form) {
      const draft = state.draft;
      const kind = form.elements.kind.value;
      let conversation_id = kind === 'group' ? form.elements.conversation_id.value : '';
      const savedGroup = kind === 'group' ? sourceFor?.(conversation_id) : null;
      const knownAccount = savedGroup?.account_id && savedGroup.organization_id ? savedGroup : null;
      const { organization_id, account_id } = form.dingtalkAccount || knownAccount || draft || await picker.lookup({ kind: 'account' });
      if (draft && (draft.account_id !== account_id || draft.organization_id !== organization_id)) {
        throw new Error('此接收范围属于其他钉钉账号。请切换到对应账号后编辑。');
      }
      let peer_id;
      const people = picker.selectedPeople(form.querySelector('[data-dingtalk-picker="person"]'));
      let sender_ids = people.map(person => person.id);
      if (kind === 'group') {
        if (!conversation_id) throw new Error('请选择钉钉群聊。');
        const mode = form.elements.group_audience.value;
        const scope = { organization_id, account_id, conversation_id };
        if (activeMentions(scope)) {
          if (mode === 'selected' && !sender_ids.length) throw new Error('请加入至少一位成员。');
          const source = await invoke('work-log.feedback.source.save', { operation: 'group_audience', source: {
            ...scope, label: form.elements.conversation_id.selectedOptions[0].textContent,
            group_audience: { mode, ...(mode === 'selected' ? { sender_ids } : {}) },
          } });
          onGroupSaved(source);
          state.draft = null;
          state.config = false;
          if (response) await response.open({ kind, ...scope });
          return '群聊范围已保存，正在使用账号的群 @ 接收。';
        }
        if (mode === 'all') throw new Error('请先在「账号接收」开启当前钉钉账号的群内 @我。');
      }
      if (kind === 'direct' && people.length) {
        peer_id = people[0].peer_id;
        const direct = await picker.lookup({ kind: 'direct', peer_id });
        if (direct.account_id !== account_id || direct.organization_id !== organization_id) {
          throw new Error('当前钉钉账号已变更，请重新打开设置。');
        }
        conversation_id = direct.conversation_id;
      }
      if (!people.length && kind === draft?.kind) {
        if (kind === 'direct') {
          peer_id = draft.peer_id;
          conversation_id = draft.routes[0]?.conversation_id || '';
        }
        sender_ids = draft.routes.find(route => route.conversation_id === conversation_id)?.sender_ids || [];
      }
      if (!conversation_id) throw new Error(kind === 'group' ? '请选择钉钉群聊。' : '请选择私聊联系人。');
      if (!sender_ids.length) throw new Error('请搜索并加入至少一位允许接收的人员。');
      const pending = {
        version: 1, kind, organization_id, account_id, routes: [{ conversation_id, sender_ids }],
      };
      if (kind === 'direct') pending.peer_id = peer_id;
      const prior = state.subscriptions.find(row => !accountWide(row) && sameAccount(row.scopes[0], pending));
      const scopes = (prior?.scopes || []).filter(scope => scope.kind !== pending.kind ||
        (pending.kind === 'direct' && scope.peer_id !== pending.peer_id));
      if (pending.kind === 'group') {
        const original = prior?.scopes.find(scope => scope.kind === 'group');
        pending.routes.push(...(original?.routes || []).filter(route => route.conversation_id !== pending.routes[0].conversation_id));
      }
      scopes.push(pending);
      const configured = await call('configure', { connector_id: connector, scopes, ...(state.replyDraftsSupported ?
        {reply_drafts: true, organizer: 'work-log.feedback.stream.organize'} : {}) });
      state.id = configured.id;
      state.draft = null;
      state.config = false;
      await refresh({ settings: true });
      return '已提交接收范围审批。批准后可启用。';
    }

    async function act(name, value) {
      if (response) response.state.open = false;
      if (name === 'live-account-settings' || name === 'live-account-close') {
        state.accountSettings = name === 'live-account-settings';
        state.config = false;
        state.ruleForm = false;
        return '';
      }
      if (name === 'live-account-mentions-on' || name === 'live-account-direct-on') {
        const direct = name === 'live-account-direct-on';
        const selected = value && state.subscriptions.find(row => row.id === value)?.scopes[0];
        const isRequestedKind = direct ? accountDirect : accountMention;
        const registered = selected && state.subscriptions.find(row =>
          isRequestedKind(row) && sameAccount(row.scopes[0], selected));
        const account = registered?.scopes[0] || await picker.lookup({ kind: 'account' });
        if (!account) throw new Error('请重新选择钉钉账号。');
        if (selected && !sameAccount(selected, account)) throw new Error('请先登录该钉钉账号。');
        if (direct && !registered && account.account_direct_available !== true) {
          throw new Error('当前钉钉 CLI 未提供全部私聊事件。请更新到 1.0.71 或更新版本。');
        }
        const existing = registered || state.subscriptions.find(row =>
          isRequestedKind(row) && sameAccount(row.scopes[0], account));
        if (existing?.approval === 'approved') {
          await call('enable', { id: existing.id });
        } else {
          const configured = await call('configure', { connector_id: connector, organizer: 'work-log.feedback.stream.organize',
            scopes: [{ version: 1, kind: direct ? 'direct' : 'group',
              [direct ? 'account_direct' : 'account_mentions']: true, organization_id: account.organization_id,
              account_id: account.account_id, routes: [] }] });
          state.id = configured.id;
          state.config = false;
          await refresh({ settings: true });
          return '已提交接收及本地整理审批，批准后在此启用。';
        }
        state.id = existing.id;
        await refresh({ settings: true });
        return '已启用实时接收和后台整理。';
      }
      if (name === 'live-account-mentions-off' || name === 'live-account-direct-off') {
        await call('disable', { id: value });
        await refresh({ settings: true });
        return '已停用接收并撤销接收授权。再次开启时需要申请审批。';
      }
      if (name !== 'live-refresh' && name !== 'live-account') state.accountSettings = false;
      switch (name) {
        case 'live-private-config': {
          const reference = current()?.scopes[0];
          const scoped = reference && state.subscriptions.find(row =>
            !accountWide(row) && sameAccount(row.scopes[0], reference));
          state.draft = scoped?.scopes.find(scope => scope.kind === 'direct') || null;
          state.config = true;
          state.configKind = 'direct';
          state.ruleForm = false;
          return '';
        }
        case 'live-response':
          state.config = false;
          state.ruleForm = false;
          await response.open(selectedMessage(rows()));
          return '';
        case 'live-response-close':
          return '';
        case 'live-add':
        case 'live-edit-group':
          state.config = true;
          state.ruleForm = false;
          state.draft = null;
          state.configKind = 'group';
          state.configGroup = value || '';
          return '';
        case 'live-config-close':
          state.config = false;
          state.draft = null;
          state.ruleForm = false;
          return '';
        case 'live-edit':
          state.config = true;
          state.ruleForm = false;
          state.draft = current()?.scopes.find(scope => scope.kind === 'group') || current()?.scopes[0] || null;
          state.configKind = '';
          state.configGroup = '';
          return '';
        case 'live-rule':
          state.ruleForm = !state.ruleForm;
          state.config = false;
          return '';
        case 'live-rule-enable':
        case 'live-rule-disable':
          await call('workflow_change', { id: state.id, rule_id: value, enable: name === 'live-rule-enable' });
          break;
        case 'live-account':
          state.id = value;
          state.message = '';
          state.previous = null;
          state.config = false;
          state.ruleForm = false;
          break;
        case 'live-enable':
          await call('enable', { id: state.id });
          break;
        case 'live-disable':
          await call('disable', { id: state.id });
          break;
      }
      await refresh({ settings: true });
      return name === 'live-enable' ? '已启用实时接收。' : name === 'live-disable' ? '已撤销实时接收。' : '';
    }

    async function configureWorkflow(fields) {
      const value = name => String(fields.get(name) || '').trim();
      if (!fields.getAll('sender_ids').length) throw new Error('请至少选择一位允许请求上传的人员。');
      await call('workflow_configure', { id: state.id, rule: {
        conversation_id: value('conversation_id'), sender_ids: fields.getAll('sender_ids'),
        execute_command: value('execute_command'), status_command: value('status_command'),
        valid_until_ms: value('days') ? Date.now() + Number(value('days')) * 86400000 : null,
        project_id: value('project_id'), workspace_id: value('workspace_id'), git_ref: value('git_ref'),
        workflow_id: venueUploadWorkflow,
        input: {
          app_id: value('app_id'), version: value('version'), venue: value('venue'), environment: 'development',
          upload_channel: 'ci', install_mode: 'npm_ci', require_ci_installed: true,
          credential_handles: { private_key_path: value('credential') },
          test_backend: {
            runtime_artifact: value('runtime_artifact'), expected_url: value('expected_url'), production_url: value('production_url'),
          },
        },
      } });
      state.ruleForm = false;
      await refresh({ settings: true });
    }

    const workspaceOptions = projectId => '<option value="">选择登记目录</option>' +
      (projects().find(project => project.id === projectId)?.paths || []).filter(path => path.workspace_id)
        .map(path => '<option value="' + esc(path.workspace_id) + '">' + esc(path.path) + '</option>').join('');

    const groupRoutes = () => current()?.scopes.find(scope => scope.kind === 'group')?.routes || [];
    const senderOptions = (id, selected = '') => (groupRoutes().find(route => route.conversation_id === id)?.sender_ids || [])
      .map((sender, index) => '<label><input type="checkbox" name="sender_ids" value="' + esc(sender) + '"' +
        (sender === selected ? ' checked' : '') + '> ' + esc(personName(sender, index)) + '</label>').join(' ');

    function renderWorkflowForm(selected) {
      const routes = groupRoutes();
      const initial = selected?.kind === 'group' && routes.some(route => route.conversation_id === selected.conversation_id)
        ? selected.conversation_id : routes[0]?.conversation_id;
      return '<header class="feedback-pane-head"><h2>展馆预约小程序上传 · 测试规则</h2>' + action('live-rule', '关闭') +
        '<button class="btn primary" type="submit" form="stream-workflow-rule">提交规则审批</button></header>' +
        '<div class="todo-scroll feedback-pane-body"><form id="stream-workflow-rule" class="feedback-form" data-feedback-form="stream-workflow">' +
        '<label class="field"><span>钉钉群聊</span><select name="conversation_id" required>' +
        routes.map(route => '<option value="' + esc(route.conversation_id) + '"' +
          (route.conversation_id === initial ? ' selected' : '') + '>' + esc(groupName(route.conversation_id)) + '</option>').join('') +
        '</select></label><fieldset class="feedback-wide"><legend>允许请求上传的人员</legend><div data-workflow-senders>' +
        senderOptions(initial, selected?.sender_id) + '</div></fieldset>' +
        textInput('执行口令（选填）', 'execute_command', '', false) + textInput('查询口令（选填）', 'status_command', '', false) +
        '<label class="field"><span>有效期（天，选填）</span><input name="days" type="number" min="1" step="1"></label>' +
        '<label class="field"><span>Agent 项目</span><select name="project_id" required><option value="">选择项目</option>' +
        projects().map(project => '<option value="' + esc(project.id) + '">' + esc(project.name) + '</option>').join('') + '</select></label>' +
        '<label class="field"><span>登记目录</span><select name="workspace_id" required>' + workspaceOptions('') + '</select></label>' +
        '<details class="feedback-wide"><summary>交付配置（项目维护人）</summary><div class="feedback-form">' +
        textInput('可信 Git 分支', 'git_ref') + textInput('展馆配置', 'venue', 'szsng') + textInput('测试小程序 AppID', 'app_id') +
        textInput('交付版本', 'version') + textInput('CI 凭据句柄', 'credential') +
        textInput('产物中的运行时代码或配置', 'runtime_artifact') +
        textInput('测试后端 HTTPS 地址', 'expected_url') + textInput('生产后端 HTTPS 地址', 'production_url') + '</div></details>' +
        '</form><p class="meta">审批会显示可信分支及当前提交。发送者可以用日常语言请求上传或查询进度。</p></div>';
    }

    function renderRules() {
      if (!state.rules) return '<p class="meta">触发规则读取失败，请刷新重试。</p>';
      if (!state.rules.length) return '';
      return '<section class="support-knowledge"><h3>会话 Workflow 规则</h3><ul class="feedback-list">' +
        state.rules.map(rule => '<li><div><strong>' + esc(rule.contract.execute_command || '微信测试 CI') + '</strong><p class="meta">' +
          esc([rule.active ? '已启用' : approvals[rule.approval] || '已停用', groupName(rule.contract.conversation_id),
            rule.contract.target.workflow_id, rule.contract.target.workflow_version, rule.contract.target.input?.version].filter(Boolean).join(' · ')) + '</p></div>' +
          (rule.active ? action('live-rule-disable', '撤销规则', rule.id) :
            rule.approval === 'approved' ? action('live-rule-enable', '启用规则', rule.id, 'primary') : '') + '</li>').join('') +
        '</ul></section>';
    }

    function renderRuns(selected) {
      const receipt = state.receipt;
      if (receipt?.key !== messageKey(selected)) return '';
      if (receipt.error) return '<p class="meta">执行回执读取失败，请刷新重试。</p>';
      if (!receipt.runs.length) return '';
      return '<section class="support-knowledge"><h3>Workflow 回执</h3><ul class="feedback-list">' + receipt.runs.map(run => {
        const target = run.target;
        return '<li><div><strong>' + esc(workflowStates[run.state] || run.state) + '</strong>' +
          '<p class="meta">' + esc([runStates[run.run_status], target.workflow_id, target.workflow_version, target.input?.version, target.input?.environment,
            target.input?.app_id, target.commit].filter(Boolean).join(' · ')) + '</p>' +
          (run.run_id ? '<p class="meta">运行 ' + esc(run.run_id) + '</p>' : '') +
          (run.receipt?.experience_access === 'unverified' ? '<p class="meta">体验访问待验收</p>' : '') + '</div></li>';
      }).join('') + '</ul></section>';
    }

    function updateConfig(form, resetAudience = false) {
      const group = form.elements.kind.value === 'group';
      const selection = form.elements.conversation_id;
      const id = selection.value;
      const people = form.querySelector('[data-dingtalk-picker="person"]');
      const source = group ? sourceFor?.(id) : null;
      const account = form.dingtalkAccount || (source?.account_id && source.organization_id ? source : null)
        || state.draft || current()?.scopes[0];
      const mentions = activeMentions(account);
      const audience = source?.group_audience;
      if (resetAudience) {
        const previous = state.draft?.routes.find(route => route.conversation_id === id);
        form.elements.group_audience.value = audience?.mode || (previous ? 'selected' : 'all');
        picker.clearPeople(people);
        picker.setPeople(people, (audience?.sender_ids || previous?.sender_ids || [])
          .map((sender, index) => ({ id: sender, name: personName(sender, index, account?.account_id) })));
      }
      const all = group && form.elements.group_audience.value === 'all';
      selection.required = group;
      form.querySelector('[data-live-group]').hidden = !group;
      form.querySelector('[data-live-audience]').hidden = !group || !id;
      form.querySelector('[data-live-people]').hidden = group && (!id || all);
      form.querySelector('[data-live-needs-account]').hidden = !all || !id || Boolean(mentions);
      const submit = form.closest('.feedback-pane').querySelector('[form="feedback-live-config"]');
      submit.textContent = group && mentions ? '保存并设置规则' : '申请接收审批';
      submit.hidden = group && (!id || (all && !mentions));
    }

    function renderConfig() {
      const draft = state.draft;
      const group = (draft?.kind || state.configKind) !== 'direct';
      const reference = draft || current()?.scopes[0];
      const account = reference ? picker.label('account', reference.account_id, reference.account_id, '已登记钉钉账号') : '';
      const initial = state.configGroup || draft?.routes[0]?.conversation_id;
      const configured = sourceList().filter(entry => entry.account_id && entry.organization_id &&
        (!reference || !draft || sameAccount(reference, entry)))
        .map(entry => ({ id: entry.conversation_id, name: groupName(entry.conversation_id, entry.account_id) }));
      const legacy = draft?.kind === 'group' ? draft.routes.map(entry => ({
        id: entry.conversation_id, name: groupName(entry.conversation_id, draft.account_id),
      })) : [];
      const groupChoices = [...new Map([...legacy, ...configured].map(entry => [entry.id, entry])).values()];
      if (initial) groupChoices.sort((a, b) => Number(b.id === initial) - Number(a.id === initial));
      return '<header class="feedback-pane-head"><h2>' + (state.configGroup ? '群聊范围' : '设置会话') + '</h2>' +
        action('live-config-close', '取消') +
        '<button class="btn primary" type="submit" form="feedback-live-config">保存</button></header>' +
        '<div class="todo-scroll feedback-pane-body live-settings-body"><form id="feedback-live-config" class="live-config-form" data-feedback-form="live-config">' +
        '<div class="live-config-intro"><label class="field"><span>会话类型</span><select name="kind"><option value="group">群内 @我</option>' +
        '<option value="direct"' + (group ? '' : ' selected') + '>指定私聊</option></select></label>' +
        '<p class="meta" data-picker-account>' + esc(account || '当前登录的钉钉账号') + '</p></div>' +
        '<div data-live-group' + (group ? '' : ' hidden') + '>' + picker.render('group', groupChoices, group, { optionalSearch: true }) + '</div>' +
        '<fieldset class="live-audience" data-live-audience hidden><legend>适用成员</legend><div class="live-audience-options">' +
        '<label><input type="radio" name="group_audience" value="all" checked><span><strong>所有成员</strong><small>群内任何成员 @你 时适用</small></span></label>' +
        '<label><input type="radio" name="group_audience" value="selected"><span><strong>指定成员</strong><small>仅所选成员 @你 时适用</small></span></label>' +
        '</div></fieldset><div data-live-people hidden>' + picker.render('person') + '</div>' +
        '<div class="live-account-required" data-live-needs-account hidden><p class="meta">开启钉钉账号的群内 @我接收后，可使用所有成员范围。</p>' +
        action('live-account-settings', '打开账号接收') + '</div></form></div>';
    }

    function renderAccountSettings() {
      const connection = current();
      const scope = connection?.scopes[0];
      const mentions = scope && state.subscriptions.find(row => accountMention(row) && sameAccount(row.scopes[0], scope));
      const direct = scope && state.subscriptions.find(row => accountDirect(row) && sameAccount(row.scopes[0], scope));
      const contacts = scope && state.subscriptions.find(row => !accountWide(row) && sameAccount(row.scopes[0], scope))
        ?.scopes.filter(entry => entry.kind === 'direct');
      const label = scope ? picker.label('account', scope.account_id, scope.account_id, '已登记钉钉账号') : '当前登录的钉钉账号';
      const control = (record, type, title, supported) => !supported ? '<p class="meta">需要支持账号接收的 Agent。</p>' :
        record?.enabled ? action('live-account-' + type + '-off', '停用' + title, record.id) :
        record?.approval === 'pending' ? '<p class="meta">请在 Agent 待处理中批准，然后刷新此处。</p>' :
        action('live-account-' + type + '-on', (record?.approval === 'approved' ? '启用' : '申请开启') + title, connection?.id || '', 'primary');
      const subscriptionStatus = record => record?.enabled ? statuses[record.status] || '已启用' : approvals[record?.approval] || '已停用';
      return '<header class="feedback-pane-head"><h2>钉钉账号接收</h2>' + action('live-account-close', '返回') +
        '</header><div class="todo-scroll feedback-pane-body"><p class="meta">' + esc(label) +
        '</p><section class="support-knowledge"><h3>群内 @我</h3><p class="meta">' +
        esc(subscriptionStatus(mentions)) +
        '</p><p>Agent 后台接收此账号收到的群内 @。工作建议会进入待整理，确认后才成为工作项。</p>' +
        control(mentions, 'mentions', '群 @', state.accountMentionsSupported) +
        '</section><section class="support-knowledge"><h3>全部私聊</h3><p class="meta">' + esc(subscriptionStatus(direct)) +
        '</p><p>需要钉钉 CLI 1.0.71 或更新版本。原文留在个人收件箱。</p>' +
        control(direct, 'direct', '私聊', state.accountDirectSupported) +
        (contacts?.length ? '<p class="meta">已登记 ' + contacts.length + ' 位联系人。</p>' : '') +
        action('live-private-config', '设置指定私聊') + '</section></div>';
    }

    function settingsRoute() {
      if (state.accountSettings) return JSON.stringify(['live-account-settings', '']);
      if (response?.state.open) return JSON.stringify(['live-response', '']);
      const connection = current();
      if (connection && !accountWide(connection)) return JSON.stringify(['live-account', connection.id]);
      return JSON.stringify(['live-config-close', '']);
    }

    function render({ settings = false, matches = () => true, queue = false, filter = '' } = {}) {
      if (!settings) return renderConversation(matches, queue, filter);
      const connection = current();
      const selected = selectedMessage(rows());
      const selectedRoute = settingsRoute();
      const routeOption = (name, value, label) => {
        const route = JSON.stringify([name, value]);
        return '<option value="' + esc(route) + '"' + (route === selectedRoute ? ' selected' : '') + '>' +
          esc(label) + '</option>';
      };
      const command = !accountWide(connection) && (connection?.enabled ? action('live-disable', '撤销接收') :
        connection?.approval === 'approved' ? action('live-enable', '启用接收', '', 'primary') : '');
      const accounts = state.subscriptions.filter(row => !accountWide(row)).map(row =>
        routeOption('live-account', row.id,
          picker.label('account', row.scopes[0].account_id, row.scopes[0].account_id, '钉钉账号'))).join('');
      const configuredGroups = sourceList().filter(group => group.group_audience || group.conversation_id === autoReplyConversation);
      const savedGroups = configuredGroups.length ? '<ul class="live-saved-groups">' + configuredGroups.map(group =>
        '<li><div><strong>' + esc(groupName(group.conversation_id, group.account_id)) + '</strong><small>' +
        (group.group_audience?.mode === 'selected' ? '指定成员' : '所有成员') +
        (activeMentions(group) ? ' · 群内 @我' : ' · 账号未启用群 @接收') + '</small></div>' +
        action('live-edit-group', '编辑范围', group.conversation_id) + '</li>').join('') + '</ul>' :
        '<p class="meta">添加群聊，设置哪些成员 @你 时适用会话规则。</p>';
      return '<div class="feedback-split live-settings live-settings-single">' +
        '<label class="live-settings-picker"><span>接收与策略</span><select data-live-settings-route="true" aria-label="接收与策略">' +
        '<optgroup label="接收">' + routeOption('live-config-close', '', '指定会话') +
        routeOption('live-account-settings', '', '账号接收') + accounts + '</optgroup>' +
        (response ? '<optgroup label="策略">' + routeOption('live-response', '', '会话应答规则') + '</optgroup>' : '') +
        '</select></label><section class="feedback-pane">' +
        (state.accountSettings ? renderAccountSettings() : response?.state.open ? response.render() :
          state.config ? renderConfig() : state.ruleForm ? renderWorkflowForm(selected) :
            '<header class="feedback-pane-head"><h2>指定会话</h2>' + (command || '') +
            (connection && !accountWide(connection) ? action('live-edit', '编辑接收审批') : '') +
            (connection?.enabled && groupRoutes().length ? action('live-rule', '配置消息触发工作流') : '') +
            action('live-add', '添加会话', '', 'primary') +
            '</header><div class="todo-scroll feedback-pane-body">' +
            savedGroups + (!accountWide(connection) && connection ? '<p class="meta">' + esc(connection.enabled ?
              statuses[connection.status] || '已启用' : approvals[connection.approval] || '已停用') + '</p>' : '') +
            renderRules() + '</div>') +
        '</section></div>';
    }

    return { act, configure, updateConfig, refresh, render, material, openSource, configureWorkflow, workspaceOptions, senderOptions, response, settingsRoute,
      selectMessage, focusMessage, selectConversation, focusFeedback, selectedReceipt: id => {
        const selected = records().find(row => row.request_id === id);
        return selected?.kind === 'group' ? renderRuns(selected) : '';
      } };
  };
})();
