<script lang="ts">
  import { onMount } from 'svelte'
  import { Cast, Layers, History, Settings2, Copy, Check, Square, X } from '@lucide/svelte'
  import Dashboard from './lib/Dashboard.svelte'
  import Settings from './lib/Settings.svelte'
  import Logs from './lib/Logs.svelte'
  import Presets from './lib/Presets.svelte'
  import { Session } from './lib/session.svelte'
  import { elapsed } from './lib/format'

  const app = new Session()
  const version = import.meta.env.VITE_VRSHARE_VERSION || 'dev'
  const pages = [['Stream', Cast], ['Presets', Layers], ['Logs', History]] as const
  onMount(() => app.connect())
</script>

<header>
  <div class="brand">
    <svg viewBox="0 0 36 36" fill="none" stroke="currentColor" stroke-width="3.4" stroke-linejoin="round" aria-hidden="true">
      <path d="M3 8L13 27L23 8M18 27L28 8M26 22Q29 20 28 17M30 26Q36 22 33 15"/>
    </svg>
    <div>VRShare<span class="version">{version}</span></div>
  </div>
  {#if app.ready && app.settings.firstRunComplete}
    <nav aria-label="Main">
      {#each pages as [name, Icon]}
        <button aria-current={app.page === name ? 'page' : undefined} onclick={() => app.page = name}>
          <Icon size={17}/>{name}
        </button>
      {/each}
    </nav>
    <span class="spacer"></span>
    <div class={['status', {live: app.live}]}>
      {app.live ? elapsed(app.stream.uptime) : app.stream.status === 'starting' || app.pending === 'Starting' ? 'Starting' : 'Off air'}
    </div>
    {#if app.live && app.page !== 'Stream'}
      <button class="icon" aria-label="Copy link" title={app.publicLink ? 'Copy public link' : 'Copy local-only link'} disabled={!app.stream.streamURL || app.busy} onclick={() => app.copy()}>
        {#if app.copied && app.copied === app.stream.streamURL}<Check size={17}/>{:else}<Copy size={17}/>{/if}
      </button>
      <button class="danger icon" aria-label="Stop stream" title="Stop stream" disabled={app.busy} onclick={() => app.control('Stopping')}><Square size={15} fill="currentColor"/></button>
    {/if}
    <button class="icon" title="Settings" aria-label="Settings" aria-current={app.page === 'Settings' ? 'page' : undefined}
      onclick={() => app.page = 'Settings'}><Settings2 size={19}/></button>
  {:else if app.ready}
    <span class="spacer"></span><small>First-time setup</small>
  {/if}
</header>
{#if app.live && app.localPrompt && app.localPrompt === app.stream.streamURL}
  <div class="notice" role="alert">
    <span>This link only works on your local network. Remote viewers need a public tunnel.</span>
    <button onclick={() => { app.localPrompt = ''; app.edit('Network') }}>Network settings</button>
    <button disabled={app.busy} onclick={() => app.copy(true)}>Copy local link</button>
    <button class="icon" aria-label="Cancel copy" onclick={() => app.localPrompt = ''}><X size={16}/></button>
  </div>
{:else if app.ready && app.networkDirty && app.page !== 'Settings'}
  <div class="notice" role="status"><span>Network changes haven’t been saved.</span>
    <button onclick={() => app.edit('Network')}>Review changes</button>
    <button disabled={app.busy} onclick={() => app.network.reset(app.config)}>Discard</button>
  </div>
{/if}
{#if app.error}
  <div class="notice" role="alert"><span>{app.error}</span>
    {#if app.ready}
      <button class="icon" aria-label="Dismiss error" onclick={() => app.error = ''}><X size={16}/></button>
    {:else}
      <button onclick={() => app.load()}>Try again</button>
    {/if}
  </div>
{/if}
{#if !app.ready}
  <main class="center">{app.error ? 'Unable to open VRShare' : app.scanning ? 'Finding displays and audio devices…' : 'Opening VRShare…'}</main>
{:else if app.page === 'Stream'}
  <Dashboard {app}/>
{:else if app.page === 'Settings'}
  <Settings {app}/>
{:else if app.page === 'Logs'}
  <Logs {app}/>
{:else}
  <Presets {app}/>
{/if}

<style>
  header { display:flex; align-items:center; gap:12px; padding:0 var(--inset); height:clamp(54px,11.5vh,74px); border-bottom:1px solid var(--edge); flex:none }
  .brand { display:flex; gap:6px; align-items:center; font-size:21px; font-weight:800; letter-spacing:-1px; line-height:1.1 }
  .brand svg { width:33px; color:var(--mint) }
  .version { display:block; margin-top:2px; font:11px/1.2 var(--mono); color:var(--muted); letter-spacing:normal; white-space:nowrap }
  nav { display:flex; gap:clamp(15px,3vw,36px); margin-left:clamp(15px,5vw,70px); height:100% }
  nav button { height:100%; padding:2px 0 0; color:var(--muted); border:none; border-bottom:2px solid transparent; border-radius:0; background:transparent }
  nav button:hover { background:transparent; color:white }
  nav button[aria-current] { border-bottom-color:currentColor }
  header button[aria-current] { color:var(--mint) }
  .status { font:12px var(--mono); text-transform:uppercase; display:flex; align-items:center; gap:9px; color:var(--muted) }
  .status::before { content:''; width:8px; height:8px; background:#728193; border-radius:50% }
  .live { color:var(--mint) }
  .live::before { background:currentColor; box-shadow:0 0 10px #6df2bf70 }
  @media(max-width:780px) {
    header { gap:8px }
    nav { margin-left:8px; gap:17px }
    nav :global(svg) { display:none }
    .brand { font-size:18px }
  }
</style>
