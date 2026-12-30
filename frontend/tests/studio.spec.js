import { test, expect } from '@playwright/test'

async function launch(page, options = {}) {
  page.on('pageerror', e => { throw e })
  await page.addInitScript(options => {
    const events = new Map()
    const config = { lowLatency:false, monitor:0, port:8080, fps:60, resolution:'1920x1080', encoder:'nvenc',
      bitrate:8000, audio:true, audioGain:6, avSyncOffsetMs:0, audioDevice:'', tunnel:'', cloudflareProtocol:'' }
    const mock = window.mock = {
      config, calls:[], ffmpeg:!options.missing,
      account: options.account || '',
      settings: { firstRunComplete: !options.setup, closeBehavior: 'tray' },
      presets:[{name:'Movie night', config}, {name:'Laptop', config:{...config, fps:30, bitrate:3000}}],
      state: {status:'idle', streamURL:'', error:'', tunnelError:'', uptime:0, fps:0,
        bitrate:0, droppedFrames:0, viewerCount:0, speed:0, recentDuplicates:0, segmentAgeMs:400, audioStarved:false, stalled:false},
      emit(data) { Object.assign(this.state, data); events.get('stream:state')(structuredClone(this.state)) },
    }
    window.runtime = {
      EventsOn(key, cb) {
        if (events.has(key)) throw Error('Duplicate event listener')
        events.set(key, cb)
        return () => events.delete(key)
      },
      ClipboardSetText(url) { mock.copied = url; return !options.noClipboard },
      BrowserOpenURL(url) { mock.opened = url }
    }
    const methods = {
      GetConfig: () => mock.config,
      ListWindowProcesses: () => ['discord.exe', 'notepad.exe', 'signal.exe'],
      SaveConfig: cfg => mock.config = cfg,
      GetSettings: () => mock.settings,
      SaveSettings: settings => mock.settings = settings,
      ListPresets: () => mock.presets,
      SavePreset(name, config) { mock.presets.push({name,config}) },
      LoadPreset(name) {
        const {tunnel, port, cloudflareProtocol, redactProcesses} = mock.config
        return mock.config = {...mock.presets.find(p => p.name === name).config, tunnel, port, cloudflareProtocol, redactProcesses}
      },
      DeletePreset(name) { mock.presets = mock.presets.filter(p => p.name !== name) },
      GetState: () => mock.state,
      GetLogEntries: () => null,
      HasFFmpeg: () => mock.ffmpeg,
      DownloadFFmpeg() { mock.ffmpeg = true },
      DetectSystem: () => ({
        monitors: [{index:0,isPrimary:true,resolution:'3440x1440'}, {index:1,resolution:'unknown'}].slice(0,options.displays ?? 2),
        encoders: [{type:'nvenc',label:'NVIDIA NVENC',available:true}], audioDevices:null,
      }),
      StartStream() {
        if (options.fail) throw Error('Capture failed')
        Object.assign(mock.state, {status:'streaming', uptime:3695e9, viewerCount:4, fps:59.98,
          speed:1, streamURL:options.url || 'http://192.168.1.100:8080/stream.m3u8', tunnelError:options.tunnelError})
      },
      StopStream() { mock.state.status = 'idle' },
      RestartStream() {},
      RetryTunnel() { mock.state.tunnelError = '' },
      ListSessionLogs: () => [{name:'example.log',date:'2026-10-05',size:4500}],
      ReadSessionLog: () => 'Capture started',
      DiagnosticReport: name => 'Safe report for ' + name,
      ExportDiagnostics: () => true,
      GetTunnelProviders: () => [
        {name:'tailscale',installed:true,account:mock.account,authorized:!!mock.account,ready:!!mock.account && !options.needsApproval,
         statusText:mock.account ? options.needsApproval ? 'Funnel authorization required' : 'Ready to share' : 'Signed out',
         profiles:mock.account ? ['studio','home'].map(id => ({id,account:id+'@example.com',tailnet:id,selected:mock.account===id+'@example.com'})) : []},
        {name:'cloudflare',installed:true,ready:true,statusText:'Ready to share'}],
      AuthorizeTunnel: () => new Promise((resolve,reject) => {
        mock.finish = () => {mock.account='studio@example.com'; resolve()}
        mock.cancel = () => reject(Error('sign-in canceled'))
        events.get('tailscale:login')('https://login.tailscale.com/example')
      }),
      CancelTailscaleLogin() { mock.cancel() },
      SwitchTailscaleAccount(id) { mock.account = id+'@example.com' },
      LogoutTailscale() { mock.account = '' },
      CheckShareLink() {},
    }
    window.go = {gui:{App:Object.fromEntries(Object.entries(methods).map(([key,fn]) =>
      [key,async (...args) => {mock.calls.push(key); return structuredClone(await fn(...args))}]))}}
  }, options)
  await page.goto('/')
  await page.evaluate(() => document.fonts.ready)
}

const button = (page, name) => page.getByRole('button', { name, exact:true })
const versionLabel = page => page.getByRole('banner').getByText(process.env.VITE_VRSHARE_VERSION || 'dev', {exact:true})
async function shot(page, name) {
  if (!process.env.VRSHARE_SCREENSHOTS) return
  await page.evaluate(() => Promise.all(document.getAnimations().filter(a => a.effect.getTiming().iterations === 1).map(a => a.finished)))
  await page.screenshot({path:'../dist/studies/' + name + '.png'})
}

test('monitor selection, live events across navigation, copy and stop', async ({page}) => {
  await launch(page)
  await expect(button(page, 'Display 1')).toHaveAttribute('aria-pressed','true')
  await shot(page, 'Stream')
  await button(page, 'Display 2').click()
  await expect(button(page, 'Display 2')).toHaveAttribute('aria-pressed','true')
  await button(page, 'Start stream').click()
  await expect(page.getByText('01:01:35')).toBeVisible()
  await shot(page, 'Live')
  await button(page, 'Copy link').click()
  await expect(page.getByRole('alert')).toContainText('local network')
  expect(await page.evaluate(() => mock.copied)).toBeUndefined()
  await button(page, 'Copy local link').click()
  expect(await page.evaluate(() => mock.copied)).toContain('stream.m3u8')
  await button(page, 'Logs').click()
  await page.getByLabel('Session').selectOption('example.log')
  await expect(page.getByText('Capture started')).toBeVisible()
  await button(page,'Copy diagnostics').click()
  await expect(page.getByText('Filtered diagnostics copied.')).toBeVisible()
  expect(await page.evaluate(() => mock.copied)).toBe('Safe report for example.log')
  await button(page,'Export logs').click()
  await expect(page.getByText('Filtered logs saved.')).toBeVisible()
  await page.evaluate(() => mock.emit({fps:57.3, uptime:360000e9}))
  await button(page, 'Stream').click()
  await expect(page.getByText('100:00:00')).toBeVisible()
  await expect(page.getByText('57.3', {exact:false})).toBeVisible()
  expect(await page.evaluate(() => mock.calls.filter(c => c === 'DetectSystem'))).toHaveLength(1)
  await button(page, 'Stop stream').click()
  await expect(button(page, 'Start stream')).toBeEnabled()
})

test('shorter segments restart capture and a stalled publisher clears the pace', async ({page}) => {
  await launch(page)
  await button(page,'Start stream').click()
  await expect(page.getByText('Host pace')).toBeVisible()
  await expect(page.getByText('1.00×')).toBeVisible()
  await button(page,'Settings').click()
  await page.getByLabel('Shorter stream segments').check()
  await button(page,'Save & restart capture').click()
  await expect.poll(() => page.evaluate(() => mock.config.lowLatency)).toBe(true)
  expect(await page.evaluate(() => mock.calls.filter(c => c === 'RestartStream'))).toHaveLength(1)
  await button(page,'Stream').click()
  await page.evaluate(() => mock.emit({stalled:true, segmentAgeMs:4100, audioStarved:true, speed:0, fps:0}))
  await expect(page.getByText('Waiting for video')).toBeVisible()
  await expect(page.getByText('Sending silence')).toBeVisible()
  await expect(page.getByText('1.00×')).toHaveCount(0)
  await expect(button(page,'Stop stream')).toBeEnabled()
})

test('Redact Window keeps selections across presets and restarts live capture when edited', async ({page}) => {
  await launch(page)
  await button(page,'Redact Window Off').click()
  await button(page,'Redact discord.exe').click()
  await page.getByLabel('Find an app').fill('note')
  await button(page,'Redact notepad.exe').click()
  await page.getByLabel('Find an app').fill('Missing.exe')
  await button(page,'Add missing.exe').click()
  await button(page,'Refresh apps').click()
  await expect(button(page,'Remove missing.exe')).toBeVisible()
  await shot(page,'Privacy')
  await button(page,'Save settings').click()
  await page.getByLabel('Preset',{exact:true}).selectOption('Laptop')
  await expect(button(page,'Redact Window 3 apps')).toBeVisible()
  await button(page,'Start stream').click()
  await button(page,'Redact · 3 apps').click()
  await button(page,'Remove discord.exe').click()
  await button(page,'Cancel').click()
  await button(page,'Redact · 3 apps').click()
  await button(page,'Remove missing.exe').click()
  await button(page,'Save & restart capture').click()
  await expect(button(page,'Redact · 2 apps')).toBeVisible()
  expect(await page.evaluate(() => mock.config.redactProcesses)).toEqual(['discord.exe','notepad.exe'])
  expect(await page.evaluate(() => mock.calls.filter(c => c === 'RestartStream'))).toHaveLength(1)
})

test('first run preserves settings across sections', async ({page}) => {
  await launch(page, {setup:true})
  await expect(versionLabel(page)).toBeVisible()
  await page.getByLabel('Frame rate (fps)').fill('30')
  await button(page, 'Audio').click()
  await page.getByLabel('Sync offset (ms)').fill('100')
  await button(page, 'Finish setup').click()
  await expect(button(page, 'Start stream')).toBeEnabled()
  expect(await page.evaluate(() => mock.settings.firstRunComplete)).toBe(true)
  expect(await page.evaluate(() => mock.config)).toMatchObject({fps:30,avSyncOffsetMs:100})
})

test('presets update the dashboard and support creation and deletion', async ({page}) => {
  await launch(page)
  await page.getByLabel('Preset',{exact:true}).selectOption('Laptop')
  await expect(page.getByText('1080p · 30 fps')).toBeVisible()
  await button(page, 'Presets').click()
  await page.getByLabel('Preset name').fill('My settings')
  await button(page, 'Save current settings').click()
  await button(page, 'Delete My settings').click()
  await button(page, 'Confirm delete').click()
  await expect(page.getByText('My settings')).toHaveCount(0)
})

test('live display changes restart capture while app preferences leave it running', async ({page}) => {
  await launch(page)
  await button(page, 'Start stream').click()
  await expect(button(page, 'Stop stream')).toBeVisible()
  await button(page, 'Display 2').click()
  await expect(button(page, 'Display 2')).toHaveAttribute('aria-pressed', 'true')
  await button(page, 'Settings').click()
  await button(page, 'App').click()
  await page.getByLabel('When I close VRShare').selectOption('quit')
  await button(page, 'Save settings').click()
  await expect(button(page,'Stop stream')).toBeVisible()
  expect(await page.evaluate(() => mock.calls.filter(c => c === 'RestartStream'))).toHaveLength(1)
  expect(await page.evaluate(() => mock.config.monitor)).toBe(1)
  expect(await page.evaluate(() => mock.settings.closeBehavior)).toBe('quit')
})

test('invalid settings reveal their section and never reach the backend', async ({page}) => {
  await launch(page)
  await button(page, 'Settings').click()
  await page.getByLabel('Frame rate (fps)').fill('180')
  await button(page, 'Audio').click()
  await button(page, 'Save settings').click()
  await expect(page.getByLabel('Frame rate (fps)')).toBeFocused()
  expect(await page.evaluate(() => mock.calls)).not.toContain('SaveConfig')
})

test('missing FFmpeg and failed start', async ({page}) => {
  await launch(page, {missing:true,fail:true})
  await expect(button(page, 'Start stream')).toBeDisabled()
  await button(page, 'Download FFmpeg').click()
  await button(page, 'Start stream').click()
  await expect(page.getByRole('alert')).toContainText('Capture failed')
  await expect(button(page, 'Start stream')).toBeEnabled()
})

test('tunnel recovery and clipboard failure', async ({page}) => {
  await launch(page, {tunnelError:'Connection lost',noClipboard:true})
  await button(page, 'Start stream').click()
  await expect(page.getByRole('alert')).toContainText('Local link only')
  await button(page, 'Retry tunnel').click()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await button(page, 'Copy link').click()
  await button(page, 'Copy local link').click()
  await expect(page.getByRole('alert')).toContainText('Could not copy')
  await expect(button(page, 'Stop stream')).toBeEnabled()
})

test('sign-in survives page changes and selects Tailscale until saved', async ({page}) => {
  await launch(page)
  await button(page,'Settings').click()
  await button(page,'Network').click()
  await button(page,'Sign in').click()
  await button(page,'Open sign-in page').click()
  await button(page,'Stream').click()
  await page.evaluate(() => mock.finish())
  await button(page,'Review changes').click()
  await expect(page.getByText('Signed in to Tailscale.')).toBeVisible()
  await expect(page.getByLabel('Destination')).toHaveValue('tailscale')
  await button(page,'Save settings').click()
  await expect(button(page,'Start stream')).toBeEnabled()
  expect(await page.evaluate(() => mock.config.tunnel)).toBe('tailscale')
})

test('canceled login preserves destination and enables another attempt',async ({page}) => {
  await launch(page)
  await button(page,'Settings').click()
  await button(page,'Network').click()
  await button(page,'Sign in').click()
  await button(page,'Cancel sign-in').click()
  await expect(button(page,'Sign in')).toBeEnabled()
  await expect(page.getByLabel('Destination')).toHaveValue('')
})

test('account changes require confirmation, show active profile and separate Funnel permission',async ({page}) => {
  await launch(page,{account:'studio@example.com',needsApproval:true})
  await button(page,'Settings').click()
  await button(page,'Network').click()
  await expect(page.getByText('Funnel authorization required')).toBeVisible()
  await page.getByLabel('Destination').selectOption('tailscale')
  await shot(page,'Network')
  await button(page,'Sign out').click()
  await button(page,'Keep account').click()
  expect(await page.evaluate(() => mock.calls)).not.toContain('LogoutTailscale')
  await button(page,'Switch account').click()
  await page.getByRole('combobox',{name:'Tailscale account',exact:true}).selectOption('home')
  await button(page,'Confirm switch').click()
  await expect(page.getByText('home@example.com',{exact:true})).toBeVisible()
  await button(page,'Sign out').click()
  await button(page,'Confirm sign out').click()
  await expect(button(page,'Sign in')).toBeEnabled()
  await expect(page.getByLabel('Destination')).toHaveValue('')
})

test('Cloudflare draft survives navigation and saved network survives a preset',async ({page}) => {
  await launch(page,{account:'studio@example.com'})
  await button(page,'Settings').click()
  await button(page,'Network').click()
  await page.getByLabel('Destination').selectOption('cloudflare')
  await page.getByLabel('Connection protocol').selectOption('http2')
  await page.getByLabel('Local port').fill('8070')
  await shot(page,'Cloudflare')
  await button(page,'Stream').click()
  await expect(button(page,'Start stream')).toBeDisabled()
  await button(page,'Review changes').click()
  await expect(page.getByLabel('Local port')).toHaveValue('8070')
  await expect(page.getByLabel('Connection protocol')).toHaveValue('http2')
  await button(page,'Save settings').click()
  await page.getByLabel('Preset',{exact:true}).selectOption('Laptop')
  await expect(page.getByText('1080p · 30 fps')).toBeVisible()
  expect(await page.evaluate(() => mock.config)).toMatchObject({tunnel:'cloudflare',port:8070,cloudflareProtocol:'http2'})
})

test('public link check and copy, local fallback, and live account safeguards', async ({page}) => {
  await launch(page,{url:'https://example.ts.net/stream.m3u8',account:'studio@example.com'})
  await button(page,'Start stream').click()
  await button(page,'Check link').click()
  await expect(page.getByText('Public playlist reached from this PC.')).toBeVisible()
  await button(page,'Copy link').click()
  await expect(button(page,'Copied')).toBeVisible()
  await button(page,'Settings').click()
  await button(page,'Network').click()
  await expect(button(page,'Sign out')).toBeDisabled()
  await expect(button(page,'Switch account')).toBeDisabled()
  await page.evaluate(() => mock.emit({streamURL:'http://192.168.0.1/stream.m3u8',tunnelError:'Funnel authorization required',tunnelApprovalURL:'https://login.tailscale.com/example'}))
  await button(page,'Copy link').click()
  await expect(button(page,'Copy local link')).toBeVisible()
  await button(page,'Cancel copy').click()
  await button(page,'Stream').click()
  await button(page,'Approve Funnel').click()
  expect(await page.evaluate(() => mock.opened)).toBe('https://login.tailscale.com/example')
})

for (const [width,height] of [[700,365], [900,560], [1200,760]]) {
  test('window layout at ' + width + 'x' + height, async ({page}) => {
    await page.setViewportSize({width,height})
    await launch(page, {displays:1,url:'https://example.test/' + 'a'.repeat(320)})
    await expect(button(page,'Display 1')).toBeInViewport()
    await expect(versionLabel(page)).toBeInViewport({ratio:1})
    const fits = () => page.evaluate(() => [...document.querySelectorAll('main,header,footer,body')].every(el =>
      el.scrollWidth <= el.clientWidth+1 && el.scrollHeight <= el.clientHeight+1))
    await shot(page,'Single'+width)
    expect(await fits()).toBe(true)
    await button(page, 'Start stream').click()
    await expect(button(page,'Copy link')).toBeInViewport()
    await expect(versionLabel(page)).toBeInViewport({ratio:1})
    await shot(page,'Live'+width)
    expect(await fits()).toBe(true)
    await button(page,'Settings').click()
    await expect(button(page,'Save settings')).toBeInViewport()
    await expect(versionLabel(page)).toBeInViewport({ratio:1})
    await shot(page,'Settings'+width)
    expect(await fits()).toBe(true)
  })
}
