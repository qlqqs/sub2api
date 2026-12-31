const {chromium}=require(process.cwd()+'/../tools/oauth-import/node_modules/playwright-core')
const root=process.cwd()
require('node:fs').mkdirSync('/tmp/pool-settings-tests',{recursive:true})
require('node:fs').mkdirSync('/tmp/pool-timeline-tests',{recursive:true})
const {createServer}=require(root+'/node_modules/vite')
const vue=require(root+'/node_modules/@vitejs/plugin-vue')
;(async()=>{
 const server=await createServer({root,configFile:false,plugins:[vue(),{name:'layout',resolveId(id){if(id==='virtual:fixture-layout')return '\0layout'},load(id){if(id==='\0layout')return 'export default {render(){return this.$slots.default()}}'}}],resolve:{alias:[{find:'@/components/layout/AppLayout.vue',replacement:'virtual:fixture-layout'},{find:'@',replacement:root+'/src'}]},server:{host:'127.0.0.1',port:56846,strictPort:true},cacheDir:'/tmp/pool-math-ui-vite-cache',optimizeDeps:{noDiscovery:true,include:['vue','vue-i18n','vue-router','pinia','axios','@vueuse/core']}})
 let browser
 try {
  await server.listen()
  browser=await chromium.launch({headless:true,executablePath:'/home/qlqq/.cache/ms-playwright/chromium_headless_shell-1260/chrome-headless-shell-linux64/chrome-headless-shell'})
  const page=await browser.newPage({locale:'zh-CN',viewport:{width:1360,height:980}})
  page.setDefaultTimeout(20000)
  const clockStart=Math.floor(Date.now()/(2*60000))*2*60000+30000
  await page.clock.install({time:new Date(clockStart)})
  const pageErrors=[];page.on('pageerror',e=>{pageErrors.push(e.message);console.log('pageerror',e.message)})
  let settings
  const windowNow=clockStart-10000
  let savedSettings={math_model:"gpt-6.3-astra",math_reasoning_effort:"low",math_enabled:false,poll_minutes:5,question:"6+4",expected_answer:"10",questions:[{question:"6+4",expected_answer:"10"}],auto_relogin_enabled:true}
  const account={id:1,name:'Shared',type:'oauth',platform:'openai',group_ids:[8,11],status:'active',schedulable:true,priority:1,concurrency:5,rate_multiplier:1,extra:{pool_math_status:'degraded'},created_at:'2026-01-01T00:00:00Z',updated_at:'2026-01-01T00:00:00Z'}
  await page.route('**/*',async route=>{
   const req=route.request(),u=new URL(req.url())
   if(u.hostname!=='127.0.0.1')return route.abort()
   if(u.pathname==='/accounts-demo'){
    const module='views/admin/AccountsView.vue'
    const app='createApp(Screen)'
    const doc='<!doctype html><html lang="zh"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><body><div id="app" style="height:100vh"></div><script type="module">import {createApp} from "vue";import {createPinia} from "pinia";import {createRouter,createMemoryHistory} from "vue-router";import {i18n,initI18n} from "/src/i18n/index.ts";import Screen from "/src/'+module+'";import "/src/style.css";await initI18n();const router=createRouter({history:createMemoryHistory(),routes:[{path:"/",component:{render(){return null}}}]});'+app+'.use(createPinia()).use(router).use(i18n).mount("#app")</script></body></html>'
    return route.fulfill({contentType:'text/html',body:await server.transformIndexHtml(u.pathname,doc)})
   }
   if(u.pathname.startsWith('/api/')){
    let data={}
    if(u.pathname.endsWith('/accounts'))data={items:[account,{...account,id:2,name:'对话账号 02',extra:{pool_math_status:'normal'}},{...account,id:3,name:'对话账号 03',extra:{}}],total:3,page_size:20,page:1,pages:1}
    else if(u.pathname.endsWith('/groups/all'))data=[{id:8,name:'Alpha'},{id:11,name:'Beta'},{id:13,name:'Empty'}]
    else if(u.pathname.includes('/proxies'))data=[]
    else if(u.pathname.endsWith('/status'))data={healthy:true,message:'运行中'}
    else if(u.pathname.endsWith('/pool-settings')){if(req.method()==='PUT'){settings=req.postDataJSON();savedSettings=settings}data=savedSettings}
    else if(u.pathname.endsWith('/pool-math-history')){
      const records=Array.from({length:8},(_,i)=>({status:i<2||i===4?'degraded':'normal',question:'6+4',expected_answer:'10',actual_answer:i<2||i===4?'11':'10',checked_at:new Date(windowNow-i*2*60000).toISOString()}))
      const history={'1':records,'2':records.map(r=>({...r,status:'normal',actual_answer:'10'})),'3':[]}
      const body=req.postDataJSON()
      data=Object.fromEntries(body.account_ids.map(id=>[id,body.summary_only?history[id].map(({status,checked_at})=>({status,checked_at})):history[id]]))
      if(body.summary_only && body.include_window)data={history:data,poll_minutes:2,server_time:(await page.evaluate(()=>new Date().toISOString()))}
    }
    return route.fulfill({json:{code:0,data}})
   }
   return route.continue()
  })
  const shot=async(name)=>page.screenshot({path:'/tmp/pool-settings-tests/'+name+'.png',animations:'disabled'})
  await page.goto('http://127.0.0.1:56846/accounts-demo')
  const bar=page.getByRole('button',{name:/查看 Shared 的检测结果/})
  await bar.waitFor()
  if(await bar.evaluate(b=>b.closest('td')?.colSpan)!==3)throw Error('footer columns')
  await bar.scrollIntoViewIfNeeded()
  if(await bar.locator('[data-status]').count()!==24)throw Error('expected 24 timeline slots')
  if(await bar.locator('[data-status]').last().getAttribute('data-status')!=='degraded')throw Error('current result missing')
  await page.screenshot({path:'/tmp/pool-timeline-tests/timeline-before.png',animations:'disabled'})
  await page.clock.fastForward(2*60000)
  await page.waitForFunction(()=>[...document.querySelectorAll('button')].find(b=>b.getAttribute('aria-label')?.startsWith('查看 Shared 的检测结果'))?.querySelector('span[aria-hidden]')?.lastElementChild?.getAttribute('data-status')==='empty')
  if(await bar.locator('[data-status]').nth(22).getAttribute('data-status')!=='degraded')throw Error('result did not move with time')
  await page.evaluate(()=>document.documentElement.classList.add('dark'))
  await page.screenshot({path:'/tmp/pool-timeline-tests/timeline-empty-newest.png',animations:'disabled'})
  await page.clock.fastForward(24*2*60000)
  await page.waitForFunction(()=>[...document.querySelectorAll('button')].find(b=>b.getAttribute('aria-label')?.startsWith('查看 Shared 的检测结果'))?.querySelectorAll('[data-status]:not([data-status="empty"])').length===0)
  await page.screenshot({path:'/tmp/pool-timeline-tests/timeline-aged-out.png',animations:'disabled'})

  await bar.click();await page.getByText('实际回答',{exact:true}).waitFor()
  await shot('check-history')
  await page.getByRole('button',{name:'关闭',exact:true}).click()
  await page.getByRole('button',{name:'号池设置',exact:true}).click()
  if(await page.locator('#pool-math-model').evaluate(e=>e.tagName)!=='INPUT')throw Error('model must be a manual text input')
  if(await page.locator('#pool-math-model').inputValue()!=='gpt-6.3-astra')throw Error('configured model missing')
  await page.locator('#pool-math-model').fill('custom-account-model')
  await page.locator('#pool-math-reasoning').click()
  await page.getByRole('option',{name:'medium',exact:true}).click()
  await page.locator('#pool-math-poll').fill('13')
  for (const [name,width,dark] of [['settings-desktop-light',1360,false],['settings-desktop-dark',1360,true],['settings-mobile-dark',390,true],['settings-mobile-light',390,false]]) {
   await page.setViewportSize({width,height:980})
   await page.evaluate(v=>document.documentElement.classList.toggle('dark',v),dark)
   await shot(name)
   if(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth))throw Error('settings overflow '+name)
  }
  if(!(await page.getByRole('tab',{name:'图画检测'}).isDisabled()))throw Error('image detection should be unavailable')
  await page.getByRole('tab',{name:'自动重新授权'}).click()
  await page.locator('#pool-auth').click()
  await Promise.all([page.waitForResponse(r=>r.url().endsWith('/pool-settings')&&r.request().method()==='PUT'),page.getByRole('button',{name:'保存',exact:true}).click()])
  if(settings.poll_minutes!==13||settings.auto_relogin_enabled!==false||settings.math_model!=='custom-account-model'||settings.math_reasoning_effort!=='medium')throw Error('settings payload')
  await page.getByRole('button',{name:'号池设置',exact:true}).click()
  if(await page.locator('#pool-math-model').inputValue()!=='custom-account-model')throw Error('saved model not restored')
  await page.getByRole('button',{name:'取消',exact:true}).click()
  await page.setViewportSize({width:390,height:844})
  await bar.waitFor()
  await bar.click();await page.getByText('实际回答',{exact:true}).waitFor()
  if(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth))throw Error('mobile overflow')
  if(pageErrors.length)throw Error(pageErrors.join('\n'))
  console.log('Browser passed account row colspan, history, 24 timestamp slots, empty periods and aged-out records, manual model and reasoning save/reopen, desktop/mobile and light/dark layouts. APIs mocked and external requests blocked.')
 }finally{await browser?.close();await server.close()}
})().catch(e=>{console.error(e);process.exitCode=1})
