(function () {
  'use strict';

  window.buildWorkLogSVNSupport = ({ esc, action, projectOptions, workspaceOptions, message }) => {
    const state = { mode: 'notification', input: {}, reply: null, report: null, source: null };
    const option = (value, label, selected) =>
      '<option value="' + esc(value) + '"' + (value === selected ? ' selected' : '') + '>' + esc(label) + '</option>';
    const field = (name, label, placeholder) => '<label class="field"><span>' + label + '</span><input name="' +
      name + '" maxlength="120" value="' + esc(state.input[name] || '') + '" placeholder="' + esc(placeholder) + '"></label>';
    const select = (name, label, values) => '<label class="field"><span>' + label + '</span><select name="' + name + '">' +
      Object.entries(values).map(([value, text]) => option(value, text, state.input[name] || 'unknown')).join('') + '</select></label>';
    const current = mode => state.mode === mode;

    function open(source) {
      state.mode = 'notification';
      state.input = { feedback_id: source?.id || '' };
      state.report = null;
      state.source = source || null;
    }

    function render() {
      const usage = current('usage');
      const title = usage ? 'SVN 用法答疑' : 'SVN 提交通知诊断';
      return '<div class="feedback-split"><section class="feedback-pane feedback-inbox"><header class="feedback-pane-head"><h2>SVN 支持</h2></header>' +
        '<div class="todo-scroll feedback-pane-body svn-support-nav">' + [
          ['notification', '提交后钉钉没通知'], ['usage', '产品用法答疑'],
        ].map(([value, label]) => '<button type="button" class="support-question" data-feedback-action="svn-mode" data-value="' +
          value + '" aria-pressed="' + current(value) + '"><strong>' + label + '</strong></button>').join('') +
        '</div></section><section class="feedback-pane"><header class="feedback-pane-head"><h2>' + title + '</h2>' +
        '<button class="btn primary" type="submit" form="svn-support-form">' + (usage ? '生成审阅草稿' : '核查诊断') + '</button>' +
        (!usage && state.report ? action('svn-follow-up', state.report.work_item_id ? '保存到关联工作项' : '创建跟进工作项') : '') +
        '</header>' +
        '<div class="todo-scroll feedback-pane-body svn-support-body">' + (usage ? renderUsage() : renderNotification()) + '</div></section></div>';
    }

    function renderUsage() {
      const reply = state.reply;
      return '<form id="svn-support-form" data-feedback-form="svn-preview" class="feedback-form">' +
        '<label class="field feedback-wide"><span>要回答的问题</span><textarea name="text" rows="3" maxlength="1500" required>' +
        esc(state.input.text || '') + '</textarea></label>' +
        '<label class="field feedback-wide"><span>已确认的项目流程（选填）</span><textarea name="project_facts" rows="3" maxlength="3000">' +
        esc(state.input.project_facts || '') + '</textarea></label></form>' +
        (reply ? '<section class="svn-support-result"><h3>' + (reply.state === 'draft' ? '待审阅草稿' : '待人工处理') + '</h3>' +
          (reply.text ? '<p class="feedback-text">' + esc(reply.text) + '</p>' : '') +
          (reply.review_reason ? '<p class="feedback-review-reason">待确认 · ' + esc(reply.review_reason) + '</p>' : '') +
          (reply.references?.length ? '<h3>答复依据</h3><ul class="feedback-list">' + reply.references.map(a =>
            '<li><div><strong>' + esc(a.title) + '</strong><p class="feedback-text">' + esc(a.text) + '</p></div>' +
            (a.url ? action('original', '打开资料', a.url) : '') + '</li>').join('') + '</ul>' : '') + '</section>' : '');
    }

    function renderNotification() {
      const report = state.report;
      return (state.source ? message(state.source) : '') +
        '<form id="svn-support-form" data-feedback-form="svn-inspect" class="feedback-form">' +
        '<input type="hidden" name="feedback_id" value="' + esc(state.input.feedback_id || '') + '">' +
        '<label class="field"><span>项目</span><select name="project_id">' +
        projectOptions(state.input.project_id || '', '选择项目') + '</select></label>' +
        '<label class="field"><span>登记目录</span><select name="workspace_id">' +
        workspaceOptions(state.input.project_id, state.input.workspace_id) + '</select></label>' +
        field('exhibit', '展项', '从提交结果核对') + field('revision', 'SVN 修订号', '例如 r297') +
        '<details class="feedback-wide"' + ([state.input.notification, state.input.binding].some(value => value && value !== 'unknown') ? ' open' : '') +
        '><summary>补充已核对的网页证据</summary><div class="feedback-form">' +
        select('notification', '展项提交与通知记录', {
          unknown: '待核查', not_found: '本次查询未找到', queued: '已排队', not_key: '被关键提交规则过滤',
          policy_disabled: '通知关闭', not_configured: '未配置投递目标', failed: '投递失败', delivered: '已核对投递回执',
        }) +
        select('binding', '项目提交通知绑定', { unknown: '待核查', enabled: '已绑定', paused: '已暂停', unbound: '未绑定' }) +
        field('target_group', '接收群名称', '以项目设置为准') + '</div></details></form>' +
        (report ? '<section class="svn-support-result"><h3>诊断结果</h3><ul class="feedback-list">' +
          report.checks.map(check => '<li><div><strong>' + esc(check.fact) + '</strong><p class="meta">' +
            esc(check.source) + '</p><p>' + esc(check.next) + '</p></div></li>').join('') +
          '</ul><div class="feedback-actions">' +
          action('original', '打开 HiMind 项目页', 'https://himind.andcrane.com/projects/ledger') +
          '</div></section>' : '');
    }

    function changeMode(mode) {
      if (state.mode !== mode) {
        open(null);
        state.mode = mode;
        state.reply = null;
      }
    }

    return { state, render, open, changeMode };
  };
})();
