import * as api from '../../wailsjs/go/gui/App'
import { ClipboardSetText, EventsOn } from '../../wailsjs/runtime/runtime'
import { Network } from './network.svelte'

export type Page = 'Stream' | 'Presets' | 'Logs' | 'Settings'
export type Section = 'Video' | 'Privacy' | 'Audio' | 'Network' | 'App'

function normalize(cfg: api.Config) {
  return cfg.audioDevice === 'Default Output Device' ? { ...cfg, audioDevice: '' } : cfg
}

function presetChanged(a: api.Config, b: api.Config) {
  return a.monitor !== b.monitor || a.encoder !== b.encoder || a.resolution !== b.resolution ||
    a.lowLatency !== b.lowLatency || a.bitrate !== b.bitrate || a.fps !== b.fps || a.audio !== b.audio ||
    (a.audio && (a.audioDevice !== b.audioDevice || a.audioGain !== b.audioGain ||
      a.avSyncOffsetMs !== b.avSyncOffsetMs))
}

export function captureChanged(a: api.Config, b: api.Config) {
  return presetChanged(a, b) ||
    (a.redactProcesses ?? []).join('\n') !== (b.redactProcesses ?? []).join('\n')
}

export class Session {
  network = new Network()
  localPrompt = $state('')
  linkCheck = $state('')
  checkedURL = $state('')
  checkingLink = $state(false)
  page = $state<Page>('Stream')
  section = $state<Section>('Video')
  ready = $state(false)
  pending = $state('')
  error = $state('')
  scanning = $state(false)
  ffmpeg = $state(false)
  copied = $state('')
  private copyTimer?: number
  config = $state.raw<api.Config>()!
  settings = $state.raw<api.Settings>()!
  stream = $state.raw<api.StreamState>()!
  system = $state.raw<api.SystemInfo>()
  entries = $state.raw<api.LogEntry[]>([])
  presets = $state.raw<api.Preset[]>([])
  monitors = $derived(this.system?.monitors ?? [])
  monitor = $derived(this.monitors.find(m => m.index === this.config?.monitor))
  live = $derived(this.stream?.status === 'streaming')
  busy = $derived(!!this.pending || this.stream?.status === 'starting' || !!this.network.action)
  networkDirty = $derived(this.network.changed(this.config))
  publicLink = $derived(this.live && !this.stream.tunnelError && this.stream.streamURL.startsWith('https://'))
  currentPreset = $derived(this.presets.find(p => {
    const cfg = normalize(p.config)
    return !!this.config && !presetChanged(this.config, cfg)
  })?.name ?? '')

  connect() {
    const unsubscribeLogin = this.network.connect()
    const unsubscribeState = EventsOn('stream:state', state => this.stream = state)
    const unsubscribeLogs = EventsOn('stream:log', entries => this.entries = entries ?? [])
    void this.load()
    return () => {
      unsubscribeState()
      unsubscribeLogin()
      unsubscribeLogs()
      clearTimeout(this.copyTimer)
    }
  }

  async load() {
    this.error = ''
    try {
      const [settings, config, ffmpeg] = await Promise.all([
        api.GetSettings(), api.GetConfig(), api.HasFFmpeg(), this.refresh(),
      ])
      this.settings = settings
      this.config = normalize(config)
      this.network.reset(this.config)
      this.ffmpeg = ffmpeg
      const scan = this.detect()
      if (!settings.firstRunComplete) {
        await scan
        const primary = this.monitors.find(m => m.isPrimary)
        this.config = { ...this.config, monitor: primary?.index ?? config.monitor,
          fps: 60, resolution: '1920x1080' }
        this.page = 'Settings'
      }
      this.ready = true
      await this.listPresets()
    } catch (e) { this.error = String(e) }
  }

  async detect() {
    if (this.scanning) return
    this.scanning = true
    try { this.system = await api.DetectSystem() }
    catch (e) { this.error = 'Device detection failed. ' + String(e) }
    finally { this.scanning = false }
  }

  private async refresh() {
    // An event received during an IPC call is fresher than the requested snapshot.
    const previous = this.stream
    const entries = this.entries
    const [state, logs] = await Promise.all([api.GetState(), api.GetLogEntries()])
    if (this.stream === previous) this.stream = state
    if (this.entries === entries) this.entries = logs ?? []
  }

  async run(action: string, task: () => Promise<void>) {
    if (this.pending) return
    this.pending = action
    this.error = ''
    try {
      await task()
      return true
    } catch (e) {
      this.error = String(e)
      return false
    } finally { this.pending = '' }
  }

  control(action: 'Starting' | 'Stopping' | 'Restarting' | 'Retrying') {
    if (action === 'Starting' && this.networkDirty) return this.edit('Network')
    return this.run(action, async () => {
      this.localPrompt = ''
      this.checkedURL = ''
      try {
        if (action === 'Starting') {
          if (this.stream.status === 'error') await api.StopStream()
          await api.StartStream()
        } else if (action === 'Stopping') await api.StopStream()
        else if (action === 'Restarting') await api.RestartStream()
        else await api.RetryTunnel()
      } finally {
        await this.refresh()
        if (action === 'Starting' && !this.live) this.ffmpeg = await api.HasFFmpeg()
      }
    })
  }

  install() {
    return this.run('Downloading', async () => {
      await api.DownloadFFmpeg()
      this.ffmpeg = await api.HasFFmpeg()
      if (!this.ffmpeg) throw Error('FFmpeg could not be found after installation.')
      void this.detect()
    })
  }

  async checkLink() {
    if (!this.publicLink || this.checkingLink) return
    this.checkingLink = true
    this.checkedURL = this.stream.streamURL
    this.linkCheck = ''
    try {
      await api.CheckShareLink()
      this.linkCheck = 'Public playlist reached from this PC.'
    } catch (err) { this.linkCheck = String(err) }
    finally { this.checkingLink = false }
  }

  async copy(confirmedLocal = false) {
    const url = this.stream.streamURL
    if (!this.live || !url || this.pending) return
    if (!this.publicLink && (!confirmedLocal || this.localPrompt !== url)) {
      this.localPrompt = url
      return
    }
    this.localPrompt = ''
    try {
      if (!await ClipboardSetText(url)) throw Error('Could not copy the stream URL.')
      clearTimeout(this.copyTimer)
      this.copied = url
      this.copyTimer = window.setTimeout(() => this.copied = '', 2000)
    } catch (e) { this.error = String(e) }
  }

  edit(section: Section) {
    this.section = section
    this.page = 'Settings'
  }

  async listPresets() {
    this.presets = await api.ListPresets() ?? []
  }

  applyPreset(name: string) {
    if (this.live || !name) return
    return this.run('Loading', async () => {
      this.config = normalize(await api.LoadPreset(name))
      this.page = 'Stream'
    })
  }

  save(cfg: api.Config, settings = this.settings, fromSettings = false) {
    return this.run('Saving', async () => {
      const setup = !this.settings.firstRunComplete
      const restart = this.live && captureChanged(this.config, cfg)
      const refreshLink = this.live && (this.config.tunnel !== cfg.tunnel ||
        (cfg.tunnel === 'cloudflare' && this.config.cloudflareProtocol !== cfg.cloudflareProtocol))
      await api.SaveConfig(cfg)
      this.config = cfg
      if (fromSettings) this.network.reset(cfg)
      if (refreshLink) {
        this.checkedURL = ''
        this.localPrompt = ''
        await this.refresh()
      }
      if (restart) {
        try { await api.RestartStream() }
        finally { await this.refresh() }
      }
      if (setup) {
        await api.SavePreset('Default', cfg)
        await this.listPresets()
      }
      if (setup || settings.closeBehavior !== this.settings.closeBehavior) {
        await api.SaveSettings(settings)
        this.settings = settings
      }
      this.page = 'Stream'
    })
  }
}
