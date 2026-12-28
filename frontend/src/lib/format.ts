import type { Config } from '../../wailsjs/go/gui/App'

export const encoders = { auto: 'Auto', nvenc: 'NVENC', qsv: 'Quick Sync', amf: 'AMD AMF', cpu: 'CPU' }
export const destinations = { '': 'Local network', cloudflare: 'Cloudflare', tailscale: 'Tailscale' }
export const signed = (value: number) => (value > 0 ? '+' : '') + value
export const dimensions = (resolution: string) => resolution.replace('x', ' × ')
export const video = (cfg: Config) =>
  (cfg.resolution ? cfg.resolution.split('x')[1] + 'p' : 'Native') + ' · ' + cfg.fps + ' fps'

export function elapsed(ns: number) {
  const seconds = Math.floor(ns / 1e9)
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(n => String(n).padStart(2, '0')).join(':')
}
