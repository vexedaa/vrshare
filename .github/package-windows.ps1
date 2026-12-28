# Run with PowerShell 7 from the repository root after npm ci --prefix frontend.
param([Parameter(Mandatory)][string]$Tag)
$ErrorActionPreference = 'Stop'

if ($Tag -cnotmatch '^v(?<core>\d+\.\d+\.\d+)(?:-[0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*)?$') {
    throw "Expected a tag such as v1.2.3 or v1.2.3-rc1"
}
$version = $Tag.Substring(1)
$numeric = "$($Matches.core).0"
if (([version]$numeric).ToString() -ne $numeric -or
    ($numeric.Split('.') | Where-Object { [int]$_ -gt 65535 })) {
    throw "Invalid Windows version $numeric"
}

# Build the embedded HUD from the same tag as the Windows resources.
$previousVersion = $env:VITE_VRSHARE_VERSION
try {
    $env:VITE_VRSHARE_VERSION = $Tag
    npm --prefix frontend run build
    if ($LASTEXITCODE) { throw 'Frontend build failed' }
} finally {
    $env:VITE_VRSHARE_VERSION = $previousVersion
}

# Set both the executable's fixed version and the strings shown by Explorer.
$resource = Get-Content -LiteralPath winres/winres.json -Raw | ConvertFrom-Json -AsHashtable
$resource.RT_MANIFEST['#1']['0409'].identity.version = $numeric
$info = $resource.RT_VERSION['#1']['0000']
$info.fixed.file_version = $numeric
$info.fixed.product_version = $numeric
$info.info['0409'].FileVersion = $version
$info.info['0409'].ProductVersion = $version

$inputFile = "winres/release-$([guid]::NewGuid()).json"
$objectFile = 'cmd/vrshare/rsrc_windows_amd64.syso'
$original = [IO.File]::ReadAllBytes((Resolve-Path $objectFile).Path)
try {
    $resource | ConvertTo-Json -Depth 12 | Set-Content -LiteralPath $inputFile -Encoding utf8NoBOM
    go-winres make --in $inputFile --arch amd64 --out cmd/vrshare/rsrc
    if ($LASTEXITCODE) { throw 'Resource generation failed' }
    $env:CGO_ENABLED = '0'
    go build -tags desktop,production -ldflags "-s -w -H=windowsgui" -o vrshare.exe ./cmd/vrshare/
    if ($LASTEXITCODE) { throw 'Windows build failed' }
} finally {
    [IO.File]::WriteAllBytes((Resolve-Path $objectFile).Path, $original)
    Remove-Item -LiteralPath $inputFile -ErrorAction SilentlyContinue
}

iscc /Q "/DAppVer=$version" installer.iss
if ($LASTEXITCODE) { throw 'Installer build failed' }

foreach ($binary in 'vrshare.exe', 'VRShare-Setup.exe') {
    # Inno Setup pads the version strings with spaces.
    $metadata = (Get-Item -LiteralPath $binary).VersionInfo
    if ($metadata.FileVersionRaw.ToString() -ne $numeric -or
        $metadata.ProductVersionRaw.ToString() -ne $numeric -or
        $metadata.ProductVersion.Trim() -ne $version -or $metadata.FileVersion.Trim() -ne $version) {
        throw "Unexpected Windows version for $binary ($($metadata.FileVersion), $($metadata.ProductVersion))"
    }
    Write-Host "$binary verified at $version"
}
# The development FFmpeg binary was built with --enable-nonfree.
# Use VRShare's first-run download on machines without an existing encoder.
Compress-Archive -LiteralPath vrshare.exe, README.md, LICENSE -DestinationPath vrshare-windows-x64.zip -Force
