// Preferences are scoped to the current WebView origin. Keep OTPs, portal
// cookies and launcher grants out of bridge profiles.
export const bridgeApp = location.pathname.startsWith('/bridge-ui/');
export type LoginMode = 'phone' | 'email' | 'token';
const prefix = 'npc.login.';
export const lastMode = () => localStorage.getItem(prefix+'mode') as LoginMode | null;
export const savedAccount = (mode:'phone'|'email') => localStorage.getItem(prefix+mode) || '';
export const savedServer = () => localStorage.getItem(prefix+'server') || '';
export const remembersToken = () => localStorage.getItem(prefix+'remember')==='1';
export const rememberAccount = (mode:'phone'|'email', account:string) => {
  localStorage.setItem(prefix+mode,account.trim());
  localStorage.setItem(prefix+'mode',mode);
};

export function serviceOrigin(input:string): string {
  let raw = input.trim();
  if (!raw || /[\\\s?#@]/.test(raw)) throw Error('address');
  if (!/^https?:\/\//i.test(raw)) raw='https://'+raw;
  if (!/^https?:\/\/[^/]+\/?$/i.test(raw)) throw Error('address');
  let url: URL;
  try {url=new URL(raw);} catch {throw Error('address');}
  if (url.protocol!=='https:' && (bridgeApp || url.origin!==location.origin)) throw Error('address');
  if (url.username || url.password || url.port==='0' || (bridgeApp && url.origin===location.origin)) throw Error('address');
  return url.origin;
}

type StoredToken = {key: CryptoKey; iv: Uint8Array<ArrayBuffer>; ciphertext: ArrayBuffer; origin: string};
function database():Promise<IDBDatabase> {
  return new Promise((resolve,reject)=>{
    const open=indexedDB.open('npc-login-v1',1);
    open.onupgradeneeded=()=>open.result.createObjectStore('credentials');
    open.onerror=()=>reject(open.error);
    open.onblocked=()=>reject(Error('database blocked'));
    open.onsuccess=()=>resolve(open.result);
  });
}
async function credential(operation:'read'|'clear'|'write', value?:StoredToken):Promise<StoredToken|undefined> {
  const db=await database();
  try {
    return await new Promise((resolve,reject)=>{
      const tx=db.transaction('credentials',operation==='read'?'readonly':'readwrite');
      const store=tx.objectStore('credentials');
      const req=operation==='read' ? store.get('bridge') : operation==='clear' ? store.delete('bridge') : store.put(value,'bridge');
      tx.oncomplete=()=>resolve(operation==='read'? req.result : undefined);
      tx.onabort=()=>reject(tx.error);
    });
  } finally {db.close();}
}

const encode=(text:string)=>new TextEncoder().encode(text);
export async function readBridgeToken(origin:string):Promise<string> {
  if (!remembersToken() || origin!==savedServer()) return '';
  const saved=await credential('read');
  if (!saved || saved.origin!==origin) return '';
  const plain=await crypto.subtle.decrypt({name:'AES-GCM',iv:saved.iv,additionalData:encode(origin)},saved.key,saved.ciphertext);
  return new TextDecoder().decode(plain);
}

export async function forgetToken() {
  localStorage.removeItem(prefix+'remember');
  await credential('clear');
}

export async function saveBridge(origin:string,token:string,remember:boolean) {
  if (remember) {
    const key=await crypto.subtle.generateKey({name:'AES-GCM',length:256},false,['encrypt','decrypt']);
    const iv=crypto.getRandomValues(new Uint8Array(12));
    const ciphertext=await crypto.subtle.encrypt({name:'AES-GCM',iv,additionalData:encode(origin)},key,encode(token));
    await credential('write',{key,iv,ciphertext,origin});
    localStorage.setItem(prefix+'remember','1');
  } else if (remembersToken()) {
    await forgetToken();
  }
  localStorage.setItem(prefix+'server',origin);
  localStorage.setItem(prefix+'mode','token');
}

export async function validateBridge(origin:string,token:string, signal?:AbortSignal) {
  if (serviceOrigin(origin)!==origin || !token || /^npc-(?:local|session)-/.test(token)) throw Error('invalid');
  const res=await fetch(origin+'/api/v1/status',{
    headers:{Authorization:'Bearer '+token},credentials:'omit',redirect:'error',
    cache:'no-store',referrerPolicy:'no-referrer',signal:signal ?? AbortSignal.timeout(12000)
  });
  if (res.status===401 || res.status===403) throw Error('invalid');
  if (!res.ok || !res.headers.get('content-type')?.includes('application/json')) throw Error('unavailable');
  const data=await res.json();
  if (!data?.ok || typeof data.data?.version!=='string' || typeof data.data?.uptime_seconds!=='number') throw Error('unavailable');
}

export async function forgetProfile(mode:LoginMode) {
  if (mode==='token') {
    if (remembersToken()) await forgetToken();
    localStorage.removeItem(prefix+'server');
  } else localStorage.removeItem(prefix+mode);
  if (lastMode()===mode) localStorage.removeItem(prefix+'mode');
}
