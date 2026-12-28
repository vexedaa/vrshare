import * as api from '../../wailsjs/go/gui/App'
import { BrowserOpenURL, EventsOn } from '../../wailsjs/runtime/runtime'

export type AccountAction = 'login' | 'logout' | 'switch'

// Separate the draft from the active link and keep it through page changes.
export class Network {
  destination = $state<api.Config['tunnel']>('')
  port = $state(8080)
  protocol = $state<api.Config['cloudflareProtocol']>('')
  providers = $state.raw<api.Provider[]>([])
  tailscale = $derived(this.providers.find(p => p.name === 'tailscale'))
  cloudflare = $derived(this.providers.find(p => p.name === 'cloudflare'))
  checking = $state(false)
  action = $state<AccountAction | ''>('')
  message = $state('')
  signInURL = $state('')
  private request = 0

  reset(cfg: api.Config) {
    this.destination = cfg.tunnel
    this.port = cfg.port
    this.protocol = cfg.cloudflareProtocol || ''
    this.message = ''
  }

  changed(cfg: api.Config) {
    return cfg && (cfg.tunnel !== this.destination || cfg.port !== this.port ||
      (cfg.cloudflareProtocol || '') !== this.protocol)
  }

  connect() {
    return EventsOn('tailscale:login', url => {
      if (this.action !== 'login') return
      this.signInURL = url
      BrowserOpenURL(url)
    })
  }

  async refresh() {
    const id = ++this.request
    this.checking = true
    try {
      const providers = await api.GetTunnelProviders()
      if (this.request === id) this.providers = providers ?? []
    } catch (error) {
      if (this.request === id) {
        this.providers = []
        this.message = String(error)
      }
    } finally {
      if (this.request === id) this.checking = false
    }
  }

  async account(action: AccountAction, profile = '') {
    if (this.action) return
    this.action = action
    this.message = ''
    try {
      if (action === 'login') await api.AuthorizeTunnel('tailscale')
      else if (action === 'switch') await api.SwitchTailscaleAccount(profile)
      else await api.LogoutTailscale()
      if (action !== 'logout') {
        this.destination = 'tailscale'
        this.message = action === 'login' ? 'Signed in to Tailscale.' : 'Account switched.'
      } else {
        if (this.destination === 'tailscale') this.destination = ''
        this.message = 'Signed out of Tailscale on this PC.'
      }
    } catch (error) { this.message = String(error) }
    finally {
      this.signInURL = ''
      await this.refresh()
      this.action = ''
    }
  }

  async cancelLogin() {
    try { await api.CancelTailscaleLogin() }
    catch (e) { this.message = String(e) }
  }
}
