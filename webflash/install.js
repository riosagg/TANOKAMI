import {flash} from './xiao-wifi.js?v=082';
const button=document.querySelector('#flash'),consent=document.querySelector('#consent');
const message=document.querySelector('[role=status]'),bar=document.querySelector('progress');
if(!window.isSecureContext || !navigator.serial) {
  message.textContent='PCのChromeまたはEdgeでHTTPSのページを開いてください。';
  consent.disabled=true;
} else {
  consent.onchange=()=>{button.disabled=!consent.checked;message.textContent='';};
  button.onclick=async()=>{
    if(!consent.checked||button.disabled) return;
    button.disabled=consent.disabled=true;
    message.textContent='書き込む基板のUSBポートを選んでください。';
    try {
      const port=await window.TanokamiPorts.select();
      const {label}=await flash(port,(text,pct)=>{
        message.textContent=text;
        bar.hidden=false;
        if(pct!=null) bar.value=pct;
      });
      message.textContent=label+'　書き込みと検証が完了しました。';
      document.querySelector('#next').hidden=false;
      button.textContent='書き込み完了';
    } catch(e) {
      message.textContent=e.name==='NotFoundError'?'USBの選択を取り消しました。':e.message;
      consent.disabled=false;
      consent.checked=false;
    } finally {bar.hidden=true;bar.removeAttribute('value');}
  };
}
