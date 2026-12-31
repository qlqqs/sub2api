import test from 'node:test'
import assert from 'node:assert/strict'
import {chromium} from 'playwright-core'
import {automate,verificationActionDelay} from './worker.mjs'

const input={email:'demo@example.com',password:'synthetic-password',auth_url:'https://auth.openai.com/oauth/authorize?state=verification-state&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'}
const challengeOrigin='https://challenges.cloudflare.com'
const framePath='/cdn-cgi/challenge-platform/test/checkbox'
async function fixture(t,{closed=false,advance=true,origin=challengeOrigin,custom=false}={}){
 const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
 t.after(()=>browser.close())
 const original=browser.newContext.bind(browser)
 let page
 const clicks=[],values=[]
 browser.newContext=async options=>{
  const context=await original(options)
  await context.exposeBinding('clicked',()=>clicks.push(Date.now()))
  await context.exposeBinding('filled',(_,value)=>values.push(value))
  await context.addInitScript(()=>document.addEventListener('input',event=>{if(event.target instanceof HTMLInputElement&&event.target.type!=='checkbox')window.filled(event.target.value)},true))
  context.on('page',value=>{page=value})
  await context.route('**/*',async route=>{
   const u=new URL(route.request().url())
   if(u.origin===origin&&u.pathname===framePath){
    const checkbox=`${custom?'<style>input{display:none}label{display:block;width:200px;height:40px;padding:5px}</style>':''}<label><input type="checkbox" onchange="window.clicked();parent.postMessage('verified','https://auth.openai.com')">Verify you are human</label>`
    const body=closed?`<div id="host"></div><script>document.querySelector('#host').attachShadow({mode:'closed'}).innerHTML=${JSON.stringify(checkbox)}</script>`:checkbox
    return route.fulfill({contentType:'text/html',body:`<style>body{margin:0}input{width:24px;height:24px;margin:12px}</style>${body}`})
   }
   if(u.origin!=='https://auth.openai.com')return route.fulfill({contentType:'text/html',body:'<input type="checkbox">Other origin'})
   if(u.pathname==='/oauth/authorize')return route.fulfill({status:403,headers:{'cf-mitigated':'challenge'},contentType:'text/html',body:`<p>Security verification</p><iframe style="width:300px;height:65px;border:0;margin:40px" src="${origin}${framePath}"></iframe><script>addEventListener('message',event=>{if(event.origin===${JSON.stringify(origin)}&&event.data==='verified'&&${advance})location.href='/login'})</script>`})
   if(u.pathname==='/login')return route.fulfill({contentType:'text/html',body:`<form onsubmit="event.preventDefault();location.href='/consent'"><input type="email"><button>Continue</button></form>`})
   return route.fulfill({contentType:'text/html',body:`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=verification-state&code=synthetic-code'">Allow</button>`})
  })
  return context
 }
 return {browser,clicks,values,page:()=>page}
}

const options={mailbox:async()=>null,interval:25,actionDelay:()=>0,verificationDelay:()=>75,verificationTimeout:4000,timeout:8000}
test('verification click delay is 500 to 5000 milliseconds',()=>{
 for(let i=0;i<200;i++){const delay=verificationActionDelay();assert(Number.isInteger(delay));assert(delay>=500&&delay<=5000)}
})
for(const closed of [false,true])test(`verification checkbox click resumes the same login session, closed shadow=${closed}`,async t=>{
 const f=await fixture(t,{closed})
 let pendingTime
 const stages=[]
 const result=await automate(f.browser,input,{...options,onProgress:stage=>{stages.push(stage);if(stage==='verification_click_pending')pendingTime=Date.now()}})
 assert.equal(result.status,'authorized')
 assert.equal(f.clicks.length,1)
 assert(f.clicks[0]-pendingTime>=65)
 assert.deepEqual(f.values,[input.email])
 assert(stages.includes('verification_clicked'))
 assert(stages.indexOf('verification_clicked')<stages.indexOf('entering_email'))
})

test('an unresolved challenge is clicked at most once and never receives login data',async t=>{
 const f=await fixture(t,{advance:false})
 const result=await automate(f.browser,input,{...options,verificationTimeout:800})
 assert.equal(result.status,'manual_required');assert.equal(result.reason,'captcha_required');assert.equal(result.http_status,403)
 assert.equal(f.clicks.length,1);assert.equal(f.values.length,0)
})
test('verification cancellation during random waiting prevents the click',async t=>{
 const f=await fixture(t)
 const abort=new AbortController()
 const result=await automate(f.browser,input,{...options,signal:abort.signal,verificationDelay:()=>{setTimeout(()=>abort.abort(),25);return 5000}})
 assert.equal(result.status,'timeout');assert.equal(f.clicks.length,0);assert.equal(f.values.length,0)
})
test('an unknown challenge-frame origin receives no automatic click',{timeout:15000},async t=>{
 const f=await fixture(t,{origin:'https://other.example'})
 const result=await automate(f.browser,input,{...options,verificationTimeout:500})
 assert.equal(result.status,'manual_required');assert.equal(f.clicks.length,0);assert.equal(f.values.length,0)
})
test('top-level navigation during random waiting invalidates the verification click',async t=>{
 const f=await fixture(t)
 let moved=false
 const result=await automate(f.browser,input,{...options,verificationDelay:()=>{if(!moved){moved=true;void f.page().goto('https://other.example/login').catch(()=>{})}return 200}})
 assert.equal(result.status,'manual_required');assert.equal(result.reason,'federated_login');assert.equal(f.clicks.length,0);assert.equal(f.values.length,0)
})

test('provider checkbox styled through its visible label is clicked once',async t=>{
 const f=await fixture(t,{closed:true,custom:true})
 const result=await automate(f.browser,input,options)
 assert.equal(result.status,'authorized');assert.equal(f.clicks.length,1)
})
