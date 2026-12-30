<script lang="ts">
  import { Monitor, Check, RefreshCw, Radio, Cpu, Video, Gauge, AudioLines, Globe,
    ChevronRight, Layers, Copy, Square, RotateCw, Download, EyeOff } from '@lucide/svelte'
  import type { Session, Section } from './session.svelte'
  import { destinations, dimensions, encoders, signed, video } from './format'
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'

  let { app }: { app: Session } = $props()
  const cfg = $derived(app.config)
  const stream = $derived(app.stream)
  const count = $derived(cfg.redactProcesses?.length ?? 0)
  const audio = $derived(!cfg.audio ? 'Off' : (cfg.audioDevice ? 'Device' : 'System') + ' · ' + signed(cfg.audioGain) + ' dB')
  const rows = $derived([
    { title: 'Video', value: video(cfg), icon: Video, section: 'Video' },
    { title: 'Encoder', value: encoders[cfg.encoder], icon: Cpu, section: 'Video' },
    { title: 'Bitrate', value: cfg.bitrate / 1000 + ' Mbps', icon: Gauge, section: 'Video' },
    { title: 'Redact Window', value: count ? count + (count === 1 ? ' app' : ' apps') : 'Off', icon: EyeOff, section: 'Privacy' },
    { title: 'Audio', value: audio, icon: AudioLines, section: 'Audio' },
    { title: 'Network', value: destinations[cfg.tunnel], icon: Globe, section: 'Network' }
  ] as const)
  const missing = $derived(app.monitors.length > 0 && !app.monitor)
  const copied = $derived(app.copied && app.copied === stream.streamURL)
  function open(section: Section) { app.edit(section) }
</script>

{#if !app.ffmpeg && !app.live}
  <div class="notice"><span>Install FFmpeg to capture and encode your screen.</span>
    <button disabled={app.busy} onclick={() => app.install()}><Download size={16}/>{app.pending === 'Downloading' ? 'Downloading…' : 'Download FFmpeg'}</button>
  </div>
{:else if stream.status === 'error' && !app.error}
  <div class="notice" role="alert"><span>{stream.error}</span><button onclick={() => app.page = 'Logs'}>View logs</button></div>
{:else if app.live && stream.tunnelError}
  <div class="notice" role="alert"><span>Local link only. {stream.tunnelError}</span>
    {#if stream.tunnelApprovalURL}
      <button onclick={() => BrowserOpenURL(stream.tunnelApprovalURL)}>Approve Funnel</button>
    {/if}
    <button disabled={app.busy} onclick={() => app.control('Retrying')}>{app.pending === 'Retrying' ? 'Retrying…' : 'Retry tunnel'}</button>
  </div>
{/if}

{#if app.live}
  <main class="live">
    <div class="scene">
      <h1 class={{warning:stream.stalled}}>{stream.stalled ? 'Waiting for video' : 'On air'}</h1>
      <p><strong class={app.publicLink ? 'public' : 'local'}>{app.publicLink ? 'Public link' : 'Local only'}</strong>　·　Display {cfg.monitor + 1}　·　{video(cfg)}{#if stream.audioStarved}　·　<span class="warning">Sending silence</span>{/if}</p>
      <div class="link">
        <input aria-label="Stream URL" readonly value={stream.streamURL} onclick={e => e.currentTarget.select()}/>
        <button class="primary" disabled={!stream.streamURL || app.busy} onclick={() => app.copy()}>
          {#if copied}<Check size={17}/>Copied{:else}<Copy size={17}/>Copy link{/if}
        </button>
      </div>
      {#if app.checkedURL === stream.streamURL && app.linkCheck}<p class="result" role="status">{app.linkCheck}</p>{/if}
    </div>
    <dl>
      <div><dt>Viewers</dt><dd>{stream.viewerCount}</dd></div>
      <div><dt>Frame rate</dt><dd>{stream.fps ? stream.fps.toFixed(1) : '—'} <span>fps</span></dd></div>
      <div title="Recent encoded frames per second divided by the target. Viewer playback may differ."><dt>Host pace</dt><dd>{stream.speed ? stream.speed.toFixed(2) + '×' : '—'}</dd></div>
      <div title="Frames repeated by FFmpeg in the last 10 seconds"><dt>Repeats · 10s</dt><dd>{stream.stalled ? '—' : stream.recentDuplicates}</dd></div>
      <div title="Total dropped by the current encoder"><dt>Dropped</dt><dd>{stream.droppedFrames}</dd></div>
      <div title="Time since the host published a segment. Viewer delay depends on the network and player."><dt>Segment age</dt>
        <dd class={{warning:stream.stalled}}>{stream.segmentAgeMs >= 0 ? (stream.segmentAgeMs / 1000).toFixed(1) : '—'} <span>s</span></dd>
      </div>
      <div><dt>{stream.bitrate ? 'Bitrate' : 'Target bitrate'}</dt><dd>{(stream.bitrate || cfg.bitrate) / 1000} <span>Mbps</span></dd></div>
    </dl>
    <div class="shortcuts">
      {#if app.monitors.length > 1}
        <div class="switcher">
          <Monitor size={18}/>
          {#each app.monitors as monitor}
            <button aria-pressed={cfg.monitor === monitor.index} aria-label="Display {monitor.index+1}"
              title="Switch to display {monitor.index+1}" disabled={app.busy}
              onclick={() => cfg.monitor !== monitor.index && app.save({...cfg, monitor:monitor.index})}>{monitor.index+1}</button>
          {/each}
        </div>
      {:else}
        <button onclick={() => open('Video')}><Monitor size={18}/>Display {cfg.monitor + 1}<ChevronRight size={15}/></button>
      {/if}
      {#each rows.slice(3) as row}
        <button onclick={() => open(row.section)}><row.icon size={18}/>{row.section === 'Privacy' ? 'Redact · ' + row.value : row.title === 'Network' && !app.publicLink ? 'Local network' : row.value}<ChevronRight size={15}/></button>
      {/each}
    </div>
  </main>
  <footer>
    <button disabled={app.busy} onclick={() => app.control('Restarting')}><RotateCw size={17}/>{app.pending === 'Restarting' ? 'Restarting…' : 'Restart capture'}</button>
    {#if app.publicLink}
      <button disabled={app.busy || app.checkingLink} onclick={() => app.checkLink()}><Globe size={17}/>{app.checkingLink ? 'Checking…' : 'Check link'}</button>
    {/if}
    <span class="spacer"></span>
    <button class="danger go" disabled={app.busy} onclick={() => app.control('Stopping')}><Square size={14} fill="currentColor"/>{app.pending === 'Stopping' ? 'Stopping…' : 'Stop stream'}</button>
  </footer>
{:else}
  <main class="setup">
    <section class="picker">
      <div class="row">
        <h1>Choose a display</h1><span class="spacer"></span>
        <button class="icon plain" aria-label="Refresh devices" title="Refresh devices" disabled={app.scanning || app.busy} onclick={() => app.detect()}>
          <RefreshCw size={17} class={app.scanning ? 'spin' : ''}/>
        </button>
      </div>
      <div class={['screens', {single: app.monitors.length === 1}]}>
        {#each app.monitors as monitor (monitor.index)}
          <button class="screen" aria-pressed={monitor.index === cfg.monitor} aria-label="Display {monitor.index + 1}"
            disabled={app.busy} onclick={() => monitor.index !== cfg.monitor && app.save({...cfg, monitor:monitor.index})}>
            {monitor.index + 1}
            {#if monitor.index === cfg.monitor}<span><Check size={15} strokeWidth={3}/></span>{/if}
          </button>
        {:else}
          <p>{app.scanning ? 'Detecting displays…' : 'No displays detected. Refresh to scan again.'}</p>
        {/each}
      </div>
      <div class="row detail">
        <Monitor size={31} strokeWidth={1.6}/>
        <div><h2>Display {cfg.monitor + 1}</h2>
          <p>{missing ? 'Unavailable. Choose another display.' : [app.monitor?.resolution?.includes('x') ? dimensions(app.monitor.resolution) : '', app.monitor?.isPrimary ? 'Primary display' : ''].filter(Boolean).join('  ·  ')}</p>
        </div>
      </div>
    </section>
    <section class="output">
      <small>Stream output</small>
      {#each rows as row, i}
        {#if i === 4}<small>Audio &amp; delivery</small>{/if}
        <button disabled={app.busy} onclick={() => open(row.section)}>
          <row.icon size={19}/>{row.title}<b class="truncate">{row.value}</b><ChevronRight size={16}/>
        </button>
      {/each}
    </section>
  </main>
  <footer>
    <Layers size={18}/><label for="preset">Preset</label>
    <select id="preset" disabled={app.busy || !app.presets.length} value={app.currentPreset} onchange={e => app.applyPreset(e.currentTarget.value)}>
      <option disabled value="">Custom</option>
      {#each app.presets as preset}<option value={preset.name}>{preset.name}</option>{/each}
    </select>
    <span class="spacer"></span>
    <button class="primary go" disabled={app.busy || !app.ffmpeg || missing || app.networkDirty} onclick={() => app.control('Starting')}>
      <Radio size={21}/>{app.pending === 'Starting' || stream.status === 'starting' ? 'Starting…' : 'Start stream'}
    </button>
  </footer>
{/if}

<style>
  .setup { display:grid; grid-template-columns:56% 44% }
  .picker,.output { display:flex; flex-direction:column; min-width:0; padding:clamp(15px,4vh,38px) var(--inset); min-height:295px }
  .picker { background:radial-gradient(#b1c9ed18 1px, transparent 1px) center/16px 16px,#0c121b; border-right:1px solid var(--edge) }
  .screens { flex:1; display:flex; justify-content:safe center; align-items:safe center; gap:14px; overflow:auto; padding:9px 4px 21px; container-type:size }
  .screen { position:relative; flex:none; font-size:30px; color:#a4adba; border:2px solid #48515f; background:#1a222d; border-radius:9px; box-shadow:inset 0 0 0 4px #0b1119; width:min(37cqw,145cqh); height:min(24cqw,90cqh); min-height:72px; min-width:100px }
  .screen::after { content:''; position:absolute; height:4px; width:26%; border-radius:2px; top:calc(100% + 8px); background:#48515f }
  .screen:hover:enabled { border-color:#97a8be }
  .screen[aria-pressed=true],.screen[aria-pressed=true]:hover:enabled {
    width:min(58cqw,180cqh); height:min(30cqw,94cqh); background: url(./repeater.svg) 95% center/cover;
    border-color:var(--mint); color:white; text-shadow:0 2px 8px #000; justify-content:start; padding-left:7cqw; box-shadow:inset 0 0 0 4px #0b1119,0 6px 22px #42dbb224
  }
  .single .screen[aria-pressed=true],.single .screen[aria-pressed=true]:hover:enabled { width:min(88cqw,189cqh); height:min(45cqw,94cqh); font-size:36px; padding-left:11cqw }
  .screen[aria-pressed=true]::after { background:var(--mint) }
  .screen span { color:#09291f; background:var(--mint); position:absolute; right:10px; top:10px; border-radius:50%; width:20px; height:20px; display:grid; place-items:center }
  .detail { min-height:50px; margin:8px 0 }
  .detail p { font-size:13px }
  .output { justify-content:center }
  .output button { flex:1; min-height:36px; max-height:80px; justify-content:start; padding:0; border:none; border-bottom:1px solid var(--edge); border-radius:0; background:transparent; font-weight:500; color:var(--muted) }
  .output button:hover:enabled { color:var(--mint); background:transparent }
  .output button:last-child { border:none }
  .output b { color:#f2f6f9; margin-left:auto }
  .output small { margin-bottom:clamp(4px,1.5vh,14px) }
  .output small:last-of-type { margin-top:clamp(13px,4vh,35px) }
  footer label,footer :global(svg:first-child) { color:var(--muted) }
  footer .go { color:#07231c; font-size:16px; height:clamp(40px,8vh,48px); padding:0 23px; border-radius:30px }
  footer .danger { color:#ffb4af }
  footer .go :global(svg) { color:inherit }
  .live { display:flex; flex-direction:column }
  .scene { background:url(./repeater.svg) center/100% 100%; flex:1; min-height:184px; display:flex; flex-direction:column; justify-content:center; padding:20px var(--inset); gap:8px }
  .scene h1 { font-size:clamp(35px,8vh,58px) }
  .scene p { color:#d2deee }
  .scene .result { font-size:13px; max-width:55%; text-shadow:0 1px 3px #000 }
  .public { color:var(--mint) }
  .warning { color:#ffce95 }
  @media(max-width:820px) {
    dl dt,dl dd span { font-size:12px }
    dl dd { font-size:18px }
  }
  .local { color:#ffce95 }
  .link { margin-top:11px; display:flex; gap:7px; width:53% }
  .link input { flex:1; font:12px var(--mono); background:#09111ed9!important; text-overflow:ellipsis }
  .link button { min-width:105px }
  dl,.shortcuts { display:flex; justify-content:space-between; padding:clamp(15px,4vh,40px) var(--inset); border-bottom:1px solid var(--edge) }
  dt,dd span { font:13px Manrope,sans-serif; color:var(--muted) }
  dd { font:clamp(21px,2.75vw,32px) var(--mono); margin-top:6px }
  .shortcuts { padding-block:clamp(12px,3vh,26px); border:none }
  .shortcuts button { background:none; border:none; padding:0 }
  .switcher { display:flex; align-items:center; gap:6px; max-width:35%; overflow-x:auto }
  .switcher button { flex:none; width:34px; height:34px; border:1px solid var(--edge) }
  .switcher button[aria-pressed=true] { color:var(--mint); border-color:var(--mint); background:#72edc412 }
  .shortcuts :global(svg:first-child) { color:var(--mint) }
  .shortcuts :global(svg:last-child) { color:var(--muted) }
  :global(.spin) { animation:turn 1s linear infinite }
  @keyframes turn { to { transform:rotate(360deg) } }
  @media(max-height:460px) {
    .picker,.output { padding-block:7px; min-height:235px }
    .detail { margin:0 }
    .output small { margin-bottom:0 }
    .output small:last-of-type { margin-top:7px }
    .scene { min-height:125px; gap:1px; padding-block:6px }
    .link { margin-top:4px }
    dl,.shortcuts { padding-block:5px }
  }
</style>
