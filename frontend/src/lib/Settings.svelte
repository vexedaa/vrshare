<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { Video, AudioLines, Globe, Settings2, RefreshCw, EyeOff } from '@lucide/svelte'
  import { captureChanged, type Session } from './session.svelte'
  import { dimensions, destinations, signed } from './format'
  import Providers from './Providers.svelte'
  import RedactWindow from './RedactWindow.svelte'

  let { app }: { app: Session } = $props()
  let cfg = $state(untrack(() => ({...app.config, redactProcesses: [...(app.config.redactProcesses ?? [])]})))
  let closeBehavior = $state(untrack(() => app.settings.closeBehavior))
  const setup = $derived(!app.settings.firstRunComplete)
  const restart = $derived(app.live && captureChanged(app.config, cfg))
  const sections = [['Video', Video], ['Privacy', EyeOff], ['Audio', AudioLines], ['Network', Globe], ['App', Settings2]] as const
  const resolutions = ['', '1280x720', '1920x1080', '2560x1440', '3840x2160']
  const devices = $derived(app.system?.audioDevices?.filter(d => d.id) ?? [])
  const encoders = $derived(app.system?.encoders?.filter(e => e.type !== 'auto') ?? [])
  const auto = $derived(encoders.find(e => e.available)?.label)
  async function submit(event: SubmitEvent & { currentTarget: HTMLFormElement }) {
    event.preventDefault()
    const invalid = event.currentTarget.querySelector<HTMLInputElement>('input:invalid')
    if (invalid) {
      const fieldset = invalid.closest('fieldset')
      const index = Array.from(event.currentTarget.querySelectorAll('fieldset')).findIndex(el => el === fieldset)
      app.section = sections[index][0]
      await tick()
      invalid.reportValidity()
      return
    }
    const { destination, protocol, port } = app.network
    app.save({...$state.snapshot(cfg), tunnel:destination, cloudflareProtocol:protocol, port},
      { firstRunComplete:true, closeBehavior }, true)
  }
</script>

<form novalidate onsubmit={submit}>
  <div class="heading row">
    <h1>{setup ? 'Set up VRShare' : 'Settings'}</h1>
    <span class="spacer"></span>
    <button type="button" class="plain" disabled={app.scanning || app.busy} onclick={() => app.detect()}><RefreshCw size={16}/>{app.scanning ? 'Scanning…' : 'Refresh devices'}</button>
  </div>
  <div class="layout">
    <nav aria-label="Settings sections">
      {#each sections as [name, Icon]}
        <button type="button" aria-current={app.section === name ? 'page' : undefined} onclick={() => app.section = name}><Icon size={18}/>{name}</button>
      {/each}
    </nav>
    <div class="scroll">
      <fieldset hidden={app.section !== 'Video'} disabled={app.busy}>
        <label>Display
          <select bind:value={cfg.monitor}>
            {#if !app.monitors.some(m => m.index === cfg.monitor)}<option value={cfg.monitor}>Display {cfg.monitor+1} · {app.scanning ? 'Scanning…' : 'Saved'}</option>{/if}
            {#each app.monitors as mon}<option value={mon.index}>Display {mon.index+1}{mon.isPrimary ? ' · Primary' : ''}{mon.resolution.includes('x') ? ' · ' + dimensions(mon.resolution) : ''}</option>{/each}
          </select>
        </label>
        <label>Resolution
          <select bind:value={cfg.resolution}>
            {#each resolutions as res}<option value={res}>{dimensions(res) || 'Native'}</option>{/each}
            {#if !resolutions.includes(cfg.resolution)}<option value={cfg.resolution}>{dimensions(cfg.resolution)}</option>{/if}
          </select>
        </label>
        <label>Frame rate (fps)<input required type="number" min="1" max="120" bind:value={cfg.fps}/></label>
        <label>Target bitrate (kbps)<input required type="number" min="100" max="50000" bind:value={cfg.bitrate}/></label>
        <label class="wide">Encoder
          <select bind:value={cfg.encoder}>
            <option value="auto">Auto · {auto || 'Detect on start'}</option>
            {#each encoders as enc}
              <option value={enc.type} disabled={!enc.available}>{enc.label}{enc.available ? '' : ' · Unavailable'}</option>
            {/each}
            {#if cfg.encoder !== 'auto' && !encoders.some(e => e.type === cfg.encoder)}<option value={cfg.encoder}>{cfg.encoder} · Saved</option>{/if}
          </select>
        </label>
        <p class="wide">Auto checks for hardware encoding each time you start a stream.</p>
        <label class="wide toggle"><input type="checkbox" bind:checked={cfg.lowLatency}/> Shorter stream segments</label>
        <p class="wide">At 10 fps or higher, publish about every 0.6 seconds to reduce delay. Turn this off if your player buffers more often.</p>
      </fieldset>
      <fieldset hidden={app.section !== 'Privacy'} disabled={app.busy}>
        {#if app.section === 'Privacy'}
          <div class="wide"><RedactWindow bind:selected={cfg.redactProcesses} live={app.live}/></div>
        {/if}
      </fieldset>
      <fieldset hidden={app.section !== 'Audio'} disabled={app.busy}>
        <label class="wide toggle"><input type="checkbox" disabled={app.live} bind:checked={cfg.audio}/> Capture audio {app.live ? '· Stop the stream to change this' : ''}</label>
        <label class="wide">Audio source
          <select disabled={!cfg.audio} bind:value={cfg.audioDevice}>
            <option value="">All system audio except VRChat</option>
            {#each devices as device}<option value={device.id}>{device.name}</option>{/each}
            {#if cfg.audioDevice && !devices.some(d => d.id === cfg.audioDevice)}
              <option value={cfg.audioDevice}>{app.scanning ? 'Finding saved device…' : 'Saved device disconnected · Sending silence'}</option>
            {/if}
          </select>
        </label>
        <label>Gain · {signed(cfg.audioGain)} dB<input disabled={!cfg.audio} type="range" min="-20" max="30" bind:value={cfg.audioGain}/></label>
        <label>Sync offset (ms)<input disabled={!cfg.audio} required type="number" min="-5000" max="5000" bind:value={cfg.avSyncOffsetMs}/></label>
        <p class="wide">If audio is late, use a positive offset to play it earlier. If audio is early, use a negative offset. Start at 0 ms.</p>
      </fieldset>
      <fieldset class="network" hidden={app.section !== 'Network'} disabled={!!app.pending}>
        <label>Destination
          <select bind:value={app.network.destination} disabled={!!app.network.action}>
            {#each Object.entries(destinations) as [id, name]}<option value={id}>{name}</option>{/each}
          </select>
        </label>
        <label>Local port<input type="number" required min="1" max="65535" bind:value={app.network.port} disabled={app.live}/></label>
        {#if app.section === 'Network'}<div class="wide"><Providers {app}/></div>{/if}
      </fieldset>
      <fieldset hidden={app.section !== 'App'} disabled={app.busy}>
        <label class="wide">When I close VRShare
          <select bind:value={closeBehavior}>
            <option value="tray">Minimize and keep streaming</option>
            <option value="quit">Quit and stop streaming</option>
          </select>
        </label>
        <p class="wide">FFmpeg {app.ffmpeg ? 'is installed.' : 'is required to start streaming.'}</p>
        {#if !app.ffmpeg}<button type="button" onclick={() => app.install()}>{app.pending === 'Downloading' ? 'Downloading…' : 'Download FFmpeg'}</button>{/if}
      </fieldset>
    </div>
  </div>
  <footer>
    {#if app.networkDirty}<p>{app.network.destination ? 'Public sharing · Anyone with the link can watch.' : 'Local only · Same network required.'}</p>
    {:else if setup}<p>You can change these settings later.</p>
    {:else if restart}<p>Viewers may see a brief pause.</p>{/if}
    <span class="spacer"></span>
    {#if !setup}<button type="button" disabled={app.busy} onclick={() => {app.network.reset(app.config); app.page = 'Stream'}}>Cancel</button>{/if}
    <button class="primary" disabled={app.busy}>{app.pending === 'Saving' ? 'Saving…' : setup ? 'Finish setup' : restart ? 'Save & restart capture' : 'Save settings'}</button>
  </footer>
</form>

<style>
  form { display:flex; flex-direction:column; flex:1; min-height:0 }
  .layout { display:grid; grid-template-columns:21% 1fr; flex:1; min-height:0; padding:0 var(--inset); gap:var(--inset) }
  .heading { padding:clamp(9px,3vh,26px) var(--inset) }
  nav { display:flex; flex-direction:column; gap:4px; overflow:auto }
  nav button { flex:none; background:transparent; justify-content:start; color:var(--muted); border:0 }
  nav button[aria-current] { background:#72edc412; color:var(--mint) }
  fieldset { padding:1px 3px 20px; margin:0; border:0; min-width:0; max-width:820px }
  fieldset:not([hidden]) { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:16px 22px }
  fieldset.network:not([hidden]) { grid-template-columns:minmax(0,2fr) minmax(125px,1fr); gap:12px 16px }
  .wide { grid-column:1/-1 }
  label { display:flex; flex-direction:column; gap:7px; font-weight:700 }
  .toggle { flex-direction:row; align-items:center }
  input[type=range] { height:36px; margin:0 }
  input[type=checkbox] { width:18px; height:18px; margin:0 }
  p { font-size:13px }
</style>
