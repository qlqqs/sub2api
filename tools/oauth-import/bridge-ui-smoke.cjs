// Run from frontend/. Every API request is mocked and external traffic blocked.
const {chromium}=require('playwright-core')
const {createServer}=require(process.cwd()+'/node_modules/vite')
const vue=require(process.cwd()+'/node_modules/@vitejs/plugin-vue')
;(async()=>{
 const server=await createServer({root:process.cwd(),configFile:false,plugins:[vue()],resolve:{alias:{'@':process.cwd()+'/src'}},server:{host:'127.0.0.1',port:56832,strictPort:true},cacheDir:'/tmp/pool-bridge-vite',optimizeDeps:{noDiscovery:true,include:['vue','vue-router','vue-i18n','axios','pinia','@vueuse/core']}})
 let browser
 try{
  await server.listen();browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
  const page=await browser.newPage({locale:'zh-CN',viewport:{width:1100,height:950}})
  const errors=[];page.on('pageerror',e=>errors.push(e.message));let submitted=0,reconciled=0,job
  await page.route('**/*',async route=>{
   const u=new URL(route.request().url());if(u.hostname!=='127.0.0.1')return route.abort()
   if(u.pathname==='/demo')return route.fulfill({contentType:'text/html',body:await server.transformIndexHtml('/demo',`<!doctype html><html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><body><div id="app"></div><script type="module">import{createApp}from'vue';import{createPinia}from'pinia';import{i18n,initI18n}from'/src/i18n/index.ts';import Dialog from'/src/components/admin/account/OAuthImportDialog.vue';import'/src/style.css';await initI18n();createApp(Dialog,{proxies:[{id:101,name:'原固定代理',host:'proxy.example',port:20003,status:'active',protocol:'http'}],groups:[]}).use(createPinia()).use(i18n).mount('#app')</script></body></html>`)})
   if(u.pathname.startsWith('/api/')){
    if(u.pathname.endsWith('/capability'))return route.fulfill({json:{code:0,data:{available:true}}})
    if(route.request().method()==='POST'){
     if(u.pathname.endsWith('/reconcile')){
      reconciled++;job={...job,rows:job.rows.map(row=>({...row,state:'succeeded',reason:'',verification:'verified'}))}
     }else{
      submitted++;const input=route.request().postDataJSON()
      if(input.existing_mode!=='update'||input.workspace_id!=='team-id'||input.auto_relogin!==false)throw Error('incorrect integration options')
      job={id:input.id,done:true,total_rows:1,rows:[{line:1,email:'demo@example.com',state:'unconfirmed',reason:'cache_sync_pending',action:'updated',account_id:99,proxy_id:101,workspace_id:'team-id',verification:'pending'}]}
     }
    }
    return route.fulfill({json:{code:0,data:job}})
   }
   return route.continue()
  })
  await page.goto('http://127.0.0.1:56832/demo')
  await page.getByRole('heading',{name:'批量导入并授权'}).waitFor()
  await page.locator('textarea').fill('demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP----https://url.swyel.com/messages/synthetic/demo@example.com')
  await page.locator('#oauth-import-existing-mode').click()
  await page.getByRole('option',{name:'更新匹配账号的凭据',exact:true}).click()
  await page.locator('#oauth-import-workspace').fill('team-id')
  await page.locator('[data-testid="auto-proxies"] input[data-test="select-row"]').check()
  for(const [name,width,dark]of[['desktop-light',1100,false],['desktop-dark',1100,true],['mobile-dark',390,true],['mobile-light',390,false]]){
   await page.setViewportSize({width,height:950});await page.evaluate(v=>document.documentElement.classList.toggle('dark',v),dark)
   await page.locator('#oauth-import-existing-mode').scrollIntoViewIfNeeded()
   await page.screenshot({path:`/tmp/auth-bridge-tests-20261229/${name}.png`,fullPage:true})
   if(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth))throw Error('horizontal overflow '+name)
  }
  await page.getByRole('button',{name:'开始导入并授权',exact:true}).click()
  await page.getByText('待核对',{exact:true}).waitFor()
  if(await page.locator('textarea').count())throw Error('login input retained')
  await page.getByRole('button',{name:'核对保存结果',exact:true}).click()
  await page.getByText('保存结果已核对',{exact:true}).waitFor()
  await page.screenshot({path:'/tmp/auth-bridge-tests-20261229/reconciled-mobile.png',fullPage:true})
  if(submitted!==1||reconciled!==1||errors.length)throw Error(JSON.stringify({submitted,reconciled,errors}))
  console.log('Desktop/mobile, light/dark, fixed proxy, workspace target and reconciliation passed with mocked APIs')
 }finally{await browser?.close();await server.close()}
})().catch(error=>{console.error(error);process.exit(1)})
