// Extract text in the browser. Never render the PDF, evaluate actions or fetch
// resources named by the document. Only the local CMap bundle can be read.
const MAX_BYTES=10*1024*1024, MAX_TEXT=1024*1024, MAX_PAGES=300;
let maps;
class LocalData {
  async fetch({kind,filename}){
    if(kind!=='cMapUrl')throw Error('Resource unavailable');
    maps??=fetch(new URL('./pdf-cmaps.json',import.meta.url),{redirect:'error',mode:'same-origin'})
      .then(r=>r.json()).catch(e=>{maps=null;throw e;});
    const all=await maps;
    if(!Object.hasOwn(all,filename))throw Error('Unknown CMap');
    return Uint8Array.from(atob(all[filename]),ch=>ch.charCodeAt(0));
  }
}
class PdfError extends Error {}

async function pageText(page){
  const {items}=await page.getTextContent();
  let text='',last=null;
  for(const item of items){
    if(typeof item.str!=='string')continue;
    // Some Japanese PDF fonts map e.g. 水 to a Kangxi radical. Normalizing
    // just that block preserves measurements such as m² and chemical formulas.
    const value=item.str.replace(/[\u2f00-\u2fd5]/g,ch=>ch.normalize('NFKC')).replace(/[\u0000-\u001f\ufffd]/g,' ');
    if(last&&value&&Math.abs(item.transform[5]-last.transform[5])>Math.max(2,item.height*.7)){
      text+='\n';
    }
    text+=value;
    if(item.hasEOL)text+='\n';
    last=item.hasEOL?null:item;
    if(text.length>MAX_TEXT)throw new PdfError('PDFの本文が長すぎます。必要なページに分けてください。');
  }
  return text.replace(/[ \t]+/g,' ').replace(/ *\n+ */g,'\n').trim();
}

export async function extractPDF(file,signal,progress){
  if(file.size>MAX_BYTES)throw new PdfError('PDFは1件10 MiB以内にしてください。');
  const header=new TextDecoder().decode(await file.slice(0,1024).arrayBuffer());
  if(!header.includes('%PDF-'))throw new PdfError('PDFの形式を確認してください。');
  const pdf=await import('./pdf.min.js');
  signal?.throwIfAborted();
  pdf.GlobalWorkerOptions.workerSrc=new URL('./pdf.worker.min.js',import.meta.url).href;
  const task=pdf.getDocument({
    data:new Uint8Array(await file.arrayBuffer()),useWorkerFetch:false,
    BinaryDataFactory:LocalData,cMapPacked:true,cMapUrl:new URL('./',import.meta.url).href,
    disableFontFace:true,useSystemFonts:false,useWasm:false,disableWorkerRendering:true,
    enableXfa:false,isEvalSupported:false,verbosity:0
  });
  let timer,abort;
  const stop=new Promise((_,reject)=>{
    timer=setTimeout(()=>reject(new PdfError('PDFの読み取りが時間切れになりました。ページを分けてください。')),60000);
    abort=()=>reject(new DOMException('中止','AbortError'));
    signal?.addEventListener('abort',abort,{once:true});
    if(signal?.aborted)abort();
  });
  async function extract(){
    const doc=await task.promise;
    if(doc.numPages>MAX_PAGES)throw new PdfError('PDFは300ページ以内に分けてください。');
    const pages=[], encoder=new TextEncoder();
    let size=0, blank=0;
    for(let n=1;n<=doc.numPages;n++){
      signal?.throwIfAborted();
      progress?.(n,doc.numPages);
      const page=await doc.getPage(n);
      let text;
      try{text=await pageText(page);}finally{page.cleanup();}
      if(!text)blank++;
      size+=encoder.encode(text).length+(n===1?0:1);
      if(size>MAX_TEXT)throw new PdfError('抽出した本文が1 MiBを超えました。ページを分けてください。');
      pages.push(text);
    }
    if(blank===pages.length||!pages.some(s=>/[\p{L}\p{N}]/u.test(s))){
      throw new PdfError('文字を読み取れません。画像だけのPDFは文字認識（OCR）をしてから選んでください。');
    }
    // Keep empty pages in their original positions, including leading blanks.
    return {text:pages.join('\f'),size,pages:pages.length,blank};
  }
  try{
    return await Promise.race([extract(),stop]);
  }catch(err){
    if(err instanceof PdfError||signal?.aborted)throw err;
    if(err?.name==='PasswordException')throw new PdfError('パスワード保護のないPDFを選んでください。');
    throw new PdfError('PDFを読み取れません。破損や保護の有無を確認してください。');
  }finally{
    clearTimeout(timer);
    signal?.removeEventListener('abort',abort);
    task.destroy().catch(()=>{});
  }
}
