(function () {
  'use strict';

  window.createWorkLogProjectPicker = function (invoke, esc) {
    let projects = null;
    let pending;

    function update(picker, selected = picker.querySelector('select').value) {
      const select = picker.querySelector('select');
      const query = picker.querySelector('[data-project-search]').value.trim().toLowerCase();
      const options = [new Option(picker.dataset.placeholder, '')];
      for (const project of projects || []) {
        const parent = projects.find(row => row.id === project.parent_id);
        const label = parent ? parent.name + ' / ' + project.name : project.name;
        if (project.id === selected || [label, ...(project.aliases || [])].some(value => value.toLowerCase().includes(query))) {
          options.push(new Option(label, project.id));
        }
      }
      if (selected && !options.some(option => option.value === selected)) {
        const unavailable = new Option(picker.dataset.originalName || '当前项目不可用，请重新选择', selected);
        options.push(unavailable);
      }
      select.replaceChildren(...options);
      select.value = selected;
      picker.querySelector('[data-project-error]').textContent =
        projects && selected && !projects.some(row => row.id === selected) ? '当前项目已不可用，请重新选择。' : '';
    }

    async function refresh() {
      pending ??= invoke('work-log.project.list', {include_stats: false}).then(result => {
        projects = (result.projects || []).filter(project => project.status !== 'archived')
          .sort((first, second) => first.name.localeCompare(second.name, 'zh-CN'));
        for (const picker of document.querySelectorAll('[data-project-picker]')) {
          if (picker.getClientRects().length) update(picker);
        }
        return projects;
      }).finally(() => { pending = undefined; });
      return pending;
    }

    async function load(picker) {
      try { await refresh(); }
      catch {
        if (picker?.isConnected) picker.querySelector('[data-project-error]').textContent = '项目列表读取失败，可重新打开选择器重试。';
      }
    }

    function markup(selected = '', placeholder = '暂不归属项目', originalName = '') {
      return '<div class="work-project-picker" data-project-picker data-placeholder="' + esc(placeholder) +
        '" data-original-name="' + esc(originalName) + '"><label class="field"><span>项目</span>' +
        '<select name="project_id"><option value="">' + esc(placeholder) + '</option>' +
        (projects || []).map(row => '<option value="' + esc(row.id) + '"' + (selected === row.id ? ' selected' : '') +
          '>' + esc(row.name) + '</option>').join('') +
        (selected && !(projects || []).some(row => row.id === selected)
          ? '<option selected value="' + esc(selected) + '">' + esc(originalName || '读取当前项目…') + '</option>' : '') +
        '</select></label><details><summary>搜索或新建</summary>' +
        '<label class="field"><span>按名称或别名筛选</span><input data-project-search type="search"></label>' +
        '<label class="field"><span>新项目名称</span><input data-project-new maxlength="120"></label>' +
        '<button type="button" class="btn" data-project-create>新建项目</button></details>' +
        '<p class="meta" role="status" data-project-error></p></div>';
    }

    document.addEventListener('focusin', event => {
      const picker = event.target.closest('[data-project-picker]');
      if (picker && !picker.contains(event.relatedTarget)) void load(picker);
    });
    window.addEventListener('focus', () => {
      const picker = [...document.querySelectorAll('[data-project-picker]')].find(node => node.getClientRects().length);
      if (picker) void load(picker);
    });
    document.addEventListener('input', event => {
      if (event.target.matches('[data-project-search]')) update(event.target.closest('[data-project-picker]'));
    });
    document.addEventListener('click', async event => {
      const button = event.target.closest('[data-project-create]');
      if (!button) return;
      const picker = button.closest('[data-project-picker]');
      const input = picker.querySelector('[data-project-new]');
      const status = picker.querySelector('[data-project-error]');
      const name = input.value.trim();
      if (!name) {
        status.textContent = '请输入项目名称。';
        input.focus();
        return;
      }
      button.disabled = true;
      try {
        const saved = await invoke('work-log.project.register', {project_name: name});
        if (!saved.id) throw new Error('登记结果缺少项目，请重新打开选择器核对。');
        await refresh();
        if (!picker.isConnected) return;
        picker.querySelector('[data-project-search]').value = '';
        update(picker, saved.id);
        picker.querySelector('details').open = false;
        const select = picker.querySelector('select');
        select.dispatchEvent(new Event('change', {bubbles: true}));
        select.focus();
      } catch (error) {
        status.textContent = String(error?.message || error);
      } finally {
        button.disabled = false;
      }
    });
    return {markup, refresh, load, label: id => projects?.find(project => project.id === id)?.name};
  };
})();
