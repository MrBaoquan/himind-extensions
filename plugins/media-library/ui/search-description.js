(function () {
  'use strict';

  const targetKind = 'asset-description';
  const proposalSchema = 'himind.media-library.search-query.v1';
  const maxLength = 120;

  function validKeyword(text) {
    return Boolean(text) && Array.from(text).length <= maxLength && !/[\r\n\t]/.test(text);
  }

  function bind({search, explainError}) {
    const byId = (id) => document.getElementById(id);
    const form = byId('search-form');
    const keywordMode = byId('search-mode-keyword');
    const descriptionMode = byId('search-mode-description');
    const query = byId('query');
    const searchButton = byId('search-button');
    const description = byId('search-description');
    const generate = byId('search-generate');
    const stop = byId('search-stop');
    const check = byId('search-check');
    const suggestionField = byId('search-suggestion-field');
    const suggestion = byId('search-suggestion');
    const use = byId('search-use-suggestion');
    const feedback = byId('search-description-feedback');
    const status = byId('search-description-status');
    let byDescription = false;
    let preparing = false;
    let stopping = false;
    let turn;
    let watching = false;
    let proposal;
    let session;
    const observation = new AbortController();

    function render() {
      keywordMode.setAttribute('aria-pressed', String(!byDescription));
      descriptionMode.setAttribute('aria-pressed', String(byDescription));
      query.hidden = searchButton.hidden = byDescription;
      description.hidden = !byDescription;
      description.readOnly = preparing || Boolean(turn);
      generate.hidden = !byDescription || Boolean(turn);
      generate.disabled = preparing;
      generate.textContent = preparing ? '正在准备…' : '生成检索词';
      stop.hidden = !byDescription || !turn || !watching;
      stop.disabled = stopping || Boolean(turn?.stopRequested);
      check.hidden = !byDescription || !turn || watching;
      suggestionField.hidden = use.hidden = !byDescription || !proposal;
      use.disabled = !validKeyword(suggestion.value.trim());
      feedback.hidden = !byDescription || (!status.textContent && check.hidden);
    }

    function showStatus(message = '', isError = false) {
      status.textContent = message;
      feedback.classList.toggle('is-error', isError);
    }

    function switchMode(next) {
      if (next === byDescription) return;
      byDescription = next;
      render();
      (next ? description : query).focus();
    }

    function finish(result, current) {
      turn = undefined;
      const text = result.proposal?.text?.trim();
      if (result.state === 'completed' && result.proposal?.schema === proposalSchema && validKeyword(text)) {
        proposal = current.target;
        suggestion.value = text;
        showStatus();
        return;
      }
      if (result.state === 'canceled') {
        showStatus('已停止生成。');
      } else if (result.state === 'completed') {
        showStatus('未生成可用检索词。补充画面、动作或场景后重试。', true);
      } else {
        showStatus('检索词生成失败。请检查 Agent 对话服务后重试。', true);
      }
    }

    async function observe() {
      if (!turn || watching) return;
      const current = turn;
      watching = true;
      showStatus('正在生成检索词…');
      render();
      try {
        const result = await session.observe(current, {signal: observation.signal});
        if (['observation_timeout', 'indeterminate', 'unavailable'].includes(result.state)) {
          showStatus('暂未确认生成结果，请核对原请求。');
        } else {
          finish(result, current);
        }
      } catch (_) {
        if (!observation.signal.aborted) showStatus('暂时无法读取生成状态，请核对原请求。', true);
      } finally {
        watching = false;
        if (!observation.signal.aborted) {
          const restoreFocus = [stop, check].includes(document.activeElement);
          render();
          if (byDescription && restoreFocus) (proposal ? suggestion : turn ? check : description).focus();
        }
      }
    }

    async function generateKeyword() {
      if (preparing || turn) return;
      const draft = description.value.trim();
      if (!draft) {
        showStatus('请输入想找的画面或场景。', true);
        description.setAttribute('aria-invalid', 'true');
        render();
        description.focus();
        return;
      }
      const sdk = window.HiMindConversation;
      if (!sdk?.create) {
        showStatus('当前 Agent 版本不支持生成检索词。', true);
        render();
        return;
      }
      preparing = true;
      proposal = undefined;
      showStatus('正在准备生成…');
      render();
      try {
        if (!session) {
          const view = await window.__TAURI_INTERNALS__.invoke('get_plugin_view_context', {});
          session = sdk.create({workspace: view.workspace_root});
        }
        const resolved = await session.resolve({kind: targetKind, id: draft});
        const requestId = window.crypto.randomUUID();
        try {
          await session.send({
            requestId, target: resolved.target,
            message: '请根据本轮的素材描述，给出一个简短、可按名称、标签或分类路径检索的词。',
          });
        } catch (error) {
          if (!sdk.observationError(error)) throw error;
        }
        turn = {requestId, target: resolved.target, proposalSchema: resolved.proposal_schema};
        void observe();
      } catch (error) {
        showStatus(explainError(error), true);
      } finally {
        preparing = false;
        render();
      }
    }

    function useSuggestion() {
      if (!proposal || !validKeyword(suggestion.value.trim())) return;
      if (proposal.id !== description.value.trim()) return;
      query.value = suggestion.value.trim();
      void search();
    }

    keywordMode.addEventListener('click', () => switchMode(false));
    descriptionMode.addEventListener('click', () => switchMode(true));
    form.addEventListener('submit', (event) => {
      event.preventDefault();
      if (!byDescription) void search();
      else if (event.submitter === use || document.activeElement === suggestion) useSuggestion();
      else void generateKeyword();
    });
    suggestion.addEventListener('keydown', (event) => {
      if (event.key !== 'Enter' || event.isComposing || event.keyCode === 229) return;
      event.preventDefault();
      useSuggestion();
    });
    description.addEventListener('input', () => {
      description.removeAttribute('aria-invalid');
      proposal = undefined;
      showStatus();
      render();
    });
    suggestion.addEventListener('input', render);
    check.addEventListener('click', () => void observe());
    stop.addEventListener('click', async () => {
      if (!turn || stopping || turn.stopRequested) return;
      const current = turn;
      stopping = true;
      render();
      try {
        await session.stop(current.requestId);
        current.stopRequested = true;
        if (turn === current) showStatus('正在停止生成…');
      } catch (_) {
        if (turn === current) showStatus('未能确认停止请求，正在核对生成状态。', true);
      } finally {
        stopping = false;
        render();
      }
    });
    window.addEventListener('pagehide', (event) => {
      if (!event.persisted) observation.abort();
    });
  }

  window.MediaLibraryDescriptionSearch = {bind};
})();
