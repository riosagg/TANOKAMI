// Live overview. Use the same selected node as the map, cards and trend chart.
window.TanokamiOverview = metrics => {
  const $ = selector => document.querySelector(selector);
  const make = (tag, text, cls) => {
    const el=document.createElement(tag);
    if(cls) el.className=cls;
    el.textContent=text;
    return el;
  };
  const {en, t} = window.TANOKAMI_I18N;
  const displayId = id => id.replace(/^node-(\d+)$/, t('子機 $1'));
  const hero=$('.hero'), head=make('div','','field-head'), stats=make('div','','field-stats');
  hero.append(head,stats);
  $('.data-head-right').prepend(make('span','前日同時刻比','change-label'));
  const consult=window.TanokamiConsult();
  let node, nodes, profiles=[], bands={}, prior={}, snapshot;
  function summary() {
    if(!node) return;
    const single=nodes.length===1;
    const crop=node.cropLabel||node.crop;
    const active=nodes.filter(n=>n.status==='online');
    const moist=active.filter(n=>Number.isFinite(n.values.moist));
    const known=moist.filter(n=>TanokamiCrops.ranges(profiles,[n]).moist);
    const outside=known.filter(n=>outsideBand(n,TanokamiCrops.ranges(profiles,[n]).moist));
    const time=String(snapshot.updated||'').replace(/^\d{4}-/,'').replace('-','/').slice(0,11);
    head.replaceChildren(make('strong',single&&crop?crop+window.TANOKAMI_I18N.t('の状況'):'圃場の状況'),make('span',time));
    function stat(label,value,unit) {
      const cell=make('div',label), number=make('b',value);
      number.append(make('small',' '+unit));
      cell.append(number);
      return cell;
    }
    const status=stat('稼働中の子機',active.length,'/ '+nodes.length+(en ? '' : ' 台'));
    if(single) {
      stats.replaceChildren(status,stat('測定項目',metrics.items().length,'項目'),stat('測定間隔',node.intervalMinutes??'—','分'));
    } else {
      const avg=moist.length?(moist.reduce((sum,n)=>sum+n.values.moist,0)/moist.length).toFixed(1):'—';
      const count=stat('水分が目安外',known.length?outside.length:'—','地点');
      if(outside.length)count.classList.add('outside');
      stats.replaceChildren(status,stat('平均土壌水分',avg,'%'),count);
    }
    hero.classList.toggle('field-summary',!window.TANOKAMI_PC_ONLY && active.length>0);
  }
  function outsideBand(n,band) {
    const value=n?.values?.moist;
    return n?.status==='online' && band && Number.isFinite(value) && (value<band[0]||value>band[1]);
  }
  function tiles() {
    for(const tile of document.querySelectorAll('.map-tiles button')){
      const n=nodes.find(item=>item.id===tile.dataset.node);
      tile.classList.toggle('outside',!!n&&!!outsideBand(n,TanokamiCrops.ranges(profiles,[n]).moist));
      if(n && nodes.length===1 && n.status==='online') {
        tile.querySelector('span').textContent=[n.cropLabel,displayId(n.id)].filter(Boolean).join('　/　');
        const info=$('#mapInfo');
        info.replaceChildren(make('b',displayId(n.id)),make('span','　・　オンライン'));
        if(n.signal && n.signal!=='—')info.append(make('span','　・　信号 '+n.signal));
        const water=metrics.items().find(m=>m.key==='moist');
        tile.querySelector('small')?.remove();
        if(water && water.delta!=='—')tile.append(make('small','前日比　'+water.delta));
      }
    }
  }
  // Only display a range comparison after a successful empty alert response.
  function compare() {
    const empty=$('.alert-list .alert-empty');
    if(!node||!empty||empty.classList.contains('unavailable'))return;
    const relevant=metrics.items().filter(m=>bands[m.key]&&Number.isFinite(node.values[m.key]));
    const item=relevant.find(m=>{
      const [lo,hi]=bands[m.key];
      return node.values[m.key]<lo||node.values[m.key]>hi;
    })||relevant[0];
    if(!item)return;
    const unit=item.unit;
    const label=make('b',displayId(node.id)+'　'+t(item.key==='ph'?'土壌 pH':item.name)+' ');
    const v=make('strong',item.number+unit);
    const [lo,hi]=bands[item.key];
    if(node.values[item.key]<lo||node.values[item.key]>hi)v.className='outside';
    label.append(v);
    if(item.quality.includes('参考'))label.append(make('small','参考値'));
    const target=TanokamiCrops.format(item.key,bands[item.key])+(item.key==='ec'?' '+unit:'');
    empty.classList.add('band-comparison');
    const range=make('span','登録した目安　'), change=make('span','前日同時刻比　');
    range.append(make('b',target));
    change.append(make('b',item.delta));
    empty.replaceChildren(label,range,change);
    $('#alertsTitle').textContent='目安との比較';
    $('#alertsCountText').textContent='未対応アラート 0件';
  }
  function refresh() {
    metrics.compare(prior,bands);
    summary();
    tiles();
    compare();
    consult.update(node,metrics.items());
  }
  return {
    select(current,all,data) {
      node=current; nodes=all; snapshot=data;
      prior={}; profiles=[]; bands={};
      hero.classList.remove('field-summary');
      $('.alert-list').replaceChildren();
      $('#alertsTitle').textContent='アラート';
      $('#alertsCount').hidden=true;
      summary();
      consult.update(node,metrics.items());
    },
    ranges(crops) {
      profiles=crops;
      bands=node?TanokamiCrops.ranges(crops,[node]):{};
      refresh();
    },
    previous(comparison) {
      const sameSample=!comparison?.measured_at || comparison.measured_at.slice(11,19)===node?.time;
      prior=sameSample ? comparison?.previous||{} : {};
      if(node?.sensorTimes && comparison?.measured_at) {
        for(const [key,time] of Object.entries(node.sensorTimes)) {
          if(time!==comparison.measured_at) delete prior[key];
        }
      }
      refresh();
    },
    compare,tiles
  };
};
