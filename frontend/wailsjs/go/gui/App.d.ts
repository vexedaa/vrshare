export interface Config {
  lowLatency: boolean
  port: number
  monitor: number
  redactProcesses?: string[]
  resolution: string
  fps: number
  bitrate: number
  encoder: 'auto' | 'nvenc' | 'qsv' | 'amf' | 'cpu'
  audio: boolean
  audioGain: number
  audioDevice: string
  avSyncOffsetMs: number
  tunnel: '' | 'cloudflare' | 'tailscale'
  cloudflareProtocol: '' | 'quic' | 'http2'
}
export interface Settings { firstRunComplete: boolean; closeBehavior: 'tray' | 'quit' }
export interface StreamState {
  status: 'idle' | 'starting' | 'streaming' | 'error'
  error: string
  tunnelError: string
  tunnelApprovalURL: string
  streamURL: string
  uptime: number
  fps: number
  bitrate: number
  droppedFrames: number
  speed: number
  recentDuplicates: number
  segmentAgeMs: number
  audioStarved: boolean
  stalled: boolean
  viewerCount: number
}
export interface SystemInfo {
  monitors: { name: string; index: number; resolution: string; isPrimary: boolean }[] | null
  audioDevices: { id: string; name: string; isDefault: boolean }[] | null
  encoders: { name: string; type: string; label: string; available: boolean }[] | null
}
export interface Preset { name: string; config: Config }
export interface LogEntry { time: string; message: string }
export interface SessionLog { name: string; date: string; size: number }
export interface Profile { id: string; account: string; tailnet: string; selected: boolean }
export interface Provider {
  name: string; label: string; installed: boolean; authorized: boolean; statusText: string
  ready: boolean; account: string; profiles: Profile[] | null
}
export function GetConfig(): Promise<Config>
export function SaveConfig(config: Config): Promise<void>
export function GetSettings(): Promise<Settings>
export function SaveSettings(settings: Settings): Promise<void>
export function GetState(): Promise<StreamState>
export function StartStream(): Promise<void>
export function StopStream(): Promise<void>
export function RestartStream(): Promise<void>
export function SwitchMonitor(index: number): Promise<void>
export function DetectSystem(): Promise<SystemInfo>
export function ListWindowProcesses(): Promise<string[] | null>
export function ListPresets(): Promise<Preset[] | null>
export function SavePreset(name: string, config: Config): Promise<void>
export function LoadPreset(name: string): Promise<Config>
export function DeletePreset(name: string): Promise<void>
export function GetLogEntries(): Promise<LogEntry[] | null>
export function ListSessionLogs(): Promise<SessionLog[] | null>
export function ReadSessionLog(name: string): Promise<string>
export function HasFFmpeg(): Promise<boolean>
export function DownloadFFmpeg(): Promise<string>
export function GetTunnelProviders(): Promise<Provider[] | null>
export function AuthorizeTunnel(provider: string): Promise<void>
export function CancelTailscaleLogin(): Promise<void>
export function SwitchTailscaleAccount(id: string): Promise<void>
export function LogoutTailscale(): Promise<void>
export function CheckShareLink(): Promise<void>
export function DiagnosticReport(name: string): Promise<string>
export function ExportDiagnostics(name: string): Promise<boolean>
export function RetryTunnel(): Promise<void>
export function ShowWindow(): Promise<void>
