// @ts-check
// Wails bindings for gui.App - auto-generated during wails build

export function StartStream() {
  return window['go']['gui']['App']['StartStream']();
}

export function StopStream() {
  return window['go']['gui']['App']['StopStream']();
}

export function RestartStream() {
  return window['go']['gui']['App']['RestartStream']();
}

export function SwitchMonitor(index) {
  return window['go']['gui']['App']['SwitchMonitor'](index);
}

export function GetState() {
  return window['go']['gui']['App']['GetState']();
}

export function GetConfig() {
  return window['go']['gui']['App']['GetConfig']();
}

export function SaveConfig(cfg) {
  return window['go']['gui']['App']['SaveConfig'](cfg);
}

export function ListPresets() {
  return window['go']['gui']['App']['ListPresets']();
}

export function SavePreset(name, cfg) {
  return window['go']['gui']['App']['SavePreset'](name, cfg);
}

export function LoadPreset(name) {
  return window['go']['gui']['App']['LoadPreset'](name);
}

export function DeletePreset(name) {
  return window['go']['gui']['App']['DeletePreset'](name);
}

export function DetectSystem() {
  return window['go']['gui']['App']['DetectSystem']();
}

export function ListWindowProcesses() {
  return window.go.gui.App.ListWindowProcesses();
}

export function GetSettings() {
  return window['go']['gui']['App']['GetSettings']();
}

export function SaveSettings(s) {
  return window['go']['gui']['App']['SaveSettings'](s);
}

export function GetLogEntries() {
  return window['go']['gui']['App']['GetLogEntries']();
}

export function ShowWindow() {
  return window['go']['gui']['App']['ShowWindow']();
}

export function DownloadFFmpeg() {
  return window['go']['gui']['App']['DownloadFFmpeg']();
}

export function HasFFmpeg() {
  return window['go']['gui']['App']['HasFFmpeg']();
}

export function GetTunnelProviders() {
  return window['go']['gui']['App']['GetTunnelProviders']();
}

export function AuthorizeTunnel(provider) {
  return window['go']['gui']['App']['AuthorizeTunnel'](provider);
}

export function CancelTailscaleLogin() {
  return window.go.gui.App.CancelTailscaleLogin();
}

export function SwitchTailscaleAccount(id) {
  return window.go.gui.App.SwitchTailscaleAccount(id);
}

export function LogoutTailscale() {
  return window.go.gui.App.LogoutTailscale();
}

export function CheckShareLink() {
  return window.go.gui.App.CheckShareLink();
}

export function DiagnosticReport(name) {
  return window.go.gui.App.DiagnosticReport(name);
}

export function ExportDiagnostics(name) {
  return window.go.gui.App.ExportDiagnostics(name);
}

export function RetryTunnel() {
  return window['go']['gui']['App']['RetryTunnel']();
}

export function ListSessionLogs() {
  return window['go']['gui']['App']['ListSessionLogs']();
}

export function ReadSessionLog(name) {
  return window['go']['gui']['App']['ReadSessionLog'](name);
}
