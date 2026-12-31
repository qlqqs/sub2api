// Run from frontend/. All API calls and non-local browser requests are mocked.
const { chromium } = require('playwright-core')
const { createServer } = require(process.cwd() + '/node_modules/vite')
const vue = require(process.cwd() + '/node_modules/@vitejs/plugin-vue')
;(async () => {
  const server = await createServer({ root: process.cwd(), configFile: false, plugins: [vue()], resolve: { alias: { '@': process.cwd() + '/src' } }, server: { host: '127.0.0.1', port: 56830, strictPort: true }, cacheDir: '/tmp/pool-oauth-vite', optimizeDeps: { noDiscovery: true, include: ['vue', 'vue-router', 'vue-i18n', 'axios', 'pinia', '@vueuse/core'] } })
  let browser
  try {
    await server.listen()
    browser = await chromium.launch({ headless: true, executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH })
    const page = await browser.newPage({ viewport: { width: 1100, height: 950 }, locale: 'zh-CN' })
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    let submitted = 0, job
    await page.route('**/*', async route => {
      const u = new URL(route.request().url())
      if (u.hostname !== '127.0.0.1') return route.abort()
      if (u.pathname === '/demo') return route.fulfill({ contentType: 'text/html', body: await server.transformIndexHtml('/demo', `<!doctype html><html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><body><div id="app"></div><script type="module">import {createApp} from 'vue';import {createPinia} from 'pinia';import {i18n,initI18n} from '/src/i18n/index.ts';import Dialog from '/src/components/admin/account/OAuthImportDialog.vue';import '/src/style.css';await initI18n();createApp(Dialog,{proxies:[{id:101,name:"示例代理 A",host:"proxy.example",port:20003,status:"active",protocol:"http"},{id:102,name:"示例代理 B",host:"proxy.example",port:20004,status:"active",protocol:"http"}],groups:[{id:1,name:"测试分组",platform:"openai",rate_multiplier:1,status:"active"}]}).use(createPinia()).use(i18n).mount('#app')</script></body></html>`) })
      if (u.pathname.startsWith('/api/')) {
        if (u.pathname.endsWith('/capability')) return route.fulfill({ json: { code: 0, data: { available: true } } })
        if (route.request().method() === 'POST') {
          const plan = route.request().postDataJSON()
          if (plan.proxy_mode !== 'manual' || JSON.stringify(plan.proxy_assignments.map(r => r.proxy_id)) !== '[101,102,101]' || plan.auto_relogin !== false) throw Error('proxy assignments or default switch changed')
          submitted++
          job = { id: plan.id, done: true, rows: plan.proxy_assignments.map(row => ({ ...row, state: 'succeeded', account_id: row.line + 99 })) }
        }
        return route.fulfill({ json: { code: 0, data: job } })
      }
      return route.continue()
    })
    await page.goto('http://127.0.0.1:56830/demo')
    await page.getByRole('heading', { name: '批量导入并授权' }).waitFor()
    await page.screenshot({ path: '/tmp/pool-ui-reuse-inputs.png', fullPage: true })
    const text = ['one', 'two', 'three'].map(name => `${name}@example.com----synthetic-password----JBSWY3DPEHPK3PXP----https://url.swyel.com/messages/synthetic/${name}@example.com`).join('\n')
    await page.locator('textarea').fill(text)
    const choices = page.locator('[data-testid="auto-proxies"] input[data-test="select-row"]')
    await choices.nth(0).check()
    await choices.nth(1).check()
    await page.getByRole('button', { name: /上移.*示例代理 B/ }).click()
    await page.locator('[data-testid="auto-proxies"]').scrollIntoViewIfNeeded()
    await page.screenshot({ path: '/tmp/pool-ui-reuse-desktop-light.png', fullPage: true })
    await page.evaluate(() => document.documentElement.classList.add('dark'))
    await page.screenshot({ path: '/tmp/pool-ui-reuse-desktop-dark.png', fullPage: true })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.locator('[data-testid="auto-proxies"]').scrollIntoViewIfNeeded()
    await page.screenshot({ path: '/tmp/pool-ui-reuse-mobile-dark.png', fullPage: true })
    await page.evaluate(() => document.documentElement.classList.remove('dark'))
    await page.screenshot({ path: '/tmp/pool-ui-reuse-mobile-light.png', fullPage: true })
    if (await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth)) throw Error('mobile overflow')
    await page.locator('[data-testid="proxy-mode"] button').click()
    await page.getByRole('option', { name: '逐个手动分配', exact: true }).click()
    await page.getByRole('listbox').waitFor({ state: 'hidden' })
    for (const [line, name] of [[1, 'A'], [2, 'B'], [3, 'A']]) {
      await page.locator(`[data-testid="manual-proxy-${line}"] button`).click()
      await page.getByRole('option', { name: new RegExp(`示例代理 ${name}`) }).click()
      await page.getByRole('listbox').waitFor({ state: 'hidden' })
    }
    await page.getByRole('button', { name: '开始导入并授权', exact: true }).click()
    await page.getByText('导入成功', { exact: true }).first().waitFor()
    if (submitted !== 1 || errors.length) throw Error('UI errors ' + JSON.stringify(errors))
    if (await page.locator('textarea').count()) throw Error('credentials remain visible')
    console.log('Desktop/mobile, light/dark, shared selectors and simulated import passed')
  } finally { await browser?.close(); await server.close() }
})().catch(e => { console.error(e); process.exit(1) })
