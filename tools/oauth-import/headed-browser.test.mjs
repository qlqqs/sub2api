import test from 'node:test'
import assert from 'node:assert/strict'
import { access, mkdtemp, readdir, readFile, rm, stat } from 'node:fs/promises'
import { spawn } from 'node:child_process'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { chromium } from 'playwright-core'
import { createHeadedBrowser } from './headed-browser.mjs'
import { automate } from './worker.mjs'

const options = { skip: process.env.HEADED_BROWSER_TESTS !== '1' }
const executablePath = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH
const waitFor = async predicate => {
  for(let i=0;i<50;i++){if(await predicate())return;await new Promise(resolve=>setTimeout(resolve,100))}
  throw new Error('resource cleanup did not complete')
}
async function exists(path){try{await access(path);return true}catch{return false}}
async function processes(directory){
 const found=[]
 for(const id of await readdir('/proc')){
  if(!/^\d+$/.test(id))continue
  try{const args=await readFile(`/proc/${id}/cmdline`,'utf8');if(args.includes(directory))found.push(id)}catch{}
 }
 return found
}

test('headed runtime isolates and removes profiles and displays',options,async()=>{
 const runtimes=await Promise.all([createHeadedBrowser(chromium,{executablePath}),createHeadedBrowser(chromium,{executablePath})])
 try{
  assert.notEqual(runtimes[0].directory,runtimes[1].directory)
  for(const runtime of runtimes){
   const context=await runtime.browser.newContext({locale:'en-US'})
   const page=await context.newPage()
   await page.goto('data:text/html,<title>headed fixture</title><p>ready</p>')
   assert.equal(await page.title(),'headed fixture')
   assert(!/HeadlessChrome/.test(await page.evaluate(()=>navigator.userAgent)))
   assert.equal((await stat(join(runtime.directory,'client.auth'))).mode & 0o777,0o600)
   assert((await processes(runtime.directory)).length>0)
  }
 }finally{await Promise.all(runtimes.map(runtime=>runtime.close()))}
 for(const runtime of runtimes){assert.equal(await exists(runtime.directory),false);await waitFor(async()=>!(await processes(runtime.directory)).length)}
})

test('headed runtime cancels active and starting browsers',options,async()=>{
 const controller=new AbortController()
 const runtime=await createHeadedBrowser(chromium,{executablePath,signal:controller.signal})
 await runtime.browser.newContext({})
 controller.abort()
 await runtime.close()
 assert.equal(await exists(runtime.directory),false)
 await waitFor(async()=>!(await processes(runtime.directory)).length)
 const cancelled=new AbortController();cancelled.abort()
 await assert.rejects(createHeadedBrowser(chromium,{executablePath,signal:cancelled.signal}))
})

test('headed runtime cleans up after its worker is forcibly killed',options,async t=>{
 const script=`import {chromium} from 'playwright-core';import {createHeadedBrowser} from './headed-browser.mjs';const r=await createHeadedBrowser(chromium,{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH});await r.browser.newContext({});console.log(JSON.stringify({directory:r.directory}));setInterval(()=>{},1000);`
 const child=spawn(process.execPath,['--input-type=module','-e',script],{cwd:new URL('.',import.meta.url),stdio:['ignore','pipe','ignore']})
 t.after(()=>child.kill('SIGKILL'))
 let buffer=''
 const directory=await new Promise((resolve,reject)=>{
  const timer=setTimeout(()=>reject(new Error('fixture startup timed out')),20000)
  child.stdout.on('data',data=>{buffer+=data.toString();if(buffer.includes('\n')){clearTimeout(timer);try{resolve(JSON.parse(buffer.split('\n')[0]).directory)}catch(error){reject(error)}}})
  child.once('exit',()=>{clearTimeout(timer);reject(new Error('fixture exited early'))})
 })
 child.kill('SIGKILL')
 await waitFor(async()=>!(await exists(directory)))
 await waitFor(async()=>!(await processes(directory)).length)
})

test('missing display tools fail without retaining temporary files',options,async()=>{
 const directory=await mkdtemp(join(tmpdir(),'headed-failure-test-'))
 try{
  const script=`import {chromium} from 'playwright-core';import {createHeadedBrowser} from './headed-browser.mjs';try{await createHeadedBrowser(chromium)}catch{process.exitCode=0}`
  const child=spawn(process.execPath,['--input-type=module','-e',script],{cwd:new URL('.',import.meta.url),env:{...process.env,PATH:'/nonexistent',TMPDIR:directory},stdio:'ignore'})
  await new Promise(resolve=>child.once('exit',resolve))
  assert.deepEqual(await readdir(directory),[])
 }finally{await rm(directory,{recursive:true,force:true})}
})

test('headed browser completes a mocked OAuth authorization',options,async()=>{
 const runtime=await createHeadedBrowser(chromium,{executablePath})
 const original=runtime.browser.newContext.bind(runtime.browser)
 runtime.browser.newContext=async settings=>{
  const context=await original(settings)
  await context.route('**/*',route=>route.fulfill({contentType:'text/html',body:`<p>Authorize Codex access</p><button onclick="location.href='http://localhost:1455/auth/callback?state=synthetic&code=synthetic-code'">Allow</button>`}))
  return context
 }
 try{
  const result=await automate(runtime.browser,{auth_url:'https://auth.openai.com/oauth/authorize?state=synthetic&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback'},{actionDelay:()=>0,mailbox:async()=>null,interval:25,timeout:10000})
  assert.equal(result.status,'authorized');assert.equal(result.code,'synthetic-code')
 }finally{await runtime.close()}
 assert.equal(await exists(runtime.directory),false)
})

test('worker interruption closes its headed runtime',options,async t=>{
 for(const signal of ['SIGINT','SIGTERM']){
  const before=new Set((await readdir(tmpdir())).filter(name=>name.startsWith('oauth-browser-')))
  const child=spawn(process.execPath,['worker.mjs'],{cwd:new URL('.',import.meta.url),stdio:['pipe','ignore','pipe']})
  t.after(()=>child.kill('SIGKILL'))
  const exited=new Promise(resolve=>child.once('exit',(code,sig)=>resolve({code,sig})))
  const ready=new Promise((resolve,reject)=>{
   let text=''
   const timer=setTimeout(()=>reject(new Error('worker did not start its browser')),20000)
   child.stderr.on('data',data=>{text+=data.toString();if(text.includes('"stage":"mailbox_check"')){clearTimeout(timer);resolve()}})
   child.once('exit',()=>{clearTimeout(timer);reject(new Error('worker exited before cancellation'))})
  })
  child.stdin.end(JSON.stringify({auth_url:'https://auth.openai.com/oauth/authorize?state=synthetic&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback',email:'demo@example.com',password:'synthetic',mail_url:'https://url.swyel.com/json/synthetic/demo@example.com'}))
  await ready
  child.kill(signal)
  const result=await exited
  assert.equal(result.code,1)
  await waitFor(async()=>(await readdir(tmpdir())).filter(name=>name.startsWith('oauth-browser-')&&!before.has(name)).length===0)
 }
})
