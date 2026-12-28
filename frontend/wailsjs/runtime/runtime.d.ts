import type { StreamState, LogEntry } from '../go/gui/App'
export function EventsOn(name: 'tailscale:login', callback: (link: string) => void): () => void
export function EventsOn(name: 'stream:state', callback: (state: StreamState) => void): () => void
export function EventsOn(name: 'stream:log', callback: (entries: LogEntry[] | null) => void): () => void
export function ClipboardSetText(text: string): Promise<boolean>
export function BrowserOpenURL(url: string): void
