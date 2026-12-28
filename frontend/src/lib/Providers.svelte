<script lang="ts">
  import { onMount } from 'svelte'
  import { AuthorizeTunnel, GetTunnelProviders, type Provider } from '../../wailsjs/go/gui/App'
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
  let providers = $state.raw<Provider[]>([])
  let busy = $state(false)
  let message = $state('')
  let link = $state('')
  let timer: number
  let disposed = false
  let deadline = 0

  async function refresh(signIn = '') {
    if (busy) return
    clearTimeout(timer)
    busy = true
    try {
      if (signIn) {
        link = ''
        const result = await AuthorizeTunnel(signIn)
        if (result.startsWith('https://')) {
          link = result
          message = 'Finish signing in through your browser.'
          deadline = Date.now() + 180000
        } else message = result
      }
      providers = await GetTunnelProviders() ?? []
      if (link && providers.some(p => p.name === 'tailscale' && p.authorized)) {
        link = ''
        message = 'Signed in to Tailscale.'
      }
    } catch (err) { message = String(err) }
    finally {
      busy = false
      if (!disposed && link && Date.now() < deadline) timer = window.setTimeout(() => refresh(), 2500)
    }
  }
  onMount(() => {
    void refresh()
    return () => { disposed = true; clearTimeout(timer) }
  })
</script>

<div class="row"><small>Tunnel providers</small><span class="spacer"></span>
  <button type="button" class="plain" disabled={busy} onclick={() => refresh()}>{busy ? 'Checking…' : 'Refresh'}</button>
</div>
{#each providers as p}
  <div class="row provider"><b>{p.label}</b><span class="spacer"></span><p>{p.statusText}</p>
    {#if p.installed && !p.authorized}<button type="button" disabled={busy} onclick={() => refresh(p.name)}>Sign in</button>{/if}
  </div>
{/each}
{#if message}<p role="status">{message}</p>{/if}
{#if link}<button type="button" onclick={() => BrowserOpenURL(link)}>Open sign-in page</button>{/if}

<style>
  .provider { border-top:1px solid var(--edge); padding:9px 0 }
  p { font-size:13px }
</style>
