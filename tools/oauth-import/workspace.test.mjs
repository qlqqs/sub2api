import test from 'node:test'
import assert from 'node:assert/strict'
import { chromium } from 'playwright-core'
import { workspaceChoice } from './workspace.mjs'
import { automate } from './worker.mjs'

const payload = workspaces => `<script type="application/json">${JSON.stringify({loaderData:{workspaces}})}</script>`
const catalog = [{id:'personal-id',kind:'personal'},{id:'team-id',type:'organization'}]
test('workspace catalog recognizes IDs and strips unrelated metadata',()=>{
 assert.deepEqual(workspaceChoice(payload([{...catalog[0],email:'private@example.com'},catalog[1]])),{selected:{id:'personal-id',kind:'personal'},workspaces:[{id:'personal-id',kind:'personal'},{id:'team-id',kind:'business'}]})
 assert.equal(workspaceChoice(payload(catalog),'team-id').selected.id,'team-id')
 assert.equal(workspaceChoice(payload(catalog),'missing').status,'workspace_not_found')
 assert.equal(workspaceChoice(payload([{id:'a',kind:'team'},{id:'b',kind:'business'}])).status,'workspace_required')
 assert.throws(()=>workspaceChoice(payload([{id:'same',kind:'personal'},{id:'same',kind:'team'}])))
 assert.throws(()=>workspaceChoice(payload([{id:'quote"id',kind:'personal'}])))
 assert.equal(workspaceChoice('<html>ordinary login</html>'),null)
})
test('React Router stream workspace data is read as JSON, never evaluated',()=>{
 const table=[{_1:2},'workspaces',[3,6],{_4:5,_7:8},'id','personal-id',{_4:9,_7:10},'kind','personal','team-id','team']
 const html=`<script>window.streamController.enqueue(${JSON.stringify(JSON.stringify(table)+'\n')});globalThis.untrustedExecuted=true;</script>`
 assert.equal(workspaceChoice(html,'team-id').selected.kind,'business')
 assert.equal(globalThis.untrustedExecuted,undefined)
 assert.throws(()=>workspaceChoice(payload(catalog)+payload([{id:'other',kind:'personal'}])))
})
for(const mode of ['target','default','missing','ambiguous']){
 test(`isolated browser workspace selection ${mode}`,async()=>{
  const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
  const original=browser.newContext.bind(browser);const selected=[];let passwordSubmissions=0
  const workspaces=mode==='ambiguous'?[{id:'a',kind:'team'},{id:'b',kind:'team'}]:catalog
  browser.newContext=async options=>{
   const context=await original(options)
   await context.route('**/*',async route=>{
    const url=new URL(route.request().url())
    assert.equal(url.origin,'https://auth.openai.com','every upstream request must remain mocked')
    let html
    if(url.pathname==='/oauth/authorize')html=`<form onsubmit="event.preventDefault();location.href='/workspaces'"><input type="password"><button>Continue</button></form>`
    else if(url.pathname==='/workspaces'){
     passwordSubmissions++
     html=payload(workspaces)+workspaces.map(w=>`<button data-workspace-id="${w.id}" onclick="location.href='/consent?id=${w.id}'">${w.id}</button>`).join('')
    }else{
     selected.push(url.searchParams.get('id'))
     html=`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=synthetic-state&code=synthetic-code'">Allow</button>`
    }
    await route.fulfill({contentType:'text/html',body:html})
   })
   return context
  }
  try{
   const result=await automate(browser,{email:'demo@example.com',password:'synthetic-password',workspace_id:mode==='target'?'team-id':mode==='missing'?'missing':'',auth_url:'https://auth.openai.com/oauth/authorize?state=synthetic-state&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'},{actionDelay:()=>0,timeout:7000,interval:25,mailbox:async()=>null})
   assert.equal(passwordSubmissions,1,'workspace handling must not repeat password submission')
   if(mode==='missing'||mode==='ambiguous'){
    assert.equal(result.status,mode==='missing'?'workspace_not_found':'workspace_required');assert.equal(selected.length,0)
   }else{
    assert.equal(result.status,'authorized');assert.deepEqual(selected,[mode==='target'?'team-id':'personal-id']);assert.equal(result.workspace_id,selected[0]);assert.equal(result.workspaces.length,2)
   }
  }finally{await browser.close()}
 })
}

test('workspace type selects a unique match and never falls back to another type',()=>{
 assert.equal(workspaceChoice(payload(catalog),'','business').selected.id,'team-id')
 assert.equal(workspaceChoice(payload(catalog),'','personal').selected.id,'personal-id')
 assert.equal(workspaceChoice(payload([catalog[0]]),'','business').status,'workspace_type_missing')
 assert.equal(workspaceChoice(payload([catalog[1]]),'','personal').status,'workspace_type_missing')
 assert.equal(workspaceChoice(payload([{id:'a',kind:'team'},{id:'b',kind:'business'},catalog[0]]),'','business').status,'workspace_required')
 assert.equal(workspaceChoice(payload(catalog),'personal-id','business').status,'workspace_type_mismatch')
 assert.equal(workspaceChoice(payload([{id:'a',kind:'unrecognized'}]),'','business').status,'workspace_type_unconfirmed')
 assert.throws(()=>workspaceChoice(payload(catalog),'','invalid'))
})

for (const preference of ['business','personal']) {
 test(`workspace type ${preference} is selected from authentication response metadata`,async()=>{
  const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
  const original=browser.newContext.bind(browser)
  const selected=[]
  browser.newContext=async options=>{
   const context=await original(options)
   await context.route('**/*',async route=>{
    const url=new URL(route.request().url())
    if(url.pathname==='/api/session')return route.fulfill({contentType:'application/json',body:JSON.stringify({'oai-client-auth-session':{workspaces:catalog}})})
    if(url.pathname==='/oauth/authorize')return route.fulfill({contentType:'text/html',body:`<body><script>fetch('/api/session').then(r=>r.json()).then(()=>{document.body.innerHTML=${JSON.stringify(catalog.map(w=>`<button data-workspace-id="${w.id}" onclick="location.href='/consent?id=${w.id}'">${w.id}</button>`).join(''))}})</script></body>`})
    selected.push(url.searchParams.get('id'))
    return route.fulfill({contentType:'text/html',body:`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=synthetic-state&code=synthetic-code'">Allow</button>`})
   })
   return context
  }
  try {
   const result=await automate(browser,{workspace_type:preference,auth_url:'https://auth.openai.com/oauth/authorize?state=synthetic-state&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'},{actionDelay:()=>0,mailbox:async()=>null,interval:25,timeout:7000})
   assert.equal(result.status,'authorized')
   assert.equal(result.workspace_kind,preference)
   assert.deepEqual(selected,[preference==='business'?'team-id':'personal-id'])
  } finally {await browser.close()}
 })
}

test('consent without a picker returns the catalog without claiming a workspace was selected',async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
 const original=browser.newContext.bind(browser)
 browser.newContext=async options=>{
  const context=await original(options)
  await context.route('**/*',route=>route.fulfill({contentType:'text/html',body:payload(catalog)+`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=synthetic&code=synthetic-code'">Allow</button>`}))
  return context
 }
 try {
  const result=await automate(browser,{workspace_type:'business',auth_url:'https://auth.openai.com/oauth/authorize?state=synthetic&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'},{actionDelay:()=>0,mailbox:async()=>null,interval:25,timeout:7000})
  assert.equal(result.status,'authorized')
  assert.equal(result.workspace_id,undefined)
  assert.equal(result.workspace_kind,undefined)
  assert.equal(result.workspaces.length,2)
 }finally{await browser.close()}
})
