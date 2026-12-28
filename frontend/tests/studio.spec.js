import { test, expect } from '@playwright/test'

async function launch(page, options = {}) {
  page.on('pageerror', e => { throw e })
  await page.addInitScript(options => {
    const events = new Map()
    const config = { monitor:0, port:8080, fps:60, resolution:'1920x1080', encoder:'nvenc',
      bitrate:8000, audio:true, audioGain:6, avSyncOffsetMs:0, audioDevice:'', tunnel:'' }
    const mock = window.mock = {
      config, calls:[], ffmpeg:!options.missing,
      settings: { firstRunComplete: !options.setup, closeBehavior: 'tray' },
      presets:[{name:'Movie night', config}, {name:'Laptop', config:{...config, fps:30, bitrate:3000}}],
      state: {status:'idle', streamURL:'', error:'', tunnelError:'', uptime:0, fps:0,
        bitrate:0, droppedFrames:0, viewerCount:0, speed:0},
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
      SaveConfig: cfg => mock.config = cfg,
      GetSettings: () => mock.settings,
      SaveSettings: settings => mock.settings = settings,
      ListPresets: () => mock.presets,
      SavePreset(name, config) { mock.presets.push({name,config}) },
      LoadPreset(name) { return mock.config = mock.presets.find(p => p.name === name).config },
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
      GetTunnelProviders: () => [{name:'tailscale',label:'Tailscale',installed:true,authorized:!!mock.opened,statusText:mock.opened ? 'Ready' : 'Not logged in'}],
      AuthorizeTunnel: () => 'https://example.test/auth',
    }
    window.go = {gui:{App:Object.fromEntries(Object.entries(methods).map(([key,fn]) =>
      [key,async (...args) => {mock.calls.push(key); return structuredClone(fn(...args))}]))}}
  }, options)
  await page.goto('/')
  await page.evaluate(() => document.fonts.ready)
}

const button = (page, name) => page.getByRole('button', { name, exact:true })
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
  expect(await page.evaluate(() => mock.copied)).toContain('stream.m3u8')
  await button(page, 'Logs').click()
  await page.getByLabel('Session').selectOption('example.log')
  await expect(page.getByText('Capture started')).toBeVisible()
  await page.evaluate(() => mock.emit({fps:57.3, uptime:360000e9}))
  await button(page, 'Stream').click()
  await expect(page.getByText('100:00:00')).toBeVisible()
  await expect(page.getByText('57.3', {exact:false})).toBeVisible()
  expect(await page.evaluate(() => mock.calls.filter(c => c === 'DetectSystem'))).toHaveLength(1)
  await button(page, 'Stop stream').click()
  await expect(button(page, 'Start stream')).toBeEnabled()
})

test('first run preserves settings across sections', async ({page}) => {
  await launch(page, {setup:true})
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
  await expect(page.getByRole('alert')).toContainText('Could not copy')
  await expect(button(page, 'Stop stream')).toBeEnabled()
})

test('provider sign-in refresh', async ({page}) => {
  await launch(page)
  await button(page,'Settings').click()
  await button(page,'Network').click()
  await button(page,'Sign in').click()
  await button(page,'Open sign-in page').click()
  await button(page,'Refresh').click()
  await expect(page.getByText('Signed in to Tailscale.')).toBeVisible()
})

for (const [width,height] of [[700,365], [900,560], [1200,760]]) {
  test('window layout at ' + width + 'x' + height, async ({page}) => {
    await page.setViewportSize({width,height})
    await launch(page, {displays:1,url:'https://example.test/' + 'a'.repeat(320)})
    await expect(button(page,'Display 1')).toBeInViewport()
    const fits = () => page.evaluate(() => [...document.querySelectorAll('main,header,footer,body')].every(el =>
      el.scrollWidth <= el.clientWidth+1 && el.scrollHeight <= el.clientHeight+1))
    await shot(page,'Single'+width)
    expect(await fits()).toBe(true)
    await button(page, 'Start stream').click()
    await expect(button(page,'Copy link')).toBeInViewport()
    await shot(page,'Live'+width)
    expect(await fits()).toBe(true)
    await button(page,'Settings').click()
    await expect(button(page,'Save settings')).toBeInViewport()
    await shot(page,'Settings'+width)
    expect(await fits()).toBe(true)
  })
}
