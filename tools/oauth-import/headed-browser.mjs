import { fork, spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdtemp, rm, writeFile, mkdir, readdir, readFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { basename, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const ownerScript = fileURLToPath(import.meta.url)
async function bounded(promise, ms) {
  let timer
  try { await Promise.race([promise.catch(() => {}), new Promise(resolve => { timer = setTimeout(resolve, ms) })]) }
  finally { clearTimeout(timer) }
}
async function terminate(child) {
  if (!child || child.exitCode !== null || child.signalCode !== null) return
  const exited = new Promise(resolve => child.once('exit', resolve))
  child.kill('SIGTERM')
  await bounded(exited, 1000)
  if (child.exitCode === null && child.signalCode === null) {
    child.kill('SIGKILL')
    await bounded(exited, 500)
  }
}

// Chromium has its own process group under Playwright. Confirm the private
// profile argument before terminating it so other account jobs are unaffected.
async function stopProfileBrowsers(directory) {
  const expected = `--user-data-dir=${join(directory, 'profile')}`
  const targets = []
  for (const name of await readdir('/proc')) {
    if (!/^\d+$/.test(name)) continue
    try {
      const args = (await readFile(`/proc/${name}/cmdline`, 'utf8')).split('\0')
      if (!args.includes(expected)) continue
      const stat = await readFile(`/proc/${name}/stat`, 'utf8')
      const group = Number(stat.slice(stat.lastIndexOf(')') + 2).split(' ')[2])
      targets.push({ pid: Number(name), group })
    } catch { /* Process already exited. */ }
  }
  for (const {pid, group} of targets) { try { process.kill(group === pid ? -pid : pid, 'SIGTERM') } catch {} }
  if (targets.length) await new Promise(resolve => setTimeout(resolve, 250))
  for (const {pid, group} of targets) {
    try {
      const args = (await readFile(`/proc/${pid}/cmdline`, 'utf8')).split('\0')
      if (args.includes(expected)) process.kill(group === pid ? -pid : pid, 'SIGKILL')
    } catch { /* Process already exited. */ }
  }
}

// The display owner survives a worker SIGKILL long enough to remove its display
// and private profile. IPC disconnect is the parent-liveness signal.
async function ownDisplay(directory) {
  if (!basename(directory).startsWith('oauth-browser-')) throw new Error('invalid_display_directory')
  let display, tool, cleanup
  let stopping = false
  const stop = () => {
    if (cleanup) return cleanup
    stopping = true
    cleanup = (async () => {
      await terminate(tool)
      await stopProfileBrowsers(directory)
      await terminate(display)
      await rm(directory, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 })
      if (process.connected) process.disconnect()
    })()
    return cleanup
  }
  process.on('disconnect', () => { void stop() })
  process.on('message', message => { if (message === 'stop') void stop() })
  process.on('SIGTERM', () => { void stop() })
  process.on('SIGINT', () => { void stop() })
  const authorize = async (file, number, cookie) => {
    await writeFile(file, '', { mode: 0o600 })
    if (stopping) throw new Error('display_stopped')
    await new Promise((resolve, reject) => {
      tool = spawn('xauth', ['-f', file], { stdio: ['pipe', 'ignore', 'ignore'] })
      tool.once('error', reject)
      tool.once('exit', code => code === 0 ? resolve() : reject(new Error('display_auth_failed')))
      tool.stdin.on('error', () => {})
      // Authorization cookies are never command arguments or logs.
      tool.stdin.end(`add :${number} MIT-MAGIC-COOKIE-1 ${cookie}\n`)
    })
    tool = null
  }
  try {
    const cookie = randomBytes(16).toString('hex')
    await authorize(join(directory, 'server.auth'), 0, cookie)
    if (stopping) return
    display = spawn('Xvfb', ['-displayfd', '3', '-screen', '0', '1280x900x24', '-nolisten', 'tcp', '-auth', join(directory, 'server.auth'), '-terminate'], { stdio: ['ignore', 'ignore', 'ignore', 'pipe'] })
    const number = await new Promise((resolve, reject) => {
      let output = ''
      const timer = setTimeout(() => reject(new Error('display_start_timeout')), 8000)
      const finish = (error, value) => { clearTimeout(timer); error ? reject(error) : resolve(value) }
      display.once('error', () => finish(new Error('display_start_failed')))
      display.once('exit', () => { finish(new Error('display_stopped')); void stop() })
      display.stdio[3].on('data', chunk => {
        output += chunk.toString()
        if (output.length > 16) finish(new Error('invalid_display_number'))
        else if (/^\d+\n$/.test(output)) finish(null, output.trim())
      })
    })
    if (stopping) return
    await authorize(join(directory, 'client.auth'), number, cookie)
    if (!stopping && process.connected) process.send({ display: `:${number}` }, () => {})
  } catch {
    if (process.connected) process.send({ error: 'display_start_failed' }, () => {})
    await stop()
  }
}

// A single ephemeral persistent context carries one account's fixed proxy and
// cookies. Its profile, cache and X authority files are removed after the job.
export async function createHeadedBrowser(chromium, { executablePath, signal } = {}) {
  const directory = await mkdtemp(join(tmpdir(), 'oauth-browser-'))
  try {
    await mkdir(join(directory, 'config'))
    await mkdir(join(directory, 'cache'))
    await mkdir(join(directory, 'data'))
  } catch (error) { await rm(directory, {recursive:true,force:true}); throw error }
  let context, launching, closing
  const owner = fork(ownerScript, ['--display-owner', directory], { execArgv: [], stdio: ['ignore', 'ignore', 'ignore', 'ipc'] })
  const exited = new Promise(resolve => owner.once('exit', resolve))
  const close = () => {
    if (closing) return closing
    closing = (async () => {
      signal?.removeEventListener('abort', abort)
      if (context) await bounded(context.close(), 1500)
      else if (launching) await bounded(launching.then(value => value.close()), 1500)
      if (owner.connected) owner.send('stop', () => {})
      await bounded(exited, 2000)
      await terminate(owner)
      await rm(directory, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 })
    })()
    return closing
  }
  const abort = () => { void close() }
  signal?.addEventListener('abort', abort, { once: true })
  try {
    if (signal?.aborted) throw new Error('browser_start_cancelled')
    const display = await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error('display_start_timeout')), 10000)
      const finish = (error, value) => { clearTimeout(timer); error ? reject(error) : resolve(value) }
      owner.once('error', () => finish(new Error('display_start_failed')))
      owner.once('exit', () => finish(new Error('display_stopped')))
      owner.once('message', message => /^:\d+$/.test(message?.display) ? finish(null, message.display) : finish(new Error('display_start_failed')))
    })
    owner.once('exit', () => { void close() })
    if (closing || signal?.aborted) throw new Error('browser_start_cancelled')
    return {
      directory,
      close,
      browser: {
        async newContext(options) {
          if (closing || signal?.aborted || launching) throw new Error('browser_unavailable')
          launching = chromium.launchPersistentContext(join(directory, 'profile'), {
            ...options, headless: false, executablePath, timeout: 15000, args: ['--disable-gpu'],
            handleSIGINT: false, handleSIGTERM: false, handleSIGHUP: false,
            env: { ...process.env, DISPLAY: display, XAUTHORITY: join(directory, 'client.auth'), XDG_CONFIG_HOME: join(directory, 'config'), XDG_CACHE_HOME: join(directory, 'cache'), XDG_DATA_HOME: join(directory, 'data') }
          })
          context = await launching
          if (closing || signal?.aborted) { await context.close(); throw new Error('browser_start_cancelled') }
          return context
        }
      }
    }
  } catch (error) { await close(); throw error }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href && process.argv[2] === '--display-owner') {
  await ownDisplay(process.argv[3])
}
