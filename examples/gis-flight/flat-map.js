/* Offline map for surfaces without a working WebGL rendering context. */
window.startDalianFlatMap = async function(initial={}) {
  const root=document.getElementById('app');
  const globe=document.getElementById('globe');
  const loading=document.getElementById('loading');
  const params=new URLSearchParams(location.search);
  const embedded=params.get('shell')==='1';
  root.classList.add('flat-map');
  root.classList.toggle('in-shell',embedded);
  if(params.get('embed')==='1')document.getElementById('embed-link').hidden=true;
  document.getElementById('tour-controls').hidden=true;
  const image=new Image();
  image.src='startup-map.webp';
  const readJSON=async file=>{
    const response=await fetch(file);
    if(!response.ok)throw new Error('无法读取 '+file);
    return response.json();
  };
  const [preview,districts]=await Promise.all([
    readJSON('startup-map.json'),readJSON('dalian-districts.geojson'),image.decode(),
  ]);
  const [west,south,east,north]=preview.bounds;
  const canvas=document.createElement('canvas');
  canvas.tabIndex=0;
  canvas.setAttribute('aria-label','二维卫星地图，拖动平移，滚轮或加减键缩放');
  canvas.className='flat-map-canvas';
  const draw=canvas.getContext('2d');
  if(!draw)throw new Error('浏览器无法创建二维地图画布');
  globe.replaceChildren(canvas);
  const callbacks=new Set();
  let width=1,height=1,zoom=1,configZoom=1,dx=0,dy=0,stamp=0,frame=0,drag=null,disposed=false;
  let stationLayer,stationRevision=0,readings=initial.readings||{};
  let viewport={left:0,top:0,width:1,height:1};
  const clamp=(x,min,max)=>Math.max(min,Math.min(max,x));
  const locationOnMap=(lon,lat)=>({
    x:viewport.left+(lon-west)/(east-west)*viewport.width,
    y:viewport.top+(north-lat)/(north-south)*viewport.height,
  });
  function measure(){
    const scale=Math.min(width/image.naturalWidth,height/image.naturalHeight)*zoom*configZoom;
    const w=image.naturalWidth*scale,h=image.naturalHeight*scale;
    dx=clamp(dx,-(width+w)/2+Math.min(80,width/2),(width+w)/2-Math.min(80,width/2));
    dy=clamp(dy,-(height+h)/2+Math.min(80,height/2),(height+h)/2-Math.min(80,height/2));
    viewport={left:(width-w)/2+dx,top:(height-h)/2+dy,width:w,height:h};
  }
  function render(){
    frame=0;
    width=Math.max(1,globe.clientWidth);height=Math.max(1,globe.clientHeight);
    const ratio=Math.min(window.devicePixelRatio||1,2);
    const w=Math.round(width*ratio),h=Math.round(height*ratio);
    if(canvas.width!==w||canvas.height!==h){canvas.width=w;canvas.height=h;}
    measure();
    draw.setTransform(ratio,0,0,ratio,0,0);
    draw.fillStyle='#142e42';draw.fillRect(0,0,width,height);
    draw.drawImage(image,viewport.left,viewport.top,viewport.width,viewport.height);
    draw.lineWidth=1.5;draw.strokeStyle='rgba(148,227,255,.85)';draw.fillStyle='rgba(56,165,230,.11)';
    for(const district of districts.features){
      draw.beginPath();
      for(const polygon of district.geometry.coordinates){
        for(const ring of polygon){
          ring.forEach(([lon,lat],i)=>{
            const p=locationOnMap(lon,lat);
            if(i)draw.lineTo(p.x,p.y);else draw.moveTo(p.x,p.y);
          });
          draw.closePath();
        }
      }
      draw.fill('evenodd');draw.stroke();
    }
    draw.font='600 16px sans-serif';draw.textAlign='center';draw.lineJoin='round';draw.lineWidth=4;
    draw.strokeStyle='#112d42';draw.fillStyle='white';
    for(const {properties:{name,label}} of districts.features){
      const p=locationOnMap(...label);
      draw.strokeText(name,p.x,p.y);draw.fillText(name,p.x,p.y);
    }
    stamp++;
    for(const redraw of callbacks)redraw();
  }
  function requestRender(){
    if(!frame&&!disposed)frame=requestAnimationFrame(render);
  }
  const projection={
    closed:()=>disposed,
    position:(lon,lat)=>[lon,lat],
    screen:point=>locationOnMap(...point),
    coordinates(x,y){
      const u=(x-viewport.left)/viewport.width,v=(y-viewport.top)/viewport.height;
      return u>=0&&u<=1&&v>=0&&v<=1?[west+u*(east-west),north-v*(north-south)]:null;
    },
    viewport:()=>canvas.getBoundingClientRect(),
    show:()=>true,stamp:()=>stamp,inputs:true,render:requestRender,
    onRender(callback){callbacks.add(callback);return ()=>callbacks.delete(callback);},
  };
  function adjustZoom(multiplier,x=width/2,y=height/2){
    const next=clamp(zoom*multiplier,.65,6);
    const ratio=next/zoom;
    dx=(dx+width/2-x)*ratio+x-width/2;
    dy=(dy+height/2-y)*ratio+y-height/2;
    zoom=next;requestRender();
  }
  canvas.addEventListener('wheel',event=>{
    if(!projection.inputs)return;
    event.preventDefault();
    adjustZoom(event.deltaY<0?1.2:1/1.2,event.offsetX,event.offsetY);
  },{passive:false});
  canvas.addEventListener('pointerdown',event=>{
    if(!projection.inputs||drag||event.button!==0)return;
    drag={id:event.pointerId,x:event.clientX,y:event.clientY};
    canvas.setPointerCapture(event.pointerId);
  });
  canvas.addEventListener('pointermove',event=>{
    if(!drag||drag.id!==event.pointerId||!projection.inputs)return;
    dx+=event.clientX-drag.x;dy+=event.clientY-drag.y;
    drag.x=event.clientX;drag.y=event.clientY;requestRender();
  });
  for(const type of ['pointerup','pointercancel','lostpointercapture']){
    canvas.addEventListener(type,event=>{if(drag?.id===event.pointerId)drag=null;});
  }
  canvas.addEventListener('keydown',event=>{
    if(!projection.inputs)return;
    switch(event.key){
      case '+':case '=':adjustZoom(1.2);break;
      case '-':adjustZoom(1/1.2);break;
      case '0':zoom=1;dx=dy=0;break;
      case 'ArrowUp':dy+=32;break;
      case 'ArrowDown':dy-=32;break;
      case 'ArrowLeft':dx+=32;break;
      case 'ArrowRight':dx-=32;break;
      default:return;
    }
    event.preventDefault();requestRender();
  });
  const resize=new ResizeObserver(requestRender);resize.observe(globe);
  function showMapError(error){
    const notice=document.getElementById('error');
    notice.textContent='地图加载失败：'+error.message;
    notice.hidden=false;loading.hidden=true;
  }
  async function loadStations(config,editable){
    const revision=++stationRevision;
    const scale=config?.map_zoom??1;
    if(!Number.isFinite(scale)||scale<.5||scale>2.5)throw new Error('地图显示倍率须在 0.5 至 2.5 之间');
    stationLayer?.dispose();stationLayer=null;
    configZoom=scale;
    const layer=await window.createStationLayer(null,config,editable,projection);
    if(disposed||revision!==stationRevision){layer.dispose();return;}
    stationLayer=layer;layer.setReadings(readings);requestRender();
  }
  function onMessage(event){
    if(event.origin!==location.origin||event.source!==parent||disposed)return;
    let data;
    try{data=JSON.parse(event.data);}catch{return;}
    if(data.type==='gis-config')loadStations(data.config,data.editable===true).catch(showMapError);
    if(data.type==='gis-readings'&&data.readings&&typeof data.readings==='object'){
      readings=data.readings;stationLayer?.setReadings(readings);
    }
  }
  window.addEventListener('message',onMessage);
  window.addEventListener('pagehide',()=>{
    disposed=true;cancelAnimationFrame(frame);resize.disconnect();stationLayer?.dispose();
    window.removeEventListener('message',onMessage);
  },{once:true});
  root.classList.add('map-ready','stations-ready');
  document.getElementById('source-detail').textContent='二维地图 · Sentinel-2';
  document.getElementById('error').hidden=true;
  render();loading.hidden=true;
  window.gisDemo={get state(){return {mode:'2d',ready:!disposed,tilesLoaded:true,stations:stationLayer?.state};}};
  if(embedded)parent.postMessage(JSON.stringify({type:'gis-ready'}),location.origin);
  else await loadStations(null,false);
};
