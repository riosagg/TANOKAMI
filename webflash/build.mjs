import './check-node.mjs';
import {build} from 'esbuild';
import {readFileSync as read, writeFileSync as write, mkdirSync, renameSync, copyFileSync, readdirSync} from 'node:fs';
import {createHash} from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {resolve,join} from 'node:path';
import assert from 'node:assert/strict';

const out=resolve(process.argv[2]);
process.chdir(fileURLToPath(new URL('.',import.meta.url)));
// One app per chip and console. Only the bootloader and data partition
// change with capacity. Deduplicate the binary segments in the offline bundle.
const images={parts:{},profiles:{}};
function add(address,data){
  const sha256=createHash('sha256').update(data).digest('hex');
  images.parts[sha256]={address,encoded:data.toString('base64'),sha256};
  return sha256;
}
function checkApp(app){
  assert.ok(!/-----BEGIN (?:CERTIFICATE|.*PRIVATE KEY)-----[\r\n]+[A-Za-z0-9+/]{32}|soil-node-[0-9a-f]{10}|[A-Z]:\\[ -~]{2}/.test(app.toString('latin1')), 'unexpected installation data');
  // Two repetitive 64-character constants in the ESP32 crypto library.
  for (const token of app.toString('latin1').match(/[a-f0-9]{64}/g) || []) {
    const hash=createHash('sha256').update(token).digest('hex');
    assert.ok(['5534c7ed3385fd8f3c9e6cb86b7ac7d4344dadaa6bde3aeb9352d37803d06de5',
      'dde5b3b7ae647fbbf14665cf820d479543409d7ac6b01714e5c966d45ccd6807'].includes(hash),'unexpected hex data');
  }
}
for(const [chip,id,sizes] of [['c3',5,[4,8]],['s3',9,[4,8,16]]]){
  for(const link of ['usb','uart']){
    const file=name=>read(join(out,chip+'-'+link,name));
    const app=file('soil_node.ino.bin'), ota=file('boot_app0.bin');
    const merged=file('soil_node.ino.merged.bin');
    assert.equal(app[0],0xe9);
    assert.equal(app.readUInt16LE(12),id);
    assert.ok(app.includes('TANOKAMI_BOARD_READY') && app.includes('0.8.4') && app.includes('X-Tanokami-Probe-Limit') && app.includes('TANOKAMI_UPDATE_READY') && app.includes('X-Tanokami-Pins'));
    checkApp(app);
    assert.ok(app.length<=0x140000 && ota.length===8192 && ota.some(n=>n!==255));
    for(const mb of sizes){
      const boot=mb===4?file('soil_node.ino.bootloader.bin'):read(join(out,chip+'-'+mb+'.boot.bin'));
      const table=mb===4?file('soil_node.ino.partitions.bin'):read(join(out,mb+'.partitions.bin'));
      assert.equal(boot.readUInt16LE(12),id);
      assert.equal(boot[3]>>4,Math.log2(mb));
      assert.equal(boot[2],2);
      assert.ok(boot.length<=0x8000 && table.length<=4096);
      const end=mb*0x100000-0x10000;
      for(const [i,offset,size] of [[0,0x9000,0x5000],[1,0xe000,0x2000],[2,0x10000,0x140000],[3,0x150000,0x140000],[4,0x290000,end-0x290000],[5,end,0x10000]]) {
        assert.equal(table.readUInt32LE(i*32+4),offset);
        assert.equal(table.readUInt32LE(i*32+8),size);
      }
      const profile=chip.toUpperCase()+'-'+link+'-'+mb;
      images.profiles[profile]=[[0,boot],[0x8000,table],[0xe000,ota],[0x10000,app]].map(([address,data])=>{
        if(mb===4) assert.ok(merged.subarray(address,address+data.length).equals(data));
        return add(address,data);
      });
    }
  }
}
const dir='../dist/xiao-pages';
mkdirSync(dir,{recursive:true});
const assets=['index.html','install.js','install.css','_headers'];
const firmwareDocs=['firmware-notices.txt','firmware-source.zip'];
const files=[...assets,'usb-ports.js','xiao-wifi.js','xiao-licenses.txt',...firmwareDocs];
for(const file of readdirSync(dir,{withFileTypes:true})) assert.ok(file.isFile() && files.includes(file.name),'Unexpected Pages file');
const result=await build({absWorkingDir:process.cwd(),entryPoints:['./flash.mjs'],bundle:true,write:false,format:'esm',target:'chrome100',
  minify:true,banner:{js:'/* Third-party notices: xiao-licenses.txt */\nconst PUBLIC_IMAGES='+JSON.stringify(images)+';'}});
const licenses=['esptool-js/LICENSE','js-md5/LICENSE.txt','atob-lite/LICENSE.md','pako/LICENSE','pako/lib/zlib/deflate.js']
 .map(file=>file+'\n'+read('node_modules/'+file,'utf8').split('const { _tr_init')[0]).join('\n\n');
write(join(out,'release-images.json'),JSON.stringify(Object.fromEntries(Object.entries(images.profiles)
  .map(([profile,ids])=>[profile,ids.map(id=>[images.parts[id].address,id])]))));
execFileSync('python',['../scripts/firmware_distribution.py',out],{stdio:'inherit'});
for(const target of [dir,'../mockup']){
  function publish(name,data){
    const path=join(target,name), temp=path+'.'+process.pid+'.tmp';
    write(temp,data,{flag:'wx'});
    renameSync(temp,path);
  }
  for(const name of firmwareDocs) publish(name,read(join(out,name)));
  publish('xiao-wifi.js',result.outputFiles[0].contents);
  publish('xiao-licenses.txt',licenses);
}
copyFileSync('../mockup/usb-ports.js',dir+'/usb-ports.js');
for(const file of assets) copyFileSync(file,dir+'/'+file);
console.log('Pages and dashboard ready',Object.keys(images.profiles));
