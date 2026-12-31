import { createHmac } from 'node:crypto'
import { setTimeout as wait } from 'node:timers/promises'
import { pathToFileURL } from 'node:url'
import { chromium } from 'playwright-core'
import { workspaceChoice, selectWorkspace } from './workspace.mjs'
import { readAuthWorkspacePayload } from './vendor/gpt-auth-bridge/workspace-page.mjs'
import { createHeadedBrowser } from './headed-browser.mjs'

export function totp(seed, now = Date.now()) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  let bits = ''
  for (const char of seed.replaceAll(' ', '').toUpperCase()) {
    const index = alphabet.indexOf(char)
    if (index < 0) throw new Error('invalid_seed')
    bits += index.toString(2).padStart(5, '0')
  }
  const key = Buffer.from((bits.match(/.{8}/g) || []).map(b => parseInt(b, 2)))
  if (key.length < 10) throw new Error('invalid_seed')
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(now / 30000)))
  const digest = createHmac('sha1', key).update(counter).digest()
  const offset = digest.at(-1) & 15
  return String((digest.readUInt32BE(offset) & 0x7fffffff) % 1000000).padStart(6, '0')
}

export function mailboxURL(raw) {
  const u = new URL(raw)
  if (u.origin !== 'https://url.swyel.com' || u.username || u.password || u.search || u.hash) throw new Error('mail_unavailable')
  const parts = u.pathname.split('/')
  if (parts.length !== 4 || !['messages', 'json'].includes(parts[1]) || !parts[2] || !decodeURIComponent(parts[3]).includes('@')) throw new Error('mail_unavailable')
  parts[1] = 'json'
  u.pathname = parts.join('/')
  return u.href
}

export async function readMailbox(raw) {
  const url = mailboxURL(raw)
  const res = await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(10000), headers: { Accept: 'application/json' } })
  if (!res.ok) throw new Error('mail_unavailable')
  const reader = res.body.getReader()
  const chunks = []
  let size = 0
  try {
    for (;;) {
      const {done, value} = await reader.read()
      if (done) break
      size += value.length
      if (size > 2_000_000) throw new Error('mail_unavailable')
      chunks.push(Buffer.from(value))
    }
  } finally { await reader.cancel().catch(() => {}) }
  const data = JSON.parse(Buffer.concat(chunks).toString('utf8'))
  const inbox = decodeURIComponent(new URL(url).pathname.split('/').at(-1))
  if (typeof data.email !== 'string' || data.email.toLowerCase() !== inbox.toLowerCase() || typeof data.has_message !== 'boolean') throw new Error('mail_unavailable')
  return data.has_message ? data.message : null
}

// Only accept a new, recent OpenAI verification message with one unambiguous code.
export function mailCode(message, baselineID, startedAt, now = Date.now()) {
  if (!message || message.id == null || String(message.id) === String(baselineID)) return null
  const received = Date.parse(message.received_at)
  if (!Number.isFinite(received) || received < startedAt - 30000 || received > now + 60000) return null
  const from = String(message.from || '').toLowerCase()
  if (!/(?:^|[<\s])[\w.+-]+@(?:[a-z0-9-]+\.)*openai\.com(?:>|\s|$)/.test(from)) return null
  const clean = str => String(str || '').replace(/<(script|style)\b[^>]*>[\s\S]*?<\/\1>/gi, ' ').replace(/<[^>]+>/g, ' ').replace(/&nbsp;|&#160;/g, ' ')
  const text = `${clean(message.subject)}\n${clean(message.body)}`
  if (!/verification|verify|one.time|sign.in|log.in|验证码|验证代码|登录/i.test(text)) return null
  const codes = new Set(text.match(/(?<!\d)\d{6}(?!\d)/g) || [])
  return codes.size === 1 ? [...codes][0] : null
}

// Pace existing form actions without changing browser identity, proxy,
// selectors or the authorization sequence.
export function loginActionDelay() { return 500 + Math.floor(Math.random() * 1001) }
export function verificationActionDelay() { return 500 + Math.floor(Math.random() * 4501) }
const verificationText = /verify you are human|checking your browser|complete the captcha|确认您是真人|人机验证/i
function verificationFrame(frame, page) {
  try {
    const url = new URL(frame.url())
    return frame === page.mainFrame() ? url.origin === 'https://auth.openai.com' : url.origin === 'https://challenges.cloudflare.com' && url.pathname.startsWith('/cdn-cgi/challenge-platform/')
  } catch { return false }
}

// Read the rendered checkbox position in a provider-owned closed shadow tree.
// The DOM protocol is read-only here. Clicking still uses the ordinary mouse,
// and never sets checked, fabricates a token or changes challenge JavaScript.
async function closedCheckbox(frame, page, backendNodeId) {
  let session
  try {
    session = await page.context().newCDPSession(frame)
    let nodes = []
    if (backendNodeId) nodes = [backendNodeId]
    else {
      const {root} = await session.send('DOM.getDocument', {depth:-1,pierce:true})
      const pending = [root]
      for (let count=0; pending.length && count<5000; count++) {
        const node = pending.pop(), attributes = node.attributes || [], attrs = {}
        for (let i=0;i<attributes.length;i+=2) attrs[attributes[i]]=attributes[i+1]
        if (node.nodeName === 'INPUT' && attrs.type?.toLowerCase() === 'checkbox') nodes.push(node.backendNodeId)
        pending.push(...(node.children || []), ...(node.shadowRoots || []))
      }
    }
    const visible = []
    for (const id of nodes.slice(0,10)) {
      const {object} = await session.send('DOM.resolveNode',{backendNodeId:id})
      try {
        const result = await session.send('Runtime.callFunctionOn', {
          objectId:object.objectId,returnByValue:true,
          functionDeclaration:`function(){
            if(!this.isConnected||this.disabled||this.checked)return null;
            let target=this;
            const initial=this.getBoundingClientRect(),style=getComputedStyle(this);
            if(initial.width<8||initial.height<8||style.display==='none'||style.visibility==='hidden'||Number(style.opacity)===0){
              const labels=Array.from(this.labels||[]).filter(label=>{const r=label.getBoundingClientRect(),s=getComputedStyle(label);return r.width>=8&&r.height>=8&&s.visibility!=='hidden'&&s.display!=='none'&&Number(s.opacity)>0});
              if(labels.length!==1)return null;
              target=labels[0];
            }
            const r=target.getBoundingClientRect(),s=getComputedStyle(target);
            const x=r.x+r.width/2,y=r.y+r.height/2;
            if(r.width<8||r.height<8||r.width>360||r.height>100||s.display==='none'||s.visibility==='hidden'||Number(s.opacity)===0||x<0||y<0||x>innerWidth||y>innerHeight)return null;
            const root=target.getRootNode();const hit=root.elementFromPoint?root.elementFromPoint(x,y):null;
            if(hit&&hit!==target&&!target.contains(hit)&&!(this.labels&&Array.from(this.labels).some(label=>label===hit||label.contains(hit))))return null;
            return {x,y};
          }`
        })
        if (result.result.value) visible.push({id,point:result.result.value})
      } finally { if (object.objectId) await session.send('Runtime.releaseObject',{objectId:object.objectId}).catch(()=>{}) }
    }
    return visible.length === 1 ? visible[0] : null
  } catch { return null }
  finally { await session?.detach().catch(()=>{}) }
}

async function findVerificationCheckbox(page) {
  const matches=[]
  for (const frame of page.frames()) {
    if (!verificationFrame(frame,page)) continue
    const selector = frame === page.mainFrame() ? frame.getByRole('checkbox',{name:/human|verify|真人|验证/i}) : frame.getByRole('checkbox')
    const controls = await selector.all().catch(()=>[])
    const visible=[]
    for(const control of controls.slice(0,10)) {
      if(await control.isVisible().catch(()=>false) && await control.isEnabled().catch(()=>false) && !await control.isChecked().catch(()=>true))visible.push(control)
    }
    if(visible.length===1)matches.push({frame,control:visible[0]})
    else if(visible.length>1)return null
    else if(frame!==page.mainFrame()) {
      const closed=await closedCheckbox(frame,page)
      if(closed)matches.push({frame,backendNodeId:closed.id})
    }
  }
  if(matches.length!==1)return null
  const target=matches[0]
  return async()=>{
    if(!verificationFrame(target.frame,page)||new URL(page.url()).origin!=='https://auth.openai.com')return false
    if(target.control){
      if(!await target.control.isVisible()||!await target.control.isEnabled()||await target.control.isChecked())return false
      await target.control.click({timeout:3000})
      return true
    }
    const current=await closedCheckbox(target.frame,page,target.backendNodeId)
    if(!current)return false
    const owner=await target.frame.frameElement()
    try {
      const box=await owner.boundingBox()
      const metrics=await owner.evaluate(el=>({width:el.offsetWidth,height:el.offsetHeight,left:el.clientLeft,top:el.clientTop}))
      if(!box||metrics.width<=0||metrics.height<=0)return false
      const x=box.x+(metrics.left+current.point.x)*box.width/metrics.width
      const y=box.y+(metrics.top+current.point.y)*box.height/metrics.height
      if(x<box.x||y<box.y||x>box.x+box.width||y>box.y+box.height)return false
      await page.mouse.click(x,y)
      return true
    } finally { await owner.dispose() }
  }
}
async function visible(page, selectors) {
  for (const selector of selectors) {
    const loc = page.locator(selector).first()
    if (await loc.isVisible().catch(() => false)) return loc
  }
  return null
}
async function submit(page, input) {
  const button = page.getByRole('button', { name: /^(continue|sign in|log in|verify|submit|继续|登录|验证|提交)$/i }).first()
  if (await button.isVisible().catch(() => false)) await button.click()
  else await input.press('Enter')
}

// Only finite diagnostic codes cross the process boundary. Never emit exception
// messages, URLs, page contents, submitted fields or authorization results.
export function browserFailureReason(error, stage) {
  const message = String(error?.message || '')
  if (/ERR_PROXY|ERR_TUNNEL|ERR_SOCKS|proxy authentication|proxy connection/i.test(message)) return 'proxy_connection_failed'
  if (stage === 'browser_starting') return 'browser_launch_failed'
  if (error?.name === 'TimeoutError') return 'auth_navigation_timeout'
  return 'auth_navigation_failed'
}
function emitProgress(stage) {
  process.stderr.write('S2IMPORT_PROGRESS ' + JSON.stringify({ stage }) + '\n')
}

export async function automate(browser, input, { mailbox = readMailbox, timeout = 180000, interval = 500, onProgress = () => {}, actionDelay = loginActionDelay, verificationDelay = verificationActionDelay, verificationTimeout = 45000, signal } = {}) {
  let currentStage = ''
  const report = stage => { if (stage !== currentStage) { currentStage = stage; onProgress(stage) } }
  if (input.workspace_type && !['personal', 'business'].includes(input.workspace_type)) return {status:'workspace_invalid'}
  const auth = new URL(input.auth_url)
  const callback = new URL(auth.searchParams.get('redirect_uri'))
  const expectedState = auth.searchParams.get('state')
  if (auth.origin !== 'https://auth.openai.com' || auth.pathname !== '/oauth/authorize' || !expectedState || callback.href !== 'http://localhost:1455/auth/callback') return {status:'browser_failed'}
  let proxy
  if (input.proxy_url) {
    const u = new URL(input.proxy_url)
    if (!['http:', 'https:'].includes(u.protocol)) return {status:'browser_failed'}
    proxy = {server: `${u.protocol}//${u.host}`, username:decodeURIComponent(u.username), password:decodeURIComponent(u.password)}
  }
  const context = await browser.newContext({ proxy, locale:'en-US', serviceWorkers:'block' })
  const page = await context.newPage()
  page.setDefaultTimeout(10000)
  let completed = null
  let navigationVersion = 0, documentStatus = 0, documentChallenge = false
  let verificationStarted = null, verificationAttempted = false, verificationHTTPStatus = 0
  page.on('response', response => {
    if (response.request().isNavigationRequest() && response.frame() === page.mainFrame()) {
      navigationVersion++;documentStatus=response.status();documentChallenge=response.headers()['cf-mitigated']==='challenge'
    }
  })
  const pause = ms => wait(ms, undefined, { signal })
  const actionReady = async () => {
    const version = navigationVersion, address = page.url()
    await pause(Math.max(0, Math.min(1500, Number(actionDelay()) || 0)))
    if (signal?.aborted || page.isClosed() || navigationVersion !== version || page.url() !== address || new URL(page.url()).origin !== auth.origin) return false
    const text = (await page.locator('body').innerText().catch(() => '')).slice(0, 30000)
    // Recheck after waiting, before entering sensitive values or clicking.
    return !documentChallenge && documentStatus<400 && !verificationText.test(text)
  }
  let workspaceMetadata = {}, workspaceSelected = false
  let authCatalog = null, invalidCatalog = false
  const catalogReads = new Set()
  // Current authentication responses may carry the catalog even when the
  // consent HTML does not. Retain only bounded IDs and ownership kinds.
  if (input.workspace_type) page.on('response', response => {
    if (new URL(response.url()).origin !== auth.origin || !response.headers()['content-type']?.includes('application/json')) return
    const task = (async () => {
      try {
        if (Number(response.headers()['content-length']) > 2 * 1024 * 1024) return
        const text = await response.text()
        if (text.length > 2 * 1024 * 1024) return
        let payload
        try {payload=JSON.parse(text)} catch {return}
        try {
          const catalog = readAuthWorkspacePayload(payload)
          if (catalog) {workspaceChoice('', '', input.workspace_type, catalog); authCatalog=catalog}
        } catch {invalidCatalog=true}
      } catch { /* Network responses without a usable catalog do not authorize a type. */ }
    })()
    catalogReads.add(task)
    void task.finally(() => catalogReads.delete(task))
  })
  const settleCatalog = async () => {
    let timer
    try { await Promise.race([Promise.all([...catalogReads]), new Promise(resolve => { timer = setTimeout(resolve, 2000) })]) }
    finally {clearTimeout(timer)}
  }
  const completedResult = async () => {
    await settleCatalog()
    if (invalidCatalog) return {status:'workspace_invalid'}
    if (completed?.status === 'authorized' && !workspaceMetadata.workspace_id && authCatalog) {
      const choice = workspaceChoice('', input.workspace_id || '', input.workspace_type || '', authCatalog)
      workspaceMetadata = {...workspaceMetadata,workspaces:choice.workspaces}
      if (choice.status) return {status:choice.status,...workspaceMetadata}
      if (choice.workspaces.length === 1) workspaceMetadata = {...workspaceMetadata,workspace_id:choice.selected.id,workspace_kind:choice.selected.kind}
    }
    if (completed?.status === 'authorized') report('authorized')
    return {...completed,...workspaceMetadata}
  }
  // Capture the callback without sending a request to a service on the host.
  await context.route('http://localhost:1455/**', async route => {
    const u = new URL(route.request().url())
    if (u.origin === callback.origin && u.pathname === callback.pathname && u.searchParams.get('state') === expectedState) {
      completed = u.searchParams.get('code') ? {status:'authorized', code:u.searchParams.get('code'), state:expectedState} : {status:'login_rejected'}
    }
    await route.fulfill({status:200, contentType:'text/html', body:'Authorization complete. You may close this window.'})
  })
  const startedAt = Date.now()
  let baseline, baselineOK = false
  if (input.mail_url) {
    report('mailbox_check')
    // Reading the baseline is harmless and does not send a verification email.
    try { baseline = await mailbox(input.mail_url); baselineOK = true } catch { /* OAuth may only require TOTP. */ }
  }
  const submitted = new Map()
  let lastMailPoll = 0, cachedCode = null, emailWait = false, mailReadFailed = false
  try {
    report('opening_authorization')
    const navigation = await page.goto(auth.href, {waitUntil:'domcontentloaded'})
    if(navigation){documentStatus=navigation.status();documentChallenge=navigation.headers()['cf-mitigated']==='challenge'}
    while (Date.now() - startedAt < timeout) {
      if (signal?.aborted) return {status:'timeout'}
      if (completed) return await completedResult()
      if (page.isClosed()) return {status:'browser_failed'}
      const current = new URL(page.url())
      if (current.origin !== auth.origin) {
        if (current.origin !== callback.origin) return {status:'manual_required',reason:'federated_login'}
        report('waiting_callback');await pause(interval);continue
      }
      const text = (await page.locator('body').innerText().catch(() => '')).slice(0, 30000)
      if (/incorrect password|wrong password|invalid password|incorrect code|invalid code|密码错误|验证码错误/i.test(text)) return {status:'login_rejected'}
      if(documentChallenge || verificationText.test(text)) {
        if(verificationStarted===null)verificationStarted=Date.now()
        if(documentChallenge)verificationHTTPStatus=documentStatus
        if(Date.now()-verificationStarted>=Math.min(45000,verificationTimeout)) return {status:'manual_required',reason:'captcha_required',...(verificationHTTPStatus?{http_status:verificationHTTPStatus}:{})}
        report('waiting_verification')
        if(!verificationAttempted) {
          const click=await findVerificationCheckbox(page)
          if(click) {
            const version=navigationVersion,address=page.url()
            report('verification_click_pending')
            await pause(Math.max(0,Math.min(5000,Number(verificationDelay())||0)))
            if(signal?.aborted)return {status:'timeout'}
            if(navigationVersion!==version||page.url()!==address)continue
            verificationAttempted=true
            let clicked=false
            try{clicked=await click()}catch{ /* A stale or inaccessible control stops this attempt. */ }
            if(!clicked)return {status:'manual_required',reason:'captcha_required',...(verificationHTTPStatus?{http_status:verificationHTTPStatus}:{})}
            report('verification_clicked')
          }
        }
        await pause(interval);continue
      }
      if(documentStatus>=400)return {status:'browser_failed',reason:'auth_http_error',http_status:documentStatus}
      const email = await visible(page, ['input[type=email]', 'input[name=username]', 'input[autocomplete=username]'])
      const password = await visible(page, ['input[type=password]'])
      const code = await visible(page, ['input[autocomplete=one-time-code]', 'input[name=code]', 'input[name=otp]', 'input[name=totp]', 'input[name=verificationCode]'])
      if (!email && !password && !code && !workspaceSelected) {
        let choice
        try {
          await settleCatalog()
          if (invalidCatalog) return {status:'workspace_invalid'}
          choice = workspaceChoice(await page.content(), input.workspace_id || '', input.workspace_type || '', authCatalog)
        }
        catch { return { status: 'workspace_invalid' } }
        if (choice) {
          workspaceMetadata = { workspaces: choice.workspaces }
          if (choice.status) return { status: choice.status, ...workspaceMetadata }
          report('selecting_workspace')
          if (!await actionReady()) continue
          if (await selectWorkspace(page, choice.selected)) {
            workspaceMetadata = { ...workspaceMetadata, workspace_id: choice.selected.id, workspace_kind: choice.selected.kind }
            workspaceSelected = true
            await pause(interval)
            continue
          }
          // A single catalog entry can accompany an ordinary consent page.
          // Final ownership is checked against the exchanged OAuth token.
          if (choice.workspaces.length === 1) workspaceMetadata = { ...workspaceMetadata, workspace_id: choice.selected.id, workspace_kind: choice.selected.kind }
          else if (input.workspace_type) {
            // The provider may already be on consent without a picker. Return
            // the catalog and let the host verify the token's exact workspace.
            workspaceSelected = true
          } else return { status: 'manual_required', ...workspaceMetadata }
        }
      }
      let stage, field, value
      if (password) {stage='password';field=password;value=input.password}
      else if (email) {stage='email';field=email;value=input.email}
      else if (code) {
        field=code
        if (/authenticator|authentication app|身份验证器|验证器应用/i.test(text)) {
          if (!input.totp) return {status:'manual_required'}
          stage='totp'; value=totp(input.totp)
        } else if (/email|邮箱|邮件/i.test(text)) {
          emailWait=true
          report('waiting_email')
          if (!input.mail_url) return {status:'manual_required',reason:'mailbox_url_missing'}
          if (!baselineOK) return {status:'mail_unavailable'}
          stage='email_code'
          if (!cachedCode && Date.now()-lastMailPoll >= 5000) {
            lastMailPoll=Date.now()
            try { cachedCode=mailCode(await mailbox(input.mail_url),baseline?.id,startedAt); mailReadFailed=false } catch { mailReadFailed=true }
          }
          value=cachedCode
        } else return {status:'manual_required', reason:'unsupported_verification'}
      } else {
        const consent = page.getByRole('button', {name:/^(allow|authorize|accept|continue|允许|授权|同意|继续)$/i}).first()
        if (/codex|authorize|authorization|access|授权/i.test(text) && await consent.isVisible().catch(()=>false)) {
          stage='consent';field=consent;value='consent'
        }
      }
      if (stage && value && !submitted.has(stage)) {
        report(({email:'entering_email',password:'entering_password',totp:'entering_totp',email_code:'entering_email_code',consent:'consent'})[stage])
        if (!await actionReady()) continue
        if (stage === 'totp') value = totp(input.totp)
        submitted.set(stage,Date.now())
        if (stage==='consent') await field.click()
        else {
          // Some sign-in forms show email and password together.
          if (stage==='password' && email) await email.fill(input.email)
          await field.fill(value)
          await submit(page,field)
        }
      } else if (stage && submitted.has(stage) && Date.now()-submitted.get(stage)>15000) return {status:'manual_required',reason:'auth_page_stalled'}
      else if (!stage) report('waiting_page')
      await pause(interval)
    }
    if(documentChallenge || currentStage==='waiting_verification')return {status:'manual_required',reason:'captcha_required',...(verificationHTTPStatus?{http_status:verificationHTTPStatus}:{})}
    return {status:emailWait?'mail_timeout':'manual_required',reason:emailWait?(mailReadFailed?'mail_poll_unavailable':undefined):(currentStage==='waiting_callback'?'callback_not_received':'auth_page_stalled')}
  } catch(error) {
    if(signal?.aborted)return {status:'timeout'}
    if(completed)return await completedResult()
    if(documentChallenge || ['waiting_verification','verification_click_pending','verification_clicked'].includes(currentStage))return {status:'manual_required',reason:'captcha_required',...(verificationHTTPStatus?{http_status:verificationHTTPStatus}:{})}
    return {status:'browser_failed',reason:browserFailureReason(error,currentStage)}
  }
  finally {await context.close().catch(()=>{})}
}

async function main() {
  let runtime, launching
  const cancellation = new AbortController()
  let closing = false
  async function stop() {
    if (closing) return
    closing=true
    cancellation.abort()
    await launching?.catch(()=>{})
    await runtime?.close().catch(()=>{})
    process.exit(1)
  }
  process.on('SIGINT',stop)
  process.on('SIGTERM',stop)
  process.on('SIGHUP',stop)
  try {
    let raw=''
    for await (const chunk of process.stdin) {
      raw+=chunk
      if (raw.length>65536) throw new Error('input_too_large')
    }
    const input=JSON.parse(raw)
    raw=''
    emitProgress('browser_starting')
    launching=createHeadedBrowser(chromium,{executablePath:process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH || undefined,signal:cancellation.signal})
    runtime=await launching
    if (closing) return
    const result=await automate(runtime.browser,input,{onProgress:emitProgress,signal:cancellation.signal})
    if (!closing) process.stdout.write(JSON.stringify(result))
  } catch(error) {if (!closing) process.stdout.write(JSON.stringify({status:'browser_failed',reason:browserFailureReason(error,'browser_starting')}))}
  finally {await runtime?.close().catch(()=>{})}
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) await main()
