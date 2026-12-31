import test from 'node:test'
import assert from 'node:assert/strict'
import { chromium } from 'playwright-core'
import { automate, loginActionDelay, totp } from './worker.mjs'

const input={email:'demo@example.com',password:'synthetic-password',totp:'JBSWY3DPEHPK3PXP',mail_url:'https://url.swyel.com/json/synthetic/demo@example.com',auth_url:'https://auth.openai.com/oauth/authorize?state=timing-state&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'}
const complete=`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=timing-state&code=synthetic-code'">Allow</button>`
async function fixture(t,route){
 const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
 t.after(()=>browser.close())
 const original=browser.newContext.bind(browser)
 let page
 const fields=[]
 browser.newContext=async options=>{
  const context=await original(options)
  await context.exposeBinding('recordInput',(_,value)=>fields.push(value))
  await context.addInitScript(()=>document.addEventListener('input',event=>{if(event.target instanceof HTMLInputElement)window.recordInput({type:event.target.type,value:event.target.value})},true))
  await context.route('**/*',route)
  context.on('page',value=>{page=value})
  return context
 }
 return {browser,page:()=>page,fields}
}

test('ordinary action delay remains between 500 and 1500 milliseconds',()=>{
 for(let i=0;i<200;i++){const delay=loginActionDelay();assert(Number.isInteger(delay));assert(delay>=500&&delay<=1500)}
})

test('existing automatic input and consent clicks retain their sequence with pacing',async t=>{
 const steps=[],marks=[]
 let last=Date.now()
 const f=await fixture(t,async route=>{
  const url=new URL(route.request().url())
  steps.push(url.pathname)
  if(url.pathname==='/oauth/authorize')return route.fulfill({contentType:'text/html',body:`<form onsubmit="event.preventDefault();location.href='/password'"><input type="email"><button>Continue</button></form>`})
  if(url.pathname==='/password')return route.fulfill({contentType:'text/html',body:`<form onsubmit="event.preventDefault();location.href='/consent'"><input type="password"><button>Continue</button></form>`})
  return route.fulfill({contentType:'text/html',body:complete})
 })
 const result=await automate(f.browser,input,{timeout:7000,interval:25,mailbox:async()=>null,actionDelay:()=>{marks.push(Date.now());return 100}})
 assert.equal(result.status,'authorized')
 assert.equal(result.code,'synthetic-code')
 assert.deepEqual(steps,['/oauth/authorize','/password','/consent'])
 assert.equal(marks.length,3)
 assert.deepEqual(f.fields.map(field=>field.value),[input.email,input.password])
 assert(Date.now()-last>=300)
})

test('navigation during a delay cannot send credentials to another origin',async t=>{
 const f=await fixture(t,async route=>{
  if(new URL(route.request().url()).origin!=='https://auth.openai.com')return route.fulfill({contentType:'text/html',body:'<input type="email">'})
  return route.fulfill({contentType:'text/html',body:'<input type="email">'})
 })
 let changed=false
 const result=await automate(f.browser,input,{timeout:3000,mailbox:async()=>null,actionDelay:()=>{
  if(!changed){changed=true;void f.page().goto('https://other.example/signin').catch(()=>{})}
  return 200
 }})
 assert.equal(result.status,'manual_required')
 assert.equal(result.reason,'federated_login')
 assert.equal(f.fields.length,0)
})

test('cancelling during an action delay sends no form values',async t=>{
 const cancellation=new AbortController()
 const f=await fixture(t,route=>route.fulfill({contentType:'text/html',body:'<form><input type="email"><button>Continue</button></form>'}))
 const result=await automate(f.browser,input,{mailbox:async()=>null,signal:cancellation.signal,actionDelay:()=>{
  setTimeout(()=>cancellation.abort(),25)
  return 1500
 }})
 assert.equal(result.status,'timeout')
 assert.equal(f.fields.length,0)
})

test('2FA is generated after the action delay rather than before it',async t=>{
 const f=await fixture(t,async route=>{
  if(new URL(route.request().url()).pathname==='/oauth/authorize')return route.fulfill({contentType:'text/html',body:`<p>Enter the code from your authenticator app</p><form onsubmit="event.preventDefault();location.href='/consent?code='+document.querySelector('input').value"><input name="code"><button>Continue</button></form>`})
  observed=new URL(route.request().url()).searchParams.get('code')
  return route.fulfill({contentType:'text/html',body:complete})
 })
 const realNow=Date.now
 let now=realNow(),observed,actions=0
 t.after(()=>{Date.now=realNow})
 Date.now=()=>now
 const result=await automate(f.browser,input,{timeout:180000,interval:25,mailbox:async()=>null,actionDelay:()=>{
  if(actions++===0)now+=30000
  return 0
 }})
 assert.equal(result.status,'authorized')
 assert.equal(observed,totp(input.totp,now))
})

test('default production pacing still clicks consent automatically',async t=>{
 const f=await fixture(t,route=>route.fulfill({contentType:'text/html',body:complete}))
 const began=Date.now()
 const result=await automate(f.browser,input,{mailbox:async()=>null,interval:25,timeout:7000})
 assert.equal(result.status,'authorized')
 assert(Date.now()-began>=500)
})
