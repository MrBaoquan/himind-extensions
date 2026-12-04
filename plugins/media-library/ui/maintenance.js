(function () {
  'use strict';
  window.MediaLibraryMaintenance = {create({invoke, libraries, describe}) {
    const node = id => document.getElementById('maintenance-' + id);
    let busy = false;
    const labels = {planned:'等待复制',queued:'排队中',copying:'复制中',copy_failed:'复制失败',copied:'复制已校验，等待切换',switched:'已切换，可回退',rolled_back:'已回退',running:'处理中',completed:'已完成',failed:'失败'};
    function feedback(text, error) { node('feedback').hidden = !text; node('feedback').textContent = text; node('feedback').className = 'inline-feedback' + (error ? ' error' : ''); }
    function modeChanged() {
      const mode = node('mode').value;
      node('snapshot-label').hidden = !['restore','verify'].includes(mode);
      node('destination-label').hidden = mode === 'verify';
      node('metadata-label').hidden = mode !== 'backup';
      node('library').disabled = ['restore','verify'].includes(mode);
      node('plan').hidden = mode !== 'backup';
      node('submit').textContent = {backup:'创建备份',transfer:'创建迁移计划',restore:'恢复到新目录',verify:'校验备份'}[mode];
      node('hint').textContent = {backup:'完整备份需先完成摘要校验，包含原片、附件和目录信息。代理可重建，创作台项目需另行备份。',transfer:'先创建计划，再复制校验并切换位置。迁移期间可继续读取；目录变化时需重新计划。',restore:'在目标目录新建只读素材库，保留原身份。不会覆盖当前库，也不会恢复为可编辑项目。',verify:'检查清单及备份文件的大小、摘要；仅元数据快照会单独标明。'}[mode];
      feedback('');
    }
    function input() { return {library_id:node('library').value,destination:node('destination').value.trim(),snapshot_path:node('snapshot').value.trim(),restore_root:node('destination').value.trim(),metadata_only:node('metadata').checked}; }
    async function run(action) {
      if (busy) return;
      const mode = node('mode').value, args = input();
      if (!args.library_id && ['backup','transfer'].includes(mode)) { feedback('请选择资源库。',true); return; }
      if (action !== 'plan' && mode !== 'verify' && !args.destination) { feedback('请填写已存在的目标目录。',true); return; }
      if (['restore','verify'].includes(mode) && !args.snapshot_path) { feedback('请填写备份目录。',true); return; }
      busy = true; node('submit').disabled = true; node('plan').disabled = true;
      try {
        let result;
        if (mode === 'transfer') result = await invoke('media-library.transfer.plan',{library_id:args.library_id,destination:args.destination});
        else if (action === 'plan') result = await invoke('media-library.backup.plan',args);
        else result = await invoke('media-library.backup.' + ({backup:'create',restore:'restore',verify:'verify'}[mode]),args);
        if (action === 'plan') feedback('预检：' + result.files + ' 个文件，约 ' + (Number(result.bytes||0)/1073741824).toFixed(2) + ' GB' + (result.metadata_only ? '；仅保存元数据。' : '。'));
        else feedback(mode === 'transfer' ? '迁移计划已创建，请在任务中开始复制。' : '任务已提交，可刷新查看结果。');
        await refresh();
      } catch (error) { feedback(describe(error),true); }
      finally { busy = false; node('submit').disabled = false; node('plan').disabled = false; }
    }
    async function refresh() {
      const previous = node('library').value;
      node('library').replaceChildren(...libraries().map(library => { const option=document.createElement('option'); option.value=library.id; option.textContent=library.name; return option; }));
      if ([...node('library').options].some(o=>o.value===previous)) node('library').value=previous;
      try {
        const payload = await invoke('media-library.maintenance.list',{});
        node('jobs').replaceChildren();
        if (!(payload.items||[]).length) {const p=document.createElement('p');p.className='meta';p.textContent='还没有迁移或备份任务。';node('jobs').append(p);}
        for (const job of payload.items||[]) {
          const row=document.createElement('div');row.className='config-row';
          const main=document.createElement('div');main.className='config-row-main';
          const title=document.createElement('strong');title.textContent=(job.kind==='analysis'?'素材信息':job.kind==='transfer'?'迁移':({create:'备份',restore:'恢复',verify:'校验'}[job.action]||'备份'))+' · '+(labels[job.state]||job.state);main.append(title);
          const detail=document.createElement('small');detail.textContent=job.error || (job.kind==='analysis'?Number(job.completed||0)+' / '+Number(job.total||0)+' 项':job.target_root) || (job.result && (job.result.snapshot_path || job.result.library_root || (job.result.metadata_only ? '仅元数据快照已校验' : '备份文件已校验'))) || '任务进度保存在本机';main.append(detail);row.append(main);
          const actions=document.createElement('div');actions.className='config-actions';
          const options=job.kind==='transfer'?(job.state==='planned'||job.state==='copy_failed'?[['copy','开始复制']]:job.state==='copied'?[['switch','切换位置']]:job.state==='switched'?[['rollback','回退位置']]:[]):(job.state==='failed'||(job.kind==='analysis'&&['running','queued'].includes(job.state)))?[['retry','继续处理']]:[];
          for (const [action,label] of options) {const button=document.createElement('button');button.type='button';button.className='ghost';button.textContent=label;button.onclick=async()=>{button.disabled=true;try {await invoke('media-library.'+(job.kind==='analysis'?'analysis.':job.kind==='transfer'?'transfer.':'backup.')+action,{job_id:job.job_id});feedback('操作已提交。');await refresh();}catch(error){feedback(describe(error),true);}finally{button.disabled=false;}};actions.append(button);}
          row.append(actions);node('jobs').append(row);
        }
        if (node('library').value) {const c=await invoke('media-library.analysis.coverage',{library_id:node('library').value});node('coverage').textContent='共 '+c.discovered+' 项 · 已登记 '+c.registered+' · 已校验 '+c.hash_verified+' · 技术信息 '+c.technical_ready+' · 代理 '+c.proxy_ready+'；未知项保留待处理。';}
      } catch(error) {feedback(describe(error),true);}
    }
    node('mode').addEventListener('change',modeChanged);
    node('library').addEventListener('change',()=>void refresh());
    node('refresh').addEventListener('click',()=>void refresh());
    node('prepare').addEventListener('click',async()=>{if(busy||!node('library').value)return;busy=true;node('prepare').disabled=true;try{await invoke('media-library.analysis.library.start',{library_id:node('library').value,proxy:node('proxy').checked});feedback('已提交后台校验，可刷新查看进度。');await refresh();}catch(error){feedback(describe(error),true);}finally{busy=false;node('prepare').disabled=false;}});
    node('plan').addEventListener('click',()=>void run('plan'));
    node('form').addEventListener('submit',event=>{event.preventDefault();void run('submit');});
    modeChanged();
    return {refresh};
  }};
})();
