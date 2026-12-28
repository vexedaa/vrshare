<script lang="ts">
  import { onMount } from 'svelte'
  import { Cloud, Globe, RefreshCw, ExternalLink, ArrowRightLeft, LogOut } from '@lucide/svelte'
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
  import type { Session } from './session.svelte'
  import type { AccountAction } from './network.svelte'

  let { app }: { app: Session } = $props()
  const net = $derived(app.network)
  const ts = $derived(net.tailscale)
  const cf = $derived(net.cloudflare)
  const otherAccounts = $derived(ts?.profiles?.filter(profile => !profile.selected) ?? [])
  const locked = $derived(app.live || net.checking || !!net.action)
  let dialog: HTMLDialogElement
  let operation = $state<AccountAction>('switch')
  let selected = $state('')

  function confirm(action: AccountAction) {
    operation = action
    selected = otherAccounts[0]?.id ?? ''
    dialog.showModal()
  }

  onMount(() => { void net.refresh() })
</script>

<div class="row intro">
  <p>{net.destination ? 'Anyone with the public link can watch.' : 'Local only. Viewers must be on your network.'}</p>
  <span class="spacer"></span>
  <button type="button" class="plain" disabled={net.checking || !!net.action} onclick={() => net.refresh()}>
    <RefreshCw size={14}/>{net.checking ? 'Checking…' : 'Refresh'}
  </button>
</div>

<div class={['providers', {cloudFirst:net.destination === 'cloudflare'}]}>
  <section aria-label="Tailscale Funnel">
    <div class="row">
      <Globe size={18}/><h2>Tailscale Funnel</h2>
      <span class="spacer"></span>
      <span class={['state',{ready:ts?.ready}]}>{ts?.statusText || 'Checking…'}</span>
    </div>
    {#if ts?.account}<p class="identity">{ts.account}</p>{/if}
    {#if ts && !ts.installed}
      <button type="button" onclick={() => BrowserOpenURL('https://tailscale.com/download/windows')}>Install Tailscale <ExternalLink size={14}/></button>
    {:else if ts}
      {#if net.action === 'login'}
        <p role="status">{net.signInURL ? 'Finish signing in through your browser.' : 'Requesting sign-in…'}</p>
        <div class="row actions">
          {#if net.signInURL}<button type="button" onclick={() => BrowserOpenURL(net.signInURL)}>Open sign-in page</button>{/if}
          <button type="button" onclick={() => net.cancelLogin()}>Cancel sign-in</button>
        </div>
      {:else}
        <div class="row actions">
          {#if ts.authorized || otherAccounts.length}
            <button type="button" disabled={locked} onclick={() => confirm('switch')}><ArrowRightLeft size={15}/>Switch account</button>
          {/if}
          {#if ts.authorized}
            <button type="button" disabled={locked} onclick={() => confirm('logout')}><LogOut size={15}/>Sign out</button>
          {:else}
            <button type="button" disabled={locked} onclick={() => net.account('login')}>Sign in</button>
          {/if}
          {#if net.action}<p role="status">Updating account…</p>{/if}
        </div>
        {#if !ts.authorized}<p>Signing in selects Tailscale for public sharing. Save to apply.</p>{/if}
      {/if}
      {#if ts.authorized && !ts.ready}
        {#if ts.statusText === 'Disconnected'}
          <p>Reconnect in the Tailscale app, then refresh.</p>
        {:else if app.live && app.stream.tunnelApprovalURL}
          <button type="button" onclick={() => BrowserOpenURL(app.stream.tunnelApprovalURL)}>Approve Funnel <ExternalLink size={14}/></button>
        {:else}
          <p>Funnel needs HTTPS and permission to share publicly. Start the stream to request approval.</p>
          <button type="button" onclick={() => BrowserOpenURL('https://tailscale.com/docs/features/tailscale-funnel')}>Funnel setup <ExternalLink size={14}/></button>
        {/if}
      {/if}
      {#if app.live}<p>Stop streaming to change accounts or the local port.</p>{/if}
    {/if}
    {#if net.message}<p role="status">{net.message}</p>{/if}
  </section>

  <section aria-label="Cloudflare Quick Tunnel">
    <div class="row">
      <Cloud size={19}/><h2>Cloudflare Quick Tunnel</h2>
      <span class="spacer"></span>
      <span class={['state',{ready:cf?.ready}]}>{cf?.statusText || 'Checking…'}</span>
    </div>
    {#if cf && !cf.installed}
      <button type="button" onclick={() => BrowserOpenURL('https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/')}>Install cloudflared <ExternalLink size={14}/></button>
    {/if}
    {#if net.destination === 'cloudflare'}
      <div class="row protocol">
        <label for="transport">Connection protocol</label>
        <select id="transport" bind:value={net.protocol}>
          <option value="">Automatic</option>
          <option value="quic">QUIC (UDP)</option>
          <option value="http2">HTTP/2 (TCP)</option>
        </select>
      </div>
      <p>No account needed. Each connection creates a new public URL.</p>
    {:else}
      <p>Select Cloudflare to configure its connection. No sign-in required.</p>
    {/if}
  </section>
</div>

<dialog bind:this={dialog} aria-labelledby="account-title">
  <h2 id="account-title">{operation === 'logout' ? 'Sign out of Tailscale?' : 'Switch Tailscale account'}</h2>
  <p>This changes Tailscale for the entire PC and can disconnect other apps.
    {operation === 'logout' ? 'You’ll need to authenticate again to use this account.' : 'Switching selects Tailscale for public sharing. Save to apply the destination.'}</p>
  {#if operation === 'switch'}
    <select aria-label="Tailscale account" bind:value={selected}>
      {#each otherAccounts as profile}<option value={profile.id}>{profile.account} · {profile.tailnet}</option>{/each}
      <option value="">Sign in to another account…</option>
    </select>
  {:else if ts?.account}
    <p class="identity">{ts.account}</p>
  {/if}
  <div class="row">
    <span class="spacer"></span>
    <button type="button" onclick={() => dialog.close()}>Keep account</button>
    <button type="button" class={operation === 'logout' ? 'danger' : 'primary'} disabled={locked}
      onclick={() => {dialog.close(); net.account(operation === 'switch' && !selected ? 'login' : operation, selected)}}>
      {operation === 'logout' ? 'Confirm sign out' : selected ? 'Confirm switch' : 'Continue to sign in'}
    </button>
  </div>
</dialog>

<style>
  .providers { display:flex; flex-direction:column }
  .cloudFirst section:last-child { order:-1 }
  section { border-top:1px solid var(--edge); padding:13px 0; display:grid; gap:8px; justify-items:start }
  .row { width:100%; gap:8px }
  .intro { margin:-4px 0 6px }
  .intro button { padding:0 4px }
  h2 { font-size:15px }
  p,.state,button,select,.protocol { font-size:13px }
  p { line-height:1.45; overflow-wrap:anywhere }
  button,select { height:33px }
  .actions { flex-wrap:wrap }
  .state { color:#ffcc99; text-align:right }
  .ready,section :global(svg:first-child) { color:var(--mint) }
  .identity { color:#d4dfef; overflow-wrap:anywhere }
  dialog { width:min(400px,90vw); border-radius:14px; background:var(--surface); border:1px solid var(--edge); color:inherit; padding:23px }
  dialog::backdrop { background:#02070cbe }
  dialog p,dialog select { margin:13px 0 }
  dialog select { width:100% }
  dialog h2 { font-size:19px }
  dialog .row { margin-top:15px }
  @media(max-width:760px) { section .row { flex-wrap:wrap } }
</style>
