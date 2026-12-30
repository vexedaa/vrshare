<script lang="ts">
  import { onMount } from 'svelte'
  import { Plus, RefreshCw, X } from '@lucide/svelte'
  import { ListWindowProcesses } from '../../wailsjs/go/gui/App'

  let { selected = $bindable(), live }: { selected: string[], live: boolean } = $props()
  let processes = $state<string[]>([])
  let query = $state('')
  let loading = $state(false)
  let error = $state('')
  const search = $derived(query.trim().toLowerCase())
  const chosen = $derived(selected.map(name => name.toLowerCase()))
  const available = $derived(processes.filter(name => !chosen.includes(name) && name.includes(search)))
  const manual = $derived(/^[^\\/:*?"<>|]+\.exe$/.test(search) && !chosen.includes(search) && !processes.includes(search))

  async function refresh() {
    loading = true
    error = ''
    try { processes = await ListWindowProcesses() ?? [] }
    catch { error = 'Couldn’t list open windows. Refresh or enter an executable name.' }
    finally { loading = false }
  }
  onMount(() => { void refresh() })

  function add(name: string) {
    selected = [...selected, name]
    query = ''
  }
</script>

<div class="row">
  <h2>Redact Window</h2>
  <span class="spacer"></span>
  <button type="button" class="plain" disabled={loading} onclick={refresh}>
    <RefreshCw size={15}/>{loading ? 'Scanning…' : 'Refresh apps'}
  </button>
</div>
<p>Black out every window of selected apps in the stream. Audio stays on its current setting. Overlapping windows may also be covered.</p>
{#if live}<p>Changes apply after capture restarts. Viewers may still see buffered video.</p>{/if}
{#if selected.length}
  <div class="selected">
    {#each selected as name}
      <button type="button" aria-label="Remove {name}" onclick={() => selected = selected.filter(n => n !== name)}>
        <span class="truncate">{name}</span><X size={15}/>
      </button>
    {/each}
  </div>
  <p>The mask briefly covers the path of a moving window. Opening or closing a selected window can briefly black out the stream.</p>
{/if}
<input type="search" aria-label="Find an app" placeholder="Search open apps or enter a name like Discord.exe"
  bind:value={query} onkeydown={event => {
    if (event.key !== 'Enter') return
    event.preventDefault()
    if (manual || available.includes(search)) add(search)
  }}/>
{#if error}<p role="alert">{error}</p>{/if}
<div class="apps">
  {#each available as name}
    <button type="button" aria-label="Redact {name}" onclick={() => add(name)}>
      <Plus size={16}/><span class="truncate">{name}</span>
    </button>
  {/each}
  {#if manual}
    <button type="button" onclick={() => add(search)}><Plus size={16}/><span class="truncate">Add {search}</span></button>
  {:else if !available.length && !loading && !error}
    <p>{chosen.includes(search) ? 'Already selected.' : 'No matching apps. Enter the full .exe name to add one.'}</p>
  {/if}
</div>

<style>
  p { font-size:13px; margin-top:4px }
  input { width:100%; margin:14px 0 10px }
  .selected { display:flex; gap:6px; flex-wrap:wrap; margin:12px 0 8px }
  .selected button { max-width:100%; background:#76efc414; color:var(--mint); border-color:#76efc445; height:33px }
  .apps { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(190px,100%),1fr)); gap:6px }
  .apps button { justify-content:start; font-weight:500 }
  .apps p { grid-column:1/-1 }
  [role=alert] { color:#ffce95 }
</style>
