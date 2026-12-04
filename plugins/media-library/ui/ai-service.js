(function () {
  const capability = 'media.ai.describe';
  let sdkPromise;
  let currentChoice;
  let dialogRevision = 0;

  function sdk() {
    if (!sdkPromise) {
      const view = new URL(location.href);
      const [pluginId, viewId] = view.pathname.split('/').filter(Boolean);
      const base = new URL('/' + pluginId + '/' + viewId + '/_himind/ai-v1/', view);
      sdkPromise = Promise.all([
        import(new URL('client.mjs', base)),
        import(new URL('service-selector.mjs', base)),
      ]).then(([{ createAiClient, viewTransport }, { mountServiceSelector }]) => ({
        client: createAiClient({ pluginId, invoke: viewTransport() }),
        mountServiceSelector,
      })).catch(() => {
        sdkPromise = null;
        throw new Error('无法加载 Agent 的 AI 服务选择，请重新打开媒体资源库后重试。');
      });
    }
    return sdkPromise;
  }

  async function target() {
    const { client } = await sdk();
    const plan = await client.plan(capability, currentChoice);
    if (plan.state !== 'resolved' || !plan.selected?.eligible || !plan.selected?.service_id || !plan.selected?.model) {
      throw new Error('所选视觉服务或模型不可用，请打开「AI 服务」重新选择。');
    }
    const { service_id, model, display_name } = plan.selected;
    return {
      service: service_id,
      model,
      displayName: display_name || service_id,
      input: { selection: { mode: 'pinned', service_id, model }, fallback: 'none' },
    };
  }

  function label(service, model) {
    return [String(service || '').replace(/^custom:/, ''), model].filter(Boolean).join(' · ');
  }

  async function cacheKey(service, model) {
    if (!service || !model) return '';
    const bytes = new TextEncoder().encode(JSON.stringify([service.replace(/^custom:/, ''), model]));
    const hash = await crypto.subtle.digest('SHA-256', bytes);
    return 'route:' + Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, '0')).join('');
  }

  async function open(button, onApply) {
    const dialog = document.getElementById('visual-service-dialog');
    if (dialog.open) return;
    const revision = ++dialogRevision;
    const content = document.getElementById('visual-service-content');
    const message = document.getElementById('visual-service-message');
    const apply = document.getElementById('visual-service-apply');
    const remember = document.getElementById('visual-service-remember');
    let picker;
    let chosen;
    content.replaceChildren();
    message.textContent = '正在读取 Agent 的视觉服务…';
    apply.disabled = true;
    remember.checked = false;
    dialog.addEventListener('close', () => {
      picker?.destroy();
      apply.onclick = null;
      button.focus();
    }, { once: true });
    dialog.showModal();
    try {
      const { client, mountServiceSelector } = await sdk();
      if (!dialog.open || revision !== dialogRevision) return;
      message.textContent = '';
      picker = mountServiceSelector(content, {
        client: {
          ...client,
          effective: (id) => client.effective(id, currentChoice),
          plan: (id, choice) => client.plan(id, { ...choice, fallback: 'none' }),
        },
        capability,
        onChange(state) {
          chosen = state.ready && state.plan?.selected;
          apply.disabled = !chosen;
        },
      });
      apply.onclick = () => {
        if (!chosen) return;
        try {
          const choice = { selection: picker.value.selection, fallback: 'none' };
          if (remember.checked) client.save(capability, choice, 'plugin');
          currentChoice = choice;
          onApply(label(chosen.display_name || chosen.service_id, chosen.model));
          dialog.close();
        } catch (error) {
          message.textContent = error.message;
        }
      };
    } catch (error) {
      if (dialog.open && revision === dialogRevision) message.textContent = error.message;
    }
  }

  window.MediaLibraryVisualService = { target, label, cacheKey, open };
})();
