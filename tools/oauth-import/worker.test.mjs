import test from 'node:test'
import assert from 'node:assert/strict'
import { chromium } from 'playwright-core'
import { automate, mailCode, mailboxURL, totp } from './worker.mjs'

test('standard TOTP vectors and mailbox URL normalization',()=>{
  const seed='GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ'
  assert.equal(totp(seed,59000),'287082')
  assert.equal(totp(seed,1111111109000),'081804')
  assert.equal(mailboxURL('https://url.swyel.com/messages/synthetic/demo@example.com'),'https://url.swyel.com/json/synthetic/demo@example.com')
  assert.throws(()=>mailboxURL('https://url.swyel.com.evil.test/messages/key/demo@example.com'))
  assert.throws(()=>mailboxURL('http://localhost:8080/json/key/demo@example.com'))
})

test('mailbox rejects stale, repeated, unrelated and ambiguous messages',()=>{
 const now=Date.now()
 const msg={id:2,from:'OpenAI <noreply@tm.openai.com>',received_at:new Date(now).toISOString(),subject:'Your verification code',body:'Your login code is 123456'}
 assert.equal(mailCode(msg,1,now),'123456')
 assert.equal(mailCode(msg,2,now),null)
 assert.equal(mailCode({...msg,received_at:new Date(now-60000).toISOString()},1,now),null)
 assert.equal(mailCode({...msg,from:'noreply@openai.com.evil.test'},1,now),null)
 assert.equal(mailCode({...msg,body:'Use 123456 or 654321'},1,now),null)
 assert.equal(mailCode({...msg,body:'No code in the latest message'},1,now),null)
 assert.equal(mailCode({...msg,subject:'Newsletter',body:'123456'},1,now),null)
 assert.equal(mailCode({...msg,body:'<p>Code <b>123456</b></p>',is_html:true},1,now),'123456')
})

const input={email:'demo@example.com',password:'synthetic-password',totp:'JBSWY3DPEHPK3PXP',mail_url:'https://url.swyel.com/json/synthetic/demo@example.com',auth_url:'https://auth.openai.com/oauth/authorize?state=synthetic-state&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'}
const form=(content,next)=>`<html><body>${content}<script>document.querySelector('form')?.addEventListener('submit',e=>{e.preventDefault();location.href=${JSON.stringify(next)}})</script></body></html>`
const field=(type,name)=>`<form><input type="${type}" name="${name}"><button>Continue</button></form>`

for(const mode of ['totp','email','totp-no-mailbox','email-no-mailbox','captcha','wrong-state','federated']){
 test(`isolated browser login with ${mode}`,async()=>{
  const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
  const original=browser.newContext.bind(browser)
  const seen=[], filled=[], stages=[]
  browser.newContext=async opts=>{
   const context=await original(opts)
   await context.exposeBinding('record',(_,value)=>filled.push(value))
   await context.route('**/*',async route=>{
    const u=new URL(route.request().url());seen.push(u.origin)
    if(u.origin!=='https://auth.openai.com')return route.fulfill({status:200,body:'external provider'})
    let html
    if(u.pathname==='/oauth/authorize')html=form(field('email','username'),'/password')
    else if(u.pathname==='/password')html=form(field('password','password'),mode==='federated'?'https://accounts.example.com/signin':'/verify')
    else if(u.pathname==='/verify'){
     if(mode==='captcha')html='Verify you are human'
     else html=form((mode.startsWith('email')?'Check your email':'Enter the code from your authenticator app')+field('text','code'),'/consent')
    }else if(u.pathname==='/consent') html=`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=${mode==='wrong-state'?'wrong':'synthetic-state'}&code=synthetic-code'">Allow</button>`
    else html='unsupported'
    html=html.replace('<script>','<script>document.querySelector("input")?.addEventListener("change",e=>window.record({name:e.target.name,value:e.target.value}));')
    await route.fulfill({contentType:'text/html',body:html})
   })
   return context
  }
  let reads=0
  try{
   const noMailbox=mode.endsWith('-no-mailbox')
   const credentials=noMailbox?{...input,mail_url:''}:input
   const result=await automate(browser,credentials,{actionDelay:()=>0,verificationTimeout:150,onProgress:stage=>stages.push(stage),timeout: mode==='wrong-state'?1800:7000,interval:25,mailbox:async()=>({id:++reads,from:'noreply@openai.com',received_at:new Date().toISOString(),subject:'Your verification code',body:'123456'})})
   if(noMailbox){assert.equal(reads,0);assert(!stages.includes('mailbox_check'))}
   if(['totp','email','totp-no-mailbox'].includes(mode)){
    assert(stages.includes('entering_email'));assert(stages.includes('entering_password'));assert(stages.includes('authorized'));assert(!JSON.stringify(stages).includes(input.password));
    assert.equal(result.status,'authorized');assert.equal(result.code,'synthetic-code');assert.equal(result.state,'synthetic-state')
    assert(filled.some(f=>f.name==='username'&&f.value===input.email))
    assert(filled.some(f=>f.name==='password'&&f.value===input.password))
    assert(filled.some(f=>f.name==='code'&&/^\d{6}$/.test(f.value)))
   }else {
    assert.equal(result.status,'manual_required')
    if(mode==='email-no-mailbox'){assert.equal(result.reason,'mailbox_url_missing');assert(!filled.some(f=>f.name==='code'))}
   }
   assert(!seen.includes('http://localhost:1455'),'callback must be intercepted locally')
   if(mode==='federated') assert.equal(filled.filter(f=>f.name==='password').length,1)
  }finally{await browser.close()}
 })
}

test('mail API validates recipient and never follows redirects',async()=>{
 const originalFetch=globalThis.fetch
 const {readMailbox}=await import('./worker.mjs')
 try{
  let options
  globalThis.fetch=async (_url,opts)=>{options=opts;return new Response(JSON.stringify({email:'demo@example.com',has_message:false,message:null}),{status:200})}
  assert.equal(await readMailbox(input.mail_url),null)
  assert.equal(options.redirect,'error')
  globalThis.fetch=async()=>new Response(JSON.stringify({email:'other@example.com',has_message:true,message:{id:2}}),{status:200})
  await assert.rejects(()=>readMailbox(input.mail_url),/mail_unavailable/)
  globalThis.fetch=async()=>new Response('x'.repeat(2_000_001),{status:200})
  await assert.rejects(()=>readMailbox(input.mail_url),/mail_unavailable/)
 }finally{globalThis.fetch=originalFetch}
})


test('browser failure diagnostics never include raw errors',async()=>{
 const {browserFailureReason}=await import('./worker.mjs')
 assert.equal(browserFailureReason(new Error('net::ERR_PROXY_CONNECTION_FAILED https://secret.example'),'opening_authorization'),'proxy_connection_failed')
 assert.equal(browserFailureReason({name:'TimeoutError',message:'secret'},'opening_authorization'),'auth_navigation_timeout')
 assert.equal(browserFailureReason(new Error('secret'),'browser_starting'),'browser_launch_failed')
 assert.equal(browserFailureReason(new Error('secret'),'entering_password'),'auth_navigation_failed')
})

test('authorization HTTP 403 stops before submitting credentials',async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
 const original=browser.newContext.bind(browser)
 const stages=[]
 browser.newContext=async opts=>{
  const context=await original(opts)
  await context.route('**/*',route=>route.fulfill({status:403,contentType:'text/html',body:field('email','username')}))
  return context
 }
 try {
  const result=await automate(browser,input,{actionDelay:()=>0,mailbox:async()=>null,onProgress:stage=>stages.push(stage)})
  assert.equal(result.status,'browser_failed')
  assert.equal(result.reason,'auth_http_error')
  assert.equal(result.http_status,403)
  assert(stages.includes('opening_authorization'))
  assert(!stages.includes('entering_email'))
  assert(!stages.includes('entering_password'))
 } finally {await browser.close()}
})

test('challenge without a usable checkbox stops before login',async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
 const original=browser.newContext.bind(browser)
 const stages=[]
 browser.newContext=async opts=>{
  const context=await original(opts)
  await context.route('**/*',route=>route.fulfill({status:403,headers:{'cf-mitigated':'challenge'},contentType:'text/html',body:'<div>Security verification</div>'}))
  return context
 }
 try {
  const result=await automate(browser,input,{actionDelay:()=>0,verificationTimeout:150,interval:25,mailbox:async()=>null,onProgress:stage=>stages.push(stage)})
  assert.equal(result.status,'manual_required')
  assert.equal(result.reason,'captcha_required')
  assert.equal(result.http_status,403)
  assert(!stages.includes('entering_email'))
  assert(!stages.includes('entering_password'))
 } finally {await browser.close()}
})

for (const sequence of [[], ['totp'], ['mail'], ['totp','mail'], ['mail','totp']]) {
 for (const hasMailbox of [false, true]) {
  test(`page-driven login sequence ${sequence.join(' then ')||'password only'}, mailbox=${hasMailbox}`,async()=>{
   const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
   const original=browser.newContext.bind(browser)
   const filled=[],stages=[]
   browser.newContext=async opts=>{
    const context=await original(opts)
    await context.exposeBinding('record',(_,data)=>filled.push(data))
    await context.route('**/*',async route=>{
     const u=new URL(route.request().url())
     assert.equal(u.origin,'https://auth.openai.com')
     let html
     const next=step=>{const following=sequence[sequence.indexOf(step)+1];return following?'/'+following:'/consent'}
     if(u.pathname==='/oauth/authorize')html=form(field('email','username'),'/password')
     else if(u.pathname==='/password')html=form(field('password','password'),sequence.length?'/'+sequence[0]:'/consent')
     else if(u.pathname==='/totp')html=form('Enter the code from your authenticator app'+field('text','totp'),next('totp'))
     else if(u.pathname==='/mail')html=form('Check your email'+field('text','code'),next('mail'))
     else html=`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=synthetic-state&code=synthetic-code'">Allow</button>`
     html=html.replace('<script>','<script>document.querySelector("input")?.addEventListener("change",e=>window.record({name:e.target.name,value:e.target.value}));')
     await route.fulfill({contentType:'text/html',body:html})
    })
    return context
   }
   let reads=0
   try{
    const result=await automate(browser,{...input,mail_url:hasMailbox?input.mail_url:''},{actionDelay:()=>0,interval:25,timeout:10000,onProgress:stage=>stages.push(stage),mailbox:async()=>({id:++reads,from:'noreply@openai.com',received_at:new Date().toISOString(),subject:'Your verification code',body:'123456'})})
    const requiresMail=sequence.includes('mail')
    const completedSteps=requiresMail&&!hasMailbox?sequence.slice(0,sequence.indexOf('mail')):sequence
    assert.deepEqual(filled.map(f=>f.name),['username','password',...completedSteps.map(step=>step==='totp'?'totp':'code')])
    assert.equal(stages.includes('entering_totp'),completedSteps.includes('totp'))
    assert.equal(stages.includes('waiting_email'),requiresMail)
    if(!hasMailbox){assert.equal(reads,0);assert(!stages.includes('mailbox_check'))}
    if(!requiresMail||hasMailbox){assert.equal(result.status,'authorized');assert(stages.includes('consent'))}
    else {assert.equal(result.status,'manual_required');assert.equal(result.reason,'mailbox_url_missing');assert(!stages.includes('consent'))}
    if(completedSteps.includes('totp'))assert(filled.some(f=>f.name==='totp'&&/^\d{6}$/.test(f.value)))
    if(completedSteps.includes('mail')){assert(reads>=2);assert(filled.some(f=>f.name==='code'&&f.value==='123456'))}
   }finally{await browser.close()}
  })
 }
}
