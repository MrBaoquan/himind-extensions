(function () {
  'use strict';

  window.buildWorkLogDingTalkPicker = ({ invoke, esc }) => {
    const lookup = fields => invoke('work-log.feedback.directory', fields);
    const labels = new Map();
    const people = new WeakMap();
    const key = (kind, account, id) => 'work-log.dingtalk.' + JSON.stringify([kind, account, id]);
    function remember(kind, account, id, name) {
      if (!name) return;
      const storageKey = key(kind, account, id);
      labels.set(storageKey, name);
      try { localStorage.setItem(storageKey, name); } catch {}
    }
    function label(kind, account, id, fallback) {
      const storageKey = key(kind, account, id);
      try { return labels.get(storageKey) || localStorage.getItem(storageKey) || fallback; }
      catch { return labels.get(storageKey) || fallback; }
    }
    const option = (id, name) => '<option value="' + esc(id) + '">' + esc(name) + '</option>';

    function render(kind, existing = [], required = true, { optionalSearch = false } = {}) {
      const group = kind === 'group';
      const noun = group ? '群聊' : '人员';
      const search = '<div class="feedback-actions"><label class="field"><span>' + noun +
        '名称</span><input data-picker-query maxlength="80" type="search"></label>' +
        '<button class="btn" type="button" data-picker-action="search">搜索</button></div>' +
        '<p class="meta" data-picker-status role="status"></p>' +
        (group ? '<button class="btn" type="button" data-picker-action="more" hidden>更多群聊</button>' : '');
      return '<fieldset class="feedback-wide dingtalk-picker" data-dingtalk-picker="' + kind + '"><legend>' +
        (group ? '钉钉群聊' : '选择成员') + '</legend>' + (optionalSearch ? '' : search) + '<div class="feedback-actions">' +
        '<label class="field"><span>' + (group ? '选择群聊' : '搜索结果') + '</span><select data-picker-result' +
        (group ? ' name="conversation_id"' + (required ? ' required' : '') : '') + '>' + option('', '请选择' + noun) +
        existing.map((choice, index) => '<option value="' + esc(choice.id) + '"' + (index === 0 ? ' selected' : '') +
          '>' + esc(choice.name) + '</option>').join('') +
        '</select></label>' + (group ? '' :
          '<button class="btn" type="button" data-picker-action="add">加入接收范围</button>') + '</div>' +
        (optionalSearch ? '<details class="group-search"><summary>搜索其他群聊</summary>' + search + '</details>' : '') +
        (group ? '' : '<div data-picker-people></div>') + '</fieldset>';
    }

    function renderPeople(picker, choices) {
      picker.querySelector('[data-picker-people]').replaceChildren(...[...choices.values()].map(choice => {
        const row = document.createElement('label');
        const check = document.createElement('input');
        check.type = 'checkbox';
        check.checked = true;
        check.value = choice.id;
        row.append(check, document.createTextNode(' ' + choice.name + ' '));
        return row;
      }));
    }

    async function act(picker, action) {
      const select = picker.querySelector('[data-picker-result]');
      const status = picker.querySelector('[data-picker-status]');
      if (action === 'add') {
        const choice = picker.results?.get(select.value);
        if (!choice) throw new Error('请先选择一位联系人。');
        const chosen = picker.closest('form').elements.kind.value === 'direct' ? new Map() :
          new Map(selectedPeople(picker).map(person => [person.id, person]));
        chosen.set(choice.id, choice);
        people.set(picker, chosen);
        renderPeople(picker, chosen);
        return;
      }
      const more = action === 'more';
      const query = picker.querySelector('[data-picker-query]').value.trim();
      if (!query) throw new Error('请输入群聊名称或联系人姓名。');
      const kind = picker.dataset.dingtalkPicker;
      const result = await lookup({ kind, query, ...(more && query === picker.query && picker.cursor ? { cursor: picker.cursor } : {}) });
      const form = picker.closest('form');
      if (form.dingtalkAccount && (form.dingtalkAccount.account_id !== result.account_id ||
          form.dingtalkAccount.organization_id !== result.organization_id)) throw new Error('当前钉钉账号已变更，请重新打开设置。');
      form.dingtalkAccount = result;
      remember('account', result.account_id, result.account_id, [result.account, result.organization].filter(Boolean).join(' · '));
      const account = form.querySelector('[data-picker-account]');
      if (account) account.textContent = [result.account, result.organization].filter(Boolean).join(' · ');
      const previous = select.value;
      const priorChoice = kind === 'group' && previous ? select.selectedOptions[0] : null;
      const appendPage = more && query === picker.query;
      picker.results = appendPage ? picker.results : new Map();
      for (const choice of result.choices || []) {
        picker.results.set(choice.id, choice);
        remember(kind, result.account_id, choice.id, choice.name);
      }
      select.replaceChildren(new Option(kind === 'group' ? '请选择群聊' : '请选择联系人', ''));
      if (priorChoice && !picker.results.has(previous)) select.add(priorChoice);
      for (const choice of picker.results.values()) {
        if (kind === 'person' && form.elements.kind?.value === 'direct' && !choice.peer_id) continue;
        select.add(new Option([choice.name, choice.detail].filter(Boolean).join(' · '), choice.id));
      }
      if (kind === 'group' && picker.results.size === 1 && !more) select.value = picker.results.keys().next().value;
      else if ([...select.options].some(choice => choice.value === previous)) select.value = previous;
      if (select.value !== previous) select.dispatchEvent(new Event('change', { bubbles: true }));
      status.textContent = select.options.length > 1 ? '' : '没有匹配结果，请换一个关键词。';
      picker.query = query;
      picker.cursor = result.next_cursor;
      const moreButton = picker.querySelector('[data-picker-action="more"]');
      if (moreButton) moreButton.hidden = !picker.cursor;
    }

    function selectedPeople(picker) {
      const choices = people.get(picker);
      return [...picker.querySelectorAll('[data-picker-people] input:checked')].map(input => choices.get(input.value));
    }

    function clearPeople(picker) {
      people.delete(picker);
      picker.results = null;
      picker.query = null;
      picker.querySelector('[data-picker-result]').replaceChildren(new Option('请选择联系人', ''));
      picker.querySelector('[data-picker-status]').textContent = '';
      renderPeople(picker, new Map());
    }

    function setPeople(picker, list) {
      const choices = new Map(list.map(choice => [choice.id, choice]));
      people.set(picker, choices);
      renderPeople(picker, choices);
    }

    return { act, label, lookup, render, selectedPeople, clearPeople, setPeople };
  };
})();
