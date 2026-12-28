<script lang="ts">
  import { Trash2, Plus, Check } from '@lucide/svelte'
  import { SavePreset, DeletePreset } from '../../wailsjs/go/gui/App'
  import type { Session } from './session.svelte'
  import { video } from './format'

  let { app }: { app: Session } = $props()
  let name = $state('')
  let removing = $state('')
  const duplicate = $derived(app.presets.some(p => p.name.toLowerCase() === name.trim().toLowerCase()))
  function create(event: SubmitEvent) {
    event.preventDefault()
    if (duplicate || !name.trim()) return
    app.run('Saving', async () => {
      await SavePreset(name.trim(), app.config)
      name = ''
      await app.listPresets()
    })
  }
  function remove(name: string) {
    app.run('Deleting', async () => {
      await DeletePreset(name)
      removing = ''
      await app.listPresets()
    })
  }
</script>

<main class="pad">
  <h1>Presets</h1>
  <p>{app.live ? 'Stop streaming before switching presets.' : 'Presets change video and audio only. Network settings stay the same.'}</p>
  <form class="row" onsubmit={create}>
    <input aria-label="Preset name" placeholder="Preset name" bind:value={name} required maxlength="60"
      pattern={'[^\\\\/:*?"<>|]+'} title="Use a valid Windows filename."/>
    <button class="primary" disabled={!name.trim() || duplicate || app.busy}><Plus size={17}/>Save current settings</button>
  </form>
  {#if duplicate}<p role="alert">That name is already taken.</p>{/if}
  {#each app.presets as preset (preset.name)}
    <div class="row preset">
      <div class="spacer truncate"><h2 class="truncate">{preset.name}</h2>
        <p>Display {preset.config.monitor+1} · {video(preset.config)} · {preset.config.bitrate/1000} Mbps · Audio {preset.config.audio ? 'on' : 'off'}</p>
      </div>
      {#if removing === preset.name}
        <button onclick={() => removing = ''}>Cancel</button>
        <button class="danger" disabled={app.busy} onclick={() => remove(preset.name)}>Confirm delete</button>
      {:else}
        {#if preset.name === app.currentPreset}<strong class="row"><Check size={16}/>Active</strong>
        {:else}<button disabled={app.live || app.busy} onclick={() => app.applyPreset(preset.name)}>Apply</button>{/if}
        <button class="icon plain" aria-label="Delete {preset.name}" disabled={app.busy} onclick={() => removing = preset.name}><Trash2 size={16}/></button>
      {/if}
    </div>
  {:else}<p>No presets saved.</p>{/each}
</main>

<style>
  h1 { margin-bottom:5px }
  form { margin:23px 0 }
  input { flex:1 }
  .preset { padding:16px 0; border-top:1px solid var(--edge) }
  .preset p { font-size:13px; white-space:normal }
  strong { color:var(--mint); gap:6px }
</style>
