/* Touch taps are distinct from mouse activation and camera gestures. */
window.createStationTouchInput = function(root, {resolve, onTap, onOutside, now=()=>performance.now()}) {
  const pointers=new Map();let lastTap=null,lastTouch=-Infinity;
  const reset=()=>{pointers.clear();lastTap=null;};
  function down(e){
    if(e.pointerType!=='touch')return;
    lastTouch=now();
    const station=resolve(e.target);
    pointers.set(e.pointerId,{station,x:e.clientX,y:e.clientY,time:now(),cancelled:false});
    if(pointers.size>1){for(const p of pointers.values())p.cancelled=true;lastTap=null;}
    if(!station){lastTap=null;onOutside(e.target);}
  }
  function move(e){
    const p=pointers.get(e.pointerId);if(!p)return;
    if(Math.hypot(e.clientX-p.x,e.clientY-p.y)>12){p.cancelled=true;lastTap=null;}
  }
  function up(e){
    const p=pointers.get(e.pointerId);if(!p)return;
    move(e);pointers.delete(e.pointerId);lastTouch=now();
    if(p.cancelled||!p.station||now()-p.time>600){lastTap=null;return;}
    const double=!!lastTap&&lastTap.station===p.station&&now()-lastTap.time<=360&&Math.hypot(e.clientX-lastTap.x,e.clientY-lastTap.y)<=24;
    lastTap=double?null:{station:p.station,time:now(),x:e.clientX,y:e.clientY};
    onTap(p.station,double);
  }
  function cancel(e){if(e.pointerType==='touch'){lastTouch=now();reset();}}
  const listeners={pointerdown:down,pointermove:move,pointerup:up,pointercancel:cancel};
  for(const [type,fn] of Object.entries(listeners))root.addEventListener(type,fn,{capture:true,passive:true});
  window.addEventListener('blur',reset);
  return {
    suppressClick(e){return e.pointerType==='touch'||e.sourceCapabilities?.firesTouchEvents||(!e.pointerType&&e.detail!==0&&now()-lastTouch<800);},
    reset,
    dispose(){reset();for(const [type,fn] of Object.entries(listeners))root.removeEventListener(type,fn,true);window.removeEventListener('blur',reset);},
  };
};

// Keep the touch target exposed even on a narrow phone or short landscape view.
window.placeTouchStationCard = function(marker,{width,height,cardWidth,cardHeight,top,bottom}) {
  const gap=8,clamp=(v,lo,hi)=>Math.max(lo,Math.min(hi,v));
  const right=marker.right+gap,left=marker.left-cardWidth-gap;
  if(right+cardWidth<=width-12||left>=12){
    const maxHeight=Math.max(0,height-top-bottom);
    return {x:right+cardWidth<=width-12?right:left,y:clamp(marker.top,top,height-bottom-Math.min(cardHeight,maxHeight)),maxHeight};
  }
  const above=Math.max(0,marker.top-gap-top),below=Math.max(0,height-bottom-marker.bottom-gap);
  const useAbove=above>=below,maxHeight=useAbove?above:below;
  return {x:clamp((marker.left+marker.right-cardWidth)/2,12,width-cardWidth-12),
    y:useAbove?marker.top-gap-Math.min(cardHeight,maxHeight):marker.bottom+gap,maxHeight};
};

/* Station presentation adapter: no polling, credentials, or equipment control. */
function globeStationProjection(viewer) {
  const C=Cesium;
  const controller=viewer.scene.screenSpaceCameraController;
  return {
    closed:()=>viewer.isDestroyed(),
    position:(lon,lat)=>C.Cartesian3.fromDegrees(lon,lat,20),
    screen(world){
      const alt=viewer.camera.positionCartographic.height;
      if(C.Cartesian3.distance(viewer.camera.positionWC,world)>=alt*5+50000)return null;
      return C.SceneTransforms.worldToWindowCoordinates(viewer.scene,world);
    },
    coordinates(x,y){
      const world=viewer.camera.pickEllipsoid(new C.Cartesian2(x,y),viewer.scene.globe.ellipsoid);
      if(!world)return null;
      const geo=C.Cartographic.fromCartesian(world);
      return [C.Math.toDegrees(geo.longitude),C.Math.toDegrees(geo.latitude)];
    },
    viewport:()=>viewer.canvas.getBoundingClientRect(),
    stamp:()=>Array.from(viewer.camera.viewMatrix).map(v=>v.toFixed(5)).join(','),
    show:()=>viewer.camera.positionCartographic.height<115000,
    get inputs(){return controller.enableInputs;},
    set inputs(value){controller.enableInputs=value;},
    render:()=>viewer.scene.requestRender(),
    onRender:update=>viewer.scene.postRender.addEventListener(update),
  };
}

window.createStationLayer = async function(viewer, suppliedConfig, editable=false, projection=globeStationProjection(viewer)) {
  const root=document.getElementById('app');
  const runtimeView=new URLSearchParams(location.search).get('shell')==='1';
  root.classList.toggle('gis-editing',editable);
  root.classList.toggle('android-client',new URLSearchParams(location.search).get('client')==='android');
  let config;
  if(suppliedConfig) config={schemaVersion:1,placement:'configured',...suppliedConfig};
  else {
    const response=await fetch('stations.json');
    if(!response.ok) throw new Error('站区配置加载失败');
    config=await response.json();
  }
  if(config.schemaVersion!==1 || !Array.isArray(config.stations) || config.stations.length>100) throw new Error('站区配置格式无效');
  const markerStyle=config.marker_style??'heat_station',markerSize=config.marker_size??48;
  if(!['heat_station','pin','dot'].includes(markerStyle)||![48,64,80].includes(markerSize))throw new Error('站标样式或大小无效');
  const ids=new Set();
  for(const s of config.stations){
    if(typeof s.id!=='string'||!s.id||ids.has(s.id)||typeof s.name!=='string'||!s.name||!validPosition(s.longitude,s.latitude)) throw new Error('站区名称、标识或坐标无效');
    ids.add(s.id);
    if(s.zones!==undefined){
      if(!Array.isArray(s.zones)||s.zones.length>16)throw new Error('分区配置无效');
      const zones=new Set();
      for(const z of s.zones){if(typeof z.id!=='string'||!z.id||zones.has(z.id)||typeof z.name!=='string'||!z.name.trim())throw new Error('分区名称或标识无效');zones.add(z.id);}
    }
  }
  if(projection.closed()) throw new Error('地图已关闭');
  const layer=document.createElement('div');layer.id='station-overlay';layer.setAttribute('aria-label','站区位置');
  layer.dataset.markerStyle=markerStyle;
  layer.style.setProperty('--station-marker-size',`${markerSize}px`);
  const card=document.createElement('section');card.id='station-card';card.hidden=true;
  card.setAttribute('role','region');card.setAttribute('aria-label','站区概况');
  const hint=document.createElement('div');hint.id='station-hint';hint.textContent=config.placement==='illustrative'?(runtimeView?'站区示意 · 悬浮查看':'站区示意 · 拖动调整位置 / 悬浮查看'):'悬浮查看站区概况';hint.setAttribute('role','status');hint.hidden=true;
  root.append(layer,card,hint);
  const storageKey='universal-hmi.gis.demo-station-positions.v1';
  let saved={};
  if(!runtimeView) try {const value=JSON.parse(localStorage.getItem(storageKey)||'{}');if(value&&typeof value==='object'&&!Array.isArray(value))saved=value;}catch { /* Browser storage is optional for this visual demo. */ }
  let active=null,closeTimer=0,entranceTimer=0,entrancePlayed=false,lastKey='',disposed=false;
  let touring=false,hideTimer=0,revealFrame=0,touchPinned=false,touchInput=null;
  let drag=null;
  let readings={};
  let cardEntries=[];
  let cardColumns=[];
  const positions=new Map();
  const coordinateGroups=new Map();
  const stations=config.stations.map((source,index)=>{
    const s={...source,original:[source.longitude,source.latitude]};
    const override=saved[s.id];
    if(config.placement==='illustrative'&&override&&validPosition(override.longitude,override.latitude))Object.assign(s,{longitude:override.longitude,latitude:override.latitude});
    s.world=projection.position(s.longitude,s.latitude);
    const button=document.createElement('button');button.className='station-marker';button.type='button';
    button.style.setProperty('--sprout-delay',`${Math.min(index,15)*90}ms`);
    button.dataset.stationId=s.id;button.setAttribute('aria-label',`${s.name}，查看站区概况`);
    if(runtimeView&&!editable&&s.target_screen_id)button.setAttribute('aria-label',s.name+'，打开工艺画面');
    button.setAttribute('aria-expanded','false');button.setAttribute('aria-controls','station-card');
    const icon=document.createElement(markerStyle==='heat_station'?'img':'span');icon.className='station-icon';
    if(markerStyle==='heat_station'){icon.src='station-pin.png';icon.alt='';icon.draggable=false;}
    else icon.setAttribute('aria-hidden','true');
    const label=document.createElement('span');label.className='station-name';label.textContent=s.name;
    button.append(icon,label);layer.append(button);s.button=button;
    button.addEventListener('pointerenter',event=>{if(event.pointerType==='touch')return;touchPinned=false;clearTimeout(closeTimer);if(!drag&&!touring)open(s);});
    button.addEventListener('pointerleave',scheduleClose);
    button.addEventListener('focus',()=>{if(button.matches(':focus-visible')&&!drag&&!touring)open(s);});
    button.addEventListener('blur',scheduleClose);
    button.addEventListener('click',event=>{if(touchInput?.suppressClick(event)){event.preventDefault();return;}if(s.suppressClick){s.suppressClick=false;event.preventDefault();return;}if(runtimeView&&!editable&&s.target_screen_id){parent.postMessage(JSON.stringify({type:'gis-open-station',id:s.id}),location.origin);return;}open(s);});
    if(editable){
      button.classList.add('is-movable');
      button.addEventListener('pointerdown',event=>startDrag(event,s));
      button.addEventListener('pointermove',moveDrag);
      button.addEventListener('pointerup',event=>endDrag(event,false));
      button.addEventListener('pointercancel',event=>endDrag(event,true));
      button.addEventListener('lostpointercapture',event=>endDrag(event,true));
    }
    return s;
  });
  refreshCoordinateGroups();
  if(runtimeView&&!editable)touchInput=window.createStationTouchInput(root,{
    resolve:target=>stations.find(s=>s.button===target.closest?.('.station-marker')),
    onTap:(s,double)=>{touchPinned=true;open(s);if(double&&s.target_screen_id)parent.postMessage(JSON.stringify({type:'gis-open-station',id:s.id}),location.origin);},
    onOutside:target=>{if(!card.contains(target))close();},
  });
  function validPosition(lon,lat){return Number.isFinite(lon)&&Number.isFinite(lat)&&lon>=-180&&lon<=180&&lat>=-85&&lat<=85;}
  function coordinateKey(s){return `${s.longitude},${s.latitude}`;}
  function refreshCoordinateGroups(){
    coordinateGroups.clear();
    for(const s of stations){
      const key=coordinateKey(s);
      if(!coordinateGroups.has(key))coordinateGroups.set(key,[]);
      coordinateGroups.get(key).push(s);
    }
    for(const group of coordinateGroups.values()){
      for(const [i,s] of group.entries()){
        const sharedMarker=group.length>1&&i===group.length-1;
        s.button.classList.toggle('is-colocated',sharedMarker);
        s.button.querySelector('.station-name').textContent=sharedMarker?`${s.name} 等 ${group.length} 站`:s.name;
      }
    }
  }
  function scheduleClose(event){if(touring||touchPinned||event?.pointerType==='touch')return;const pointer=event?.type==='pointerleave';clearTimeout(closeTimer);closeTimer=setTimeout(()=>{
    if(!drag&&!card.matches(':hover')&&!active?.button.matches(':hover')&&(pointer||(!card.contains(document.activeElement)&&!active?.button.matches(':focus-visible'))))close();
  },180);}
  function close(){touchPinned=false;clearTimeout(closeTimer);clearTimeout(hideTimer);cancelAnimationFrame(revealFrame);card.classList.remove('is-visible');active=null;refreshSelection();hideTimer=setTimeout(()=>{card.hidden=true;},260);}
  function refreshSelection(){for(const s of stations){s.button.classList.toggle('is-active',s===active);s.button.setAttribute('aria-expanded',String(s===active));}}
  function element(tag,className,text){const el=document.createElement(tag);if(className)el.className=className;if(text!==undefined)el.textContent=text;return el;}
  function buildCardEntry(s){
    const entry=element('article','station-card-entry');
    const head=element('div','station-card-head'),titles=element('div');
    titles.append(element('div','station-kicker','热力站 / 站区概况'),element('h2','',s.name));
    const badge=document.createElement('img');badge.src='station-pin.png';badge.alt='';badge.className='station-card-badge';
    head.append(badge,titles);
    const meta=element('div','station-meta');meta.append(element('span','station-data-status','数据待绑定'));
    if(config.placement==='illustrative')meta.append(element('span','station-placement','位置示意'));
    const zones=s.zones||[];
    entry.classList.toggle('has-zones',zones.length>0);
    const readings=element('div','station-readings');
    for(const [title,kind] of [['一次侧','primary'],['二次侧','secondary']]){
      const group=element('section',`station-circuit ${kind}`);
      group.append(element('h3','',title));
      const grid=element('div','station-temperature-grid');
      for(const [label,suffix] of [['供水温度','supply'],['回水温度','return']]){
        const metric=element('div','station-metric'),value=element('div','station-value');
        value.dataset.metric=`${kind}_${suffix}`;
        value.append(element('b','','—'),element('small','','°C'));
        metric.append(element('span','station-metric-label',label),value);grid.append(metric);
      }
      group.append(grid);readings.append(group);
    }
    const pressure=element('div','station-pressure'),pressureValue=element('div','station-value');
    pressureValue.dataset.metric='supply_pressure';
    pressureValue.append(element('b','','—'),element('small','','MPa'));
    pressure.append(element('span','','供水压力'),pressureValue);readings.append(pressure);
    if(zones.length || s.fields!==undefined){
      readings.replaceChildren();readings.classList.add('station-sections');
      const defaultFields=[
        {id:'primary_supply',name:'一次供温'},{id:'primary_return',name:'一次回温'},
        {id:'secondary_supply',name:'二次供温'},{id:'secondary_return',name:'二次回温'},
        {id:'supply_pressure',name:'供水压力'},
      ];
      function valueCell(metric,index){
        const value=element('div','station-value');
        value.dataset.metric=metric;value.dataset.section=String(index);
        value.append(element('b','','—'),element('small',''));
        return value;
      }
      const columns=zones[0]?.fields ?? defaultFields;
      const tabular=zones.length>0 && columns.length>0 && columns.length<=4 &&
        zones.every(zone=>{
          const fields=zone.fields ?? defaultFields;
          return fields.length===columns.length && fields.every((f,i)=>f.id===columns[i].id && f.name===columns[i].name);
        });
      for(const [index,section] of [s,...(tabular?[]:zones)].entries()){
        const fields=section.fields ?? defaultFields;
        if(!fields.length)continue;
        const block=element('section',index===0?'station-section station-common':'station-section');
        block.append(element('h3','',index===0?'站公共数据':section.name));
        const grid=element('div','station-zone-grid');
        for(const field of fields){
          const cell=element('div','station-zone-field');
          cell.append(element('span','station-metric-label',field.name),valueCell(field.id,index));
          grid.append(cell);
        }
        block.append(grid);readings.append(block);
      }
      if(tabular){
        const table=element('table','station-zone-table');
        const header=table.createTHead().insertRow();
        for(const label of ['分区',...columns.map(f=>f.name)]){
          const th=element('th','',label);th.scope='col';header.append(th);
        }
        const body=table.createTBody();
        zones.forEach((zone,i)=>{
          const row=body.insertRow(),name=element('th','',zone.name);
          name.scope='row';row.append(name);
          for(const field of columns)row.insertCell().append(valueCell(field.id,i+1));
        });
        readings.append(table);
        if(runtimeView&&!editable){
          const download=element('button','station-bind','导出分区表');download.type='button';
          download.addEventListener('click',()=>{
            const rows=Array.from(table.rows,row=>Array.from(row.cells,cell=>cell.textContent.trim()));
            parent.postMessage(JSON.stringify({type:'gis-export-table',name:s.name,rows}),location.origin);
          });
          meta.append(download);
        }
      }
    }
    const foot=element('div','station-foot');foot.append(element('span','','尚未接入实时测点'));
    if(editable){
      const bind=element('button','station-bind','绑定变量');bind.type='button';
      bind.addEventListener('click',()=>parent.postMessage(JSON.stringify({type:'gis-edit-station',id:s.id}),location.origin));
      foot.append(bind);
    }
    if(zones.length){head.append(meta);entry.append(head,readings,foot);}
    else entry.append(head,meta,readings,foot);
    return {station:s,entry};
  }
  function open(s){
    clearTimeout(hideTimer);cancelAnimationFrame(revealFrame);
    clearTimeout(closeTimer);
    if(active!==s || card.hidden){
      active=s;
      const colocated=coordinateGroups.get(coordinateKey(s)).filter(other=>other!==s);
      cardEntries=[s,...colocated].map(buildCardEntry);
      cardColumns=[];
    }
    card.hidden=false;refreshSelection();refreshReadings();positionCard();
    revealFrame=requestAnimationFrame(()=>{revealFrame=requestAnimationFrame(()=>card.classList.add('is-visible'));});
  }
  function refreshReadings(){
    if(!active)return;
    for(const {station,entry} of cardEntries){
      const sections=[station,...(station.zones||[])];
      const metrics=entry.querySelectorAll('[data-metric]');
      let count=0,good=0;
      for(const el of metrics){
        const bindings=sections[Number(el.dataset.section||0)]?.bindings||{};
        const id=bindings[el.dataset.metric],value=id&&readings[id];
        if(id)count++;
        const valid=value?.quality==='good';if(valid)good++;
        el.querySelector('b').textContent=valid?value.text:'—';
        el.querySelector('small').textContent=id?(value?.unit||''):'';
        el.title=id?(value?.tooltip||`点位 ID：${id}\n等待数据`):'未绑定';
        let status=el.querySelector('.metric-quality');
        if(!status){status=element('span','metric-quality');el.append(status);}
        status.textContent=id?(value?.status||'等待数据'):'未绑定';
        status.hidden=valid;
      }
      entry.querySelector('.station-data-status').textContent=count?`已绑定 ${count}/${metrics.length} 项`:'数据待绑定';
      entry.querySelector('.station-foot>span').textContent=count?`有效数据 ${good}/${count} 项`:'尚未接入实时测点';
    }
  }
  function setPosition(s,lon,lat){
    s.longitude=lon;s.latitude=lat;s.world=projection.position(lon,lat);
    lastKey='';update();projection.render();
  }
  function startDrag(event,s){
    if(event.button!==0||!event.isPrimary||drag||!root.classList.contains('map-ready'))return;
    const anchor=positions.get(s.id);if(!anchor)return;
    const rect=projection.viewport();
    drag={s,id:event.pointerId,x:event.clientX,y:event.clientY,
      offsetX:anchor.x-(event.clientX-rect.left),offsetY:anchor.y-(event.clientY-rect.top),
      original:[s.longitude,s.latitude],moved:false,valid:true,
      inputs:projection.inputs};
    s.suppressClick=false;
    projection.inputs=false;
    clearTimeout(closeTimer);s.button.setPointerCapture(event.pointerId);
    event.stopPropagation();
  }
  function moveDrag(event){
    if(!drag||event.pointerId!==drag.id)return;
    const d=drag;
    if(!d.moved&&Math.hypot(event.clientX-d.x,event.clientY-d.y)<5)return;
    if(!d.moved){d.moved=true;d.s.suppressClick=true;close();d.s.button.classList.add('is-dragging');root.classList.add('station-dragging');}
    const rect=projection.viewport();
    const x=event.clientX-rect.left+d.offsetX,y=event.clientY-rect.top+d.offsetY;
    d.valid=x>20&&x<rect.width-20&&y>80&&y<rect.height-42;
    const geo=d.valid&&projection.coordinates(x,y);
    d.valid=!!geo;
    if(geo){
      const [lon,lat]=geo;
      d.valid=validPosition(lon,lat);if(d.valid)setPosition(d.s,lon,lat);
    }
    hint.textContent=d.valid?'松开更新草稿 · Esc 取消':'此处无法放置 · 松开恢复原位置';
    event.preventDefault();event.stopPropagation();
  }
  function endDrag(event,cancel){
    if(!drag||(event&&event.pointerId!==drag.id))return;
    const d=drag;drag=null;
    projection.inputs=d.inputs;
    d.s.button.classList.remove('is-dragging');root.classList.remove('station-dragging');
    if(d.s.button.hasPointerCapture(d.id))d.s.button.releasePointerCapture(d.id);
    if(!d.moved)return;
    if(cancel||!d.valid){setPosition(d.s,...d.original);hint.textContent='已取消移动，恢复原位置';return;}
    refreshCoordinateGroups();
    if(editable) {parent.postMessage(JSON.stringify({type:'gis-stations-changed',config:exportConfig()}),location.origin);hint.textContent='位置已更新 · 请保存画面';}
  }
  function positionCard(){
    if(!active||card.hidden)return;
    const p=positions.get(active.id),w=root.clientWidth,h=root.clientHeight;if(!p)return;
    const android=root.classList.contains('android-client');
    const top=android?10:(runtimeView?(w<1000?120:84):66),bottom=android?104:66;
    const gap=42;
    const sharedMarker=coordinateGroups.get(coordinateKey(active)).at(-1).button;
    const splitGap=Math.max(gap,sharedMarker.offsetWidth/2+8);
    const bounds=[w-p.x-splitGap-12,p.x-splitGap-12];
    const split=cardEntries.length>1&&!android&&!touchPinned&&Math.min(...bounds)>=240;
    if(cardColumns.length!==(split?2:1)){
      const columns=split
        ? [cardEntries.filter((_,i)=>i%2===0),cardEntries.filter((_,i)=>i%2===1)]
        : [cardEntries];
      cardColumns=columns.map(entries=>{
        const column=element('div','station-card-column');
        column.classList.toggle('has-zoned-entry',entries.some(({station})=>station.zones?.length));
        column.append(...entries.map(({entry})=>entry));
        return column;
      });
      card.replaceChildren(...cardColumns);
    }
    const maxHeight=Math.max(40,android?Math.min(340,h*.52,h-top-bottom):h-top-bottom);
    cardColumns.forEach((column,i)=>{
      column.style.maxHeight=`${maxHeight}px`;
      column.style.maxWidth=split?`${bounds[i]}px`:'';
    });
    if(split){
      const [right,left]=cardColumns;
      const height=Math.max(right.offsetHeight,left.offsetHeight);
      const y=Math.max(top,Math.min(h-height-bottom,p.y-height*.4));
      right.style.left=`${p.x+splitGap}px`;
      left.style.left=`${p.x-splitGap-left.getBoundingClientRect().width}px`;
      right.style.top=left.style.top=`${y}px`;
      return;
    }
    const [column]=cardColumns,cw=column.offsetWidth,ch=column.offsetHeight;
    if(android||touchPinned){
      const rect=active.button.getBoundingClientRect(),base=root.getBoundingClientRect();
      const placed=window.placeTouchStationCard({left:rect.left-base.left,right:rect.right-base.left,top:rect.top-base.top,bottom:rect.bottom-base.top},
        {width:w,height:h,cardWidth:cw,cardHeight:ch,top,bottom});
      column.style.maxHeight=`${Math.min(maxHeight,placed.maxHeight)}px`;
      column.style.left=`${placed.x}px`;column.style.top=`${placed.y}px`;
      return;
    }
    let x=p.x+gap;if(x+cw>w-12)x=p.x-cw-gap;
    column.style.left=`${Math.max(12,Math.min(w-cw-12,x))}px`;
    column.style.top=`${Math.max(top,Math.min(h-ch-bottom,p.y-ch*.4))}px`;
  }
  function update(){
    if(disposed)return;
    const w=root.clientWidth,h=root.clientHeight;
    const ready=root.classList.contains('stations-ready');
    const key=`${ready}:${w}:${h}:${projection.stamp()}`;
    if(lastKey===key)return;lastKey=key;
    if(!ready){entrancePlayed=false;clearTimeout(entranceTimer);layer.classList.remove('station-entering');}
    const show=ready&&projection.show();layer.hidden=!show;hint.hidden=!show;
    if(!show){close();return;}
    for(const s of stations){
      const p=projection.screen(s.world);
      const visible=p&&p.x>20&&p.x<w-20&&p.y>80&&p.y<h-42;
      s.button.hidden=!visible;
      if(visible){positions.set(s.id,{x:p.x,y:p.y});s.button.style.transform=`translate(${p.x.toFixed(1)}px,${p.y.toFixed(1)}px)`;}
    }
    if(!entrancePlayed&&stations.some(s=>!s.button.hidden)){
      entrancePlayed=true;layer.classList.add('station-entering');
      entranceTimer=setTimeout(()=>layer.classList.remove('station-entering'),Math.min(stations.length,16)*90+650);
    }
    if(active?.button.hidden)close();
    positionCard();
  }
  const onReady=()=>{
    lastKey='';update();
  };root.addEventListener('stationsready',onReady);
  const removeRender=projection.onRender(update);
  const resize=new ResizeObserver(()=>{lastKey='';update();});resize.observe(root);
  const escape=event=>{if(event.key==='Escape'){if(drag){endDrag(null,true);event.preventDefault();}close();}};root.addEventListener('keydown',escape);
  card.addEventListener('pointerenter',()=>clearTimeout(closeTimer));card.addEventListener('pointerleave',scheduleClose);
  card.addEventListener('focusout',scheduleClose);
  const cancelDrag=()=>endDrag(null,true);
  const onVisibility=()=>{if(document.hidden){touchInput?.reset();cancelDrag();close();}};
  window.addEventListener('blur',cancelDrag);document.addEventListener('visibilitychange',onVisibility);
  onReady();projection.render();
  function exportConfig(){return {stations:stations.map(s=>({id:s.id,name:s.name,longitude:s.longitude,latitude:s.latitude,...(s.target_screen_id?{target_screen_id:s.target_screen_id}:{}),...(s.bindings?{bindings:{...s.bindings}}:{}),...(s.fields!==undefined?{fields:s.fields.map(f=>({...f}))}:{}),...(s.zones?{zones:s.zones.map(z=>({id:z.id,name:z.name,bindings:{...z.bindings},...(z.fields!==undefined?{fields:z.fields.map(f=>({...f}))}:{})}))}:{})}))};}
  if(runtimeView) parent.postMessage(JSON.stringify({type:'gis-stations-loaded',config:exportConfig()}),location.origin);
  return {setReadings(value){readings=value||{};refreshReadings();},
    get tourStops(){return stations.map(s=>({id:s.id,name:s.name,longitude:s.longitude,latitude:s.latitude}));},
    showTour(index){const s=stations[index];if(!s)return false;touring=true;lastKey='';update();open(s);return true;},
    releaseTour({hide=false}={}){touring=false;if(hide)close();},
    get state(){return {count:stations.length,visible:stations.filter(s=>!s.button.hidden&&!layer.hidden).length,active:active?.id||null,placement:config.placement,touring};},
    dispose(){touchInput?.dispose();cancelDrag();window.removeEventListener('blur',cancelDrag);document.removeEventListener('visibilitychange',onVisibility);disposed=true;clearTimeout(closeTimer);clearTimeout(hideTimer);cancelAnimationFrame(revealFrame);clearTimeout(entranceTimer);removeRender();root.removeEventListener('stationsready',onReady);resize.disconnect();root.removeEventListener('keydown',escape);layer.remove();card.remove();hint.remove();}};
};
