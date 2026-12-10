(function () {
  'use strict';

  window.buildWorkLogResponseRules = ({ invoke, esc, action, routeOptions, replay, canReplay,
    readAutoSendAuthorization, refreshAgentState, configureAutoSend }) => {
    const blank = () => ({ revision: 0, product: '', version: '', product_answer: false, small_talk: false,
      small_talk_auto_send: false, autonomous: false, autonomous_send: false, fallback_small_talk: false, rules: [] });
    const state = { open: false, scopes: [], route: '', policy: blank(), text: '', result: null, autoSendAuthorization: null, savedAutoSend: false, savedAutonomous: false };
    const decisionState = { settings: null, catalog: null, result: null, error: '' };
    const steps = [
      { id: 'direct_first', label: '试跑私聊第一轮' },
      { id: 'direct_second', label: '试跑私聊第二轮' },
      { id: 'group_mention', label: '试跑群内 @' },
    ];
    const replayState = { id: '', rows: [], cursor: 0 };
    const call = (operation, fields) => invoke('work-log.feedback.response.' + operation, fields);
    const route = () => state.scopes.find(entry => entry.key === state.route);
    const input = (label, name, value, limit) => '<label class="field"><span>' + label + '</span><input name="' +
      name + '" value="' + esc(value || '') + '" maxlength="' + limit + '"></label>';

    async function loadDecision() {
      decisionState.error = '';
      try {
        decisionState.settings = await invoke('work-log.feedback.decision.get', {});
        decisionState.catalog = await invoke('work-log.feedback.decision.models', {});
        decisionState.error = '';
      } catch (error) {
        decisionState.error = String(error?.message || error || '决策模型目录不可用');
      }
    }

    function decisionValue(service, model) {
      return service ? JSON.stringify({ service, model: model || '' }) : '';
    }

    function decisionGroups() {
      const groups = [];
      for (const service of decisionState.catalog?.services || []) {
        const models = (service.models || []).filter(Boolean);
        if (!models.length) continue;
        groups.push({
          label: service.name || service.id,
          options: models.map(model => ({ value: decisionValue(service.id, model), label: model })),
        });
      }
      return groups;
    }

    function readDecision(values) {
      const current = decisionState.settings || {};
      let service = '';
      let model = '';
      const raw = String(values.get('decision_model') || '');
      if (raw) {
        try {
          const selected = JSON.parse(raw);
          service = selected.service || '';
          model = selected.model || '';
        } catch (error) {
          service = current.service || '';
          model = current.model || '';
        }
      }
      return {
        enabled: values.has('decision_enabled'),
        service, model,
        fallback: current.fallback || 'none',
        min_confidence: current.min_confidence || 0.75,
        cache_ttl_hours: current.cache_ttl_hours || 168,
      };
    }

    function renderDecision() {
      const settings = decisionState.settings || {};
      const groups = decisionGroups();
      const current = decisionValue(settings.service || '', settings.model || '');
      const known = groups.some(group => group.options.some(option => option.value === current));
      const currentOption = current && !known
        ? '<option value="' + esc(current) + '" selected>' + esc((settings.service || '') + ' / ' + (settings.model || '')) + '</option>'
        : '';
      return '<section class="settings-section settings-model"><h2>决策模型</h2>' +
        '<p>所有会话共用。模型根据消息和候选规则选择核准答复、固定澄清或收件确认，也可建议转人工或创建工作项。创建工作项需要你确认。</p>' +
        '<form class="feedback-form settings-model-form" data-feedback-form="decision-settings">' +
        '<label class="settings-model-toggle"><input type="checkbox" name="decision_enabled"' + (settings.enabled ? ' checked' : '') + '> 启用决策模型</label>' +
        '<label class="field"><span>模型</span><select name="decision_model" aria-describedby="settings-model-data"><option value="">跟随 Agent 默认</option>' +
        currentOption +
        groups.map(group => '<optgroup label="' + esc(group.label) + '">' +
          group.options.map(option => '<option value="' + esc(option.value) + '"' +
            (option.value === current ? ' selected' : '') + '>' + esc(option.label) + '</option>').join('') +
          '</optgroup>').join('') + '</select></label>' +
        '<p id="settings-model-data" class="meta">启用后，当前消息、产品版本和适用的候选规则会交给所选服务。</p>' +
        (decisionState.error ? '<p class="meta feedback-error">' + esc(decisionState.error) + '</p>' : '') +
        '<div class="settings-model-footer"><button class="btn primary" type="submit">保存模型设置</button>' +
        '<p class="meta">' + (settings.updated_at ? '上次保存 · ' + esc(new Date(settings.updated_at).toLocaleString('zh-CN', {hour12: false})) : '尚未保存工作台模型设置') + '</p></div></form></section>';
    }

    function renderDecisionResult() {
      const result = decisionState.result;
      if (!result) return '';
      const label = result.matched ? '命中 · ' + result.title : ({
        prepared_reply: '生成低风险答复', work_suggestion: '建议工作项', manual_review: '待人工处理', no_reply: '跳过应答',
      }[result.state] || '未命中');
      const details = [result.reason, result.source === 'exact_rule' ? '精确规则' : result.model,
        result.latency_ms === undefined ? '' : result.latency_ms + 'ms'].filter(Boolean);
      return '<article class="im-message-main" role="status"><strong>' + esc(label) + '</strong>' +
        (result.answer ? '<p class="feedback-text">' + esc(result.answer) + '</p>' : '') +
        (result.message_suggestion ? '<p class="feedback-text">' + esc(result.message_suggestion) + '</p>' : '') +
        (result.reference_url ? '<p>' + action('original', '查看核准依据', result.reference_url) + '</p>' : '') +
        (details.length ? '<p class="meta">' + esc(details.join(' · ')) + '</p>' : '') + '</article>';
    }

    async function saveDecision(values) {
      decisionState.settings = await invoke('work-log.feedback.decision.save', { decision: readDecision(values) });
      decisionState.result = null;
      return '工作台模型设置已保存。';
    }

    async function refreshAvailability() {
      if (refreshAgentState) await refreshAgentState();
      state.scopes = routeOptions();
      const entry = route();
      state.autoSendAuthorization = (state.savedAutonomous ? entry?.pilotSendSupported : entry?.legacySendSupported) && readAutoSendAuthorization
        ? await readAutoSendAuthorization(entry, state.savedAutonomous).catch(() => ({ state: 'unavailable' }))
        : null;
    }

    async function choose(key) {
      const entry = state.scopes.find(scope => scope.key === key);
      const stored = entry ? await call('policy.get', { response_scope: entry.scope }) : null;
      state.route = key;
      state.policy = stored?.revision ? { ...stored, rules: stored.rules || [] } : entry
        ? { ...blank(), product: entry.product || '', version: entry.version || '' }
        : blank();
      state.savedAutoSend = state.policy.autonomous ? state.policy.autonomous_send : state.policy.small_talk_auto_send;
      state.savedAutonomous = state.policy.autonomous;
      await refreshAvailability();
      state.text = '';
      state.result = null;
      decisionState.result = null;
    }

    async function open(selected) {
      state.scopes = routeOptions();
      await loadDecision();
      const current = state.scopes.find(entry => entry.scope.kind === selected?.kind &&
        entry.scope.organization_id === selected?.organization_id && entry.scope.account_id === selected?.account_id &&
        entry.scope.conversation_id === selected?.conversation_id &&
        (entry.accountMentions || entry.senderIds.includes(selected?.sender_id)));
      await choose(current?.key || state.scopes[0]?.key || '');
      if (current) state.text = Array.from(selected.text || '').slice(0, 1500).join('');
      state.open = true;
    }

    function readForm(values) {
      const get = key => String(values.get(key) || '');
      state.text = get('message');
      state.policy = {
        revision: state.policy.revision,
        product: get('product'),
        version: get('version'),
        product_answer: values.has('product_answer'),
        small_talk: values.has('small_talk'),
        small_talk_auto_send: !values.has('autonomous') && values.has('small_talk') && values.has('small_talk_auto_send'),
        autonomous: values.has('autonomous'),
        autonomous_send: values.has('autonomous') && values.has('autonomous_send'),
        fallback_small_talk: values.has('small_talk') && values.has('fallback_small_talk'),
        rules: state.policy.rules.map((_, index) => ({
          title: get('title_' + index),
          version: get('version_' + index),
          questions: get('questions_' + index).split(/\r?\n/).map(line => line.trim()).filter(Boolean),
          answer: get('answer_' + index),
          reference_url: get('url_' + index),
        })),
      };
      state.result = null;
    }

    function changeRules(values, key) {
      readForm(values);
      if (key === '') {
        if (state.policy.rules.length >= 30) throw new Error('每个会话最多保存 30 条规则。');
        state.policy.rules.push({ questions: [] });
      } else {
        state.policy.rules.splice(Number(key), 1);
      }
    }

    async function submit(values, mode) {
      readForm(values);
      if (mode === 'replay') {
        const step = steps[replayState.cursor];
        if (!step || !canReplay()) throw new Error('当前无法试跑拟稿。');
        replayState.id ||= crypto.randomUUID().replaceAll('-', '');
        const result = await replay(replayState.id, step.id);
        if (result?.simulated !== true) throw new Error('试跑结果无法核对。');
        replayState.rows[replayState.cursor] = result;
        if (result.response_draft?.state === 'draft') replayState.cursor += 1;
        if (result.response_draft?.state === 'draft') return '试跑草稿已生成。';
        return result.finished ? '试跑需要人工核对。' : '正在拟稿，稍后可查看结果。';
      }
      if (mode === 'reset-replay') {
        Object.assign(replayState, { id: '', rows: [], cursor: 0 });
        return '已开启新的脱敏试跑。';
      }
      if (mode === 'refresh-authorization') {
        await refreshAvailability();
        return '已刷新 Agent 接收与授权状态。';
      }
      if (mode === 'save') {
        const entry = route();
        if (!entry) throw new Error('请选择已登记的会话。');
        const saved = await call('policy.save', { response_scope: entry.scope, response_policy: state.policy });
        state.policy = { ...saved, rules: saved.rules || [] };
        state.savedAutoSend = saved.autonomous ? saved.autonomous_send : saved.small_talk_auto_send;
        state.savedAutonomous = saved.autonomous;
        if ((entry.pilotSendSupported || entry.legacySendSupported) && configureAutoSend) {
          const previous = state.autoSendAuthorization;
          state.autoSendAuthorization = null;
          try {
            if (saved.autonomous ? entry.legacySendSupported : entry.pilotSendSupported) {
              await configureAutoSend(entry, false, !saved.autonomous);
            }
            if ((saved.autonomous ? entry.pilotSendSupported : entry.legacySendSupported) &&
                (state.savedAutoSend || (previous?.enabled && previous?.category === (saved.autonomous ? 'workbench_low_risk_reply' : 'small_talk_mention_reply')))) {
              state.autoSendAuthorization = await configureAutoSend(entry, Boolean(state.savedAutoSend), saved.autonomous);
            }
          } catch {
            return '会话规则已保存。暂时无法核对 Agent 授权，请刷新后查看发送状态。';
          }
          return state.savedAutoSend
            ? '会话规则已保存。请核对下方 Agent 授权与当前接收状态。'
            : '会话规则已保存，当前仅生成草稿。';
        }
        return '已保存会话应答设置。';
      }
      if (mode === 'decision-test') {
        const entry = route();
        if (!entry) throw new Error('请选择已登记的会话。');
        if (!state.text) throw new Error('请输入一句模拟消息。');
        decisionState.result = await invoke('work-log.feedback.decision.test', {
          response_scope: entry.scope, text: state.text,
        });
        return '试跑完成，结果在模拟消息下方。';
      }
      state.result = await call('preview', { response_policy: state.policy, text: state.text });
      return '试跑完成。';
    }

    function renderRule(rule, index) {
      return '<details class="feedback-wide"' + (rule.title ? '' : ' open') + '><summary>' + esc(rule.title || '新规则') +
        '</summary><div class="feedback-form">' +
        input('规则名称', 'title_' + index, rule.title, 120) + input('适用版本（选填）', 'version_' + index, rule.version, 48) +
        '<label class="field feedback-wide"><span>可命中的问法（每行一句）</span><textarea rows="3" name="questions_' +
        index + '">' + esc(rule.questions.join('\n')) + '</textarea></label>' +
        '<label class="field feedback-wide"><span>已核准的对外答复</span><textarea rows="3" maxlength="900" name="answer_' +
        index + '">' + esc(rule.answer || '') + '</textarea></label>' +
        input('可对该会话引用的依据链接', 'url_' + index, rule.reference_url, 400) +
        '<div>' + action('live-response-remove', '移除规则', String(index)) + '</div></div></details>';
    }

    function renderResult() {
      const result = state.result;
      if (!result) return '';
      const labels = { product_reply: '命中产品答复', casual_reply: '命中闲聊', manual_review: '待人工处理', no_reply: '跳过应答' };
      return '<section class="support-knowledge" role="status"><h3>' + esc(labels[result.state]) + '</h3>' +
        (result.answer ? '<p class="feedback-text">' + esc(result.answer) + '</p>' : '') +
        (result.reason ? '<p class="meta">' + esc(result.reason) + '</p>' : '') +
        (result.rule ? '<p>' + action('original', '查看依据 · ' + esc(result.rule.title), result.rule.reference_url) + '</p>' : '') +
        '</section>';
    }

    function renderReplay() {
      if (route() || !canReplay()) return '';
      const step = steps[replayState.cursor];
      const current = replayState.rows[replayState.cursor];
      const labels = { draft: '闲聊回复草稿', generating: '正在拟稿',
        needs_reconciliation: '拟稿结果待核对', manual_review: '待人工处理' };
      return '<section class="support-knowledge feedback-wide"><h3>脱敏拟稿试跑</h3>' +
        '<p class="meta">使用内置示例，由 HiMind Agent 生成草稿。钉钉发送关闭。</p>' +
        replayState.rows.map((row, index) => {
          const draft = row.response_draft;
          const quote = draft?.quote_used ? row.message.quote : null;
          const context = [quote && '引用消息', draft?.context_count && draft.context_count + ' 条同会话前文'].filter(Boolean);
          return '<article class="im-message-main" aria-label="' + esc(steps[index].label) + '">' +
            '<strong>' + esc(row.message.sender) + '</strong><p class="feedback-text">' + esc(row.message.text) + '</p>' +
            (quote ? '<blockquote class="message-quote">' + esc(quote.text) + '</blockquote>' : '') +
            '<p>' + esc(labels[draft?.state] || '无草稿') + '</p>' +
            (draft?.text ? '<p class="feedback-text">' + esc(draft.text) + '</p>' : '') +
            (draft?.reason ? '<p class="meta">' + esc(draft.reason) + '</p>' : '') +
            '<p class="meta">上下文 · ' + esc(context.join('、') || '仅当前消息') +
            (draft?.context_unavailable ? ' · 前文读取失败' : '') + '</p></article>';
        }).join('') +
        (step && !current?.finished ? '<button class="btn" type="submit" data-response-action="replay">' +
          esc(current ? '查看试跑结果' : step.label) + '</button>' : '') +
        (replayState.rows.length ? '<button class="btn subtle" type="submit" data-response-action="reset-replay">重新试跑</button>' : '') +
        '</section>';
    }

    function renderPolicySummary(policy) {
      const settings = decisionState.settings || {};
      const model = settings.enabled
        ? (settings.service ? settings.service + ' / ' + settings.model : '跟随 Agent 默认')
        : '未启用';
      const authorization = state.autoSendAuthorization?.state;
      const canSend = authorization === 'approved' && state.autoSendAuthorization.enabled === true && route()?.receiving === true;
      const blocked = { stale: '需要重新审批', pending: '等待审批', not_configured: '尚未授权',
        disabled: '授权已关闭', unavailable: '暂无法核验授权', expired: '审批已过期',
        rejected: '审批未通过', interrupted: '审批被中断', missing: '找不到审批记录' };
      const sendMode = !state.savedAutoSend ? '仅生成草稿' : canSend ? (state.savedAutonomous ? '低风险自动回复' : '自动发送闲聊') :
        '当前不发送 · ' + (blocked[authorization] || (route()?.receiving ? '授权未生效' : '接收未就绪'));
      const items = [
        ['产品', policy.product || '未填写'],
        ['版本', policy.version || '全部'],
        ['会话规则', String(policy.rules.length) + ' 条'],
        ['决策模型', model],
        ['无答案兜底', !policy.autonomous && policy.fallback_small_talk ? '闲聊兜底' : '转人工'],
      ];
      return '<section class="policy-summary" aria-label="会话策略与发送状态">' +
        '<div class="policy-send-status"><span>当前发送状态</span><strong>' + esc(sendMode) + '</strong></div>' +
        items.map(([label, value]) => '<div><span>' + esc(label) + '</span><strong>' + esc(value) + '</strong></div>').join('') +
        '</section>';
    }

    function render() {
      const { policy } = state;
      const options = [{ key: '', label: '示例会话' }, ...state.scopes];
      return '<header class="feedback-pane-head"><h2>会话应答规则</h2>' +
        (route() ? '<button class="btn primary" type="submit" form="conversation-response" data-response-action="save">保存此会话</button>' : '') +
        '</header><div class="todo-scroll feedback-pane-body">' +
        (route() ? '<p class="meta">' + (route().live ? '按下列规则为新消息拟稿，草稿在收件箱审阅。' :
          '要启用实时拟稿，请在接收范围保存并批准此会话。') + '</p>' : '') +
        renderPolicySummary(policy) +
        '<form id="conversation-response" class="feedback-form" data-feedback-form="live-response">' +
        '<label class="field feedback-wide"><span>应用到会话</span><select name="response_route">' + options.map(entry =>
          '<option value="' + esc(entry.key) + '"' + (entry.key === state.route ? ' selected' : '') + '>' +
          esc(entry.label) + '</option>').join('') + '</select></label>' +
        '<fieldset class="response-options feedback-wide"><legend>处理方式</legend>' +
        '<label><input type="checkbox" name="product_answer"' + (policy.product_answer ? ' checked' : '') + '> 产品答疑</label>' +
        '<label><input type="checkbox" name="small_talk"' + (policy.small_talk ? ' checked' : '') + '> 闲聊</label>' +
        '<label><input type="checkbox" name="autonomous"' + (policy.autonomous ? ' checked' : '') + '> 自主判断与拟答</label>' +
        '<label><input type="checkbox" name="fallback_small_talk"' + (policy.fallback_small_talk ? ' checked' : '') +
          '> 无答案时用闲聊兜底</label></fieldset>' +
        (route()?.legacySendSupported || route()?.pilotSendSupported ?
          '<section class="support-knowledge feedback-wide"><h3>群聊发送方式</h3>' +
          (route().legacySendSupported ? '<label><input type="checkbox" name="small_talk_auto_send"' +
            (policy.small_talk_auto_send ? ' checked' : '') + '> 自动发送闲聊回复</label>' : '') +
          (route().pilotSendSupported ? '<label><input type="checkbox" name="autonomous_send"' + (policy.autonomous_send ? ' checked' : '') +
            '> 申请此群低风险自动回复</label><p class="meta">开启自主判断并保存后，Agent 会请求审批此账号、群及成员范围。可发送已核准 FAQ、固定澄清和收件确认。</p>' : '') +
          (state.autoSendAuthorization ? '<p class="meta">宿主授权 · ' + esc(state.autoSendAuthorization.state === 'approved' ? '已批准' :
            state.autoSendAuthorization.state === 'pending' ? '等待审批' :
              state.autoSendAuthorization.state === 'stale' ? '需要重新审批' :
                state.autoSendAuthorization.state === 'unavailable' ? '暂不可用' :
                  state.autoSendAuthorization.state === 'not_configured' ? '尚未授权' :
                    state.autoSendAuthorization.state === 'disabled' ? '已关闭' : state.autoSendAuthorization.state) + '</p>' +
            (state.autoSendAuthorization.reason ? '<p class="meta" data-authorization-reason>' +
              esc(state.autoSendAuthorization.reason) + '</p>' : '') : '') +
          '<button class="btn subtle" type="submit" data-response-action="refresh-authorization">刷新 Agent 状态</button>' +
          '</section>' : '') +
        input('产品', 'product', policy.product, 120) + input('产品版本（选填）', 'version', policy.version, 48) +
        '<section class="support-knowledge feedback-wide"><h3>会话专用规则</h3><div class="feedback-form">' +
        policy.rules.map(renderRule).join('') + '<div>' + action('live-response-add', '添加规则') + '</div></div></section>' +
        '<details class="feedback-wide"' + (state.result || decisionState.result || state.text || !route() ? ' open' : '') + '><summary>试跑规则</summary>' +
        '<label class="field"><span>模拟消息</span><textarea name="message" rows="3" maxlength="1500" ' +
        'placeholder="输入一句模拟消息">' + esc(state.text) + '</textarea></label>' +
        '<button class="btn" type="submit" data-response-action="preview">试跑当前规则</button>' +
        (route() ? '<button class="btn subtle" type="submit" data-response-action="decision-test">测试决策</button><p class="meta">测试决策使用已保存的会话规则及模型设置。</p>' : '') +
        renderResult() + renderDecisionResult() + renderReplay() + '</details>' +
        '</form></div>';
    }

      return { state, open, choose, changeRules, submit, render, loadDecision, saveDecision, renderDecision, refreshAvailability };
  };
})();
