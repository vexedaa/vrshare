<script lang="ts">
  import { onMount } from 'svelte'
  import { ListSessionLogs, ReadSessionLog, type SessionLog } from '../../wailsjs/go/gui/App'
  import type { Session } from './session.svelte'
  let { app }: { app: Session } = $props()
  let sessions = $state.raw<SessionLog[]>([])
  let selected = $state('')
  let text = $state('')
  const time = new Intl.DateTimeFormat(undefined, {timeStyle:'medium', hour12:false})
  onMount(() => {
    ListSessionLogs().then(list => sessions = list ?? []).catch(e => app.error = String(e))
  })
  async function read(name: string) {
    selected = name
    if (!name) return
    text = 'Reading…'
    try {
      const log = await ReadSessionLog(name)
      if (name === selected) text = log || 'No entries.'
    } catch (e) { if (name === selected) text = String(e) }
  }
</script>

<main class="pad">
  <div class="row">
    <h1>Logs</h1><span class="spacer"></span>
    <select aria-label="Session" value={selected} onchange={e => read(e.currentTarget.value)}>
      <option value="">Recent events</option>
      {#each sessions as log}<option value={log.name}>{log.date} · {Math.ceil(log.size/1024)} KB</option>{/each}
    </select>
  </div>
  <div class="scroll">
    {#if selected}
      <pre>{text}</pre>
    {:else}
      {#each app.entries.slice(-50).reverse() as entry}
        <div class="entry"><time>{time.format(new Date(entry.time))}</time><span>{entry.message}</span></div>
      {:else}<p>Events will appear here when you start streaming.</p>{/each}
    {/if}
  </div>
</main>
<style>
  main { display:flex; flex-direction:column; gap:21px }
  .scroll { background:#0a1018; padding:15px; border:1px solid var(--edge); border-radius:8px }
  .entry,pre { font:12px/1.7 var(--mono); overflow-wrap:anywhere; white-space:pre-wrap; margin:0 }
  .entry { display:flex; gap:17px; padding:5px 0 }
  time { color:var(--mint); flex:none }
</style>
