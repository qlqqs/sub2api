// All API and non-local requests are intercepted. No real login or inference.
const { chromium } = require('../oauth-import/node_modules/playwright-core')
const { createServer } = require(process.cwd() + '/node_modules/vite')
const vue = require(process.cwd() + '/node_modules/@vitejs/plugin-vue')
;(async () => {
 const server = await createServer({root:process.cwd(),configFile:false,plugins:[vue()],resolve:{alias:{'@':process.cwd()+'/src'}},server:{host:'127.0.0.1',port:56831,strictPort:true},cacheDir:'/tmp/pool-control-vite',optimizeDeps:{noDiscovery:true,include:['vue','vue-router','vue-i18n','axios','pinia','@vueuse/core']}})
 let browser
 try {
  await server.listen()
  browser=await chromium.launch({headless:true,executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH})
  const page=await browser.newPage({viewport:{width:1100,height:950},locale:'zh-CN'})
  const errors=[];page.on('pageerror',e=>errors.push(e.message));let saves=0
  await page.route('**/*',async route=>{
   const u=new URL(route.request().url())
   if(u.hostname!=='127.0.0.1')return route.abort()
   if(u.pathname==='/demo')return route.fulfill({contentType:'text/html',body:await server.transformIndexHtml('/demo',`<!doctype html><html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><body><div id="app"></div><script type="module">import {createApp,h} from 'vue';import {createPinia} from 'pinia';import {i18n,initI18n} from '/src/i18n/index.ts';import Dialog from '/src/components/common/BaseDialog.vue';import Config from '/src/components/admin/plugin/SchedulingControlConfig.vue';import '/src/style.css';await initI18n();createApp({render(){return h(Dialog,{show:true,title:'分层调度控制',width:'full'},{default:()=>h(Config,{pluginId:7})})}}).use(createPinia()).use(i18n).mount('#app')</script></body></html>`)})
   if(u.pathname.startsWith('/api/')){
    let data={}
    if(u.pathname.endsWith('/config')){
     data={tiers:[{name:'第一层',account_ids:[1,2]},{name:'第二层',account_ids:[3]}],probe_seconds:60,priority_step:10,weight_boost:2}
     if(route.request().method()==='PUT'){
      const c=route.request().postDataJSON()
      if(c.tiers[0].account_ids.join(',')!=='3'||c.tiers[1].account_ids.join(',')!=='1,2')throw Error('tier order was not saved')
      saves++
     }
    }else if(u.pathname.endsWith('/accounts'))data={items:[1,2,3,4].map(id=>({id,name:'模拟账号 '+id})),page_size:100,total:4}
    else if(u.pathname.endsWith('/status'))data={healthy:true,message:'插件运行中',status_json:JSON.stringify({active_tier:0,accounts:[{id:1,priority:0,load_factor:10,reason:'active'},{id:2,priority:10,load_factor:5,reason:'probing'},{id:3,priority:0,load_factor:10,reason:'standby'}]})}
    else throw Error('Unexpected API '+u.pathname)
    return route.fulfill({json:{code:0,data}})
   }
   return route.continue()
  })
  await page.goto('http://127.0.0.1:56831/demo')
  await page.getByText('当前活动层级为第 1 层',{exact:true}).waitFor()
  for(const [name,width,dark] of [['desktop-light',1100,false],['desktop-dark',1100,true],['mobile-dark',390,true],['mobile-light',390,false]]){
   await page.setViewportSize({width,height:950})
   await page.evaluate(value=>document.documentElement.classList.toggle('dark',value),dark)
   await page.screenshot({path:`/tmp/pool-scheduling-tests-20261228/${name}.png`,fullPage:true})
   if(await page.evaluate(()=>document.documentElement.scrollWidth>window.innerWidth))throw Error('horizontal overflow '+name)
  }
  await page.getByRole('button',{name:'上移',exact:true}).nth(1).click()
  await Promise.all([page.waitForResponse(r=>r.url().endsWith('/config')&&r.request().method()==='PUT'),page.getByRole('button',{name:'保存',exact:true}).click()])
  if(saves!==1||errors.length)throw Error(JSON.stringify({saves,errors}))
  console.log('Shared config UI passed desktop/mobile, light/dark, tier reorder and mocked save')
 }finally{await browser?.close();await server.close()}
})().catch(error=>{console.error(error);process.exit(1)})
