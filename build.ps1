param([string[]]$Targets = @('windows/amd64','linux/amd64'))
$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
$previous = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
try {
    $env:CGO_ENABLED = '0'
    $version = '1.0.0'
    $name = 'terraform-provider-casperlab'
    $mirror = 'dist/mirror/registry.terraform.io/casperlab/casperlab'
    New-Item -ItemType Directory -Force $mirror | Out-Null
    go build -o dist/pack.exe ./tools/pack
    if ($LASTEXITCODE) { throw 'Cannot build ZIP utility' }
    $sums = foreach ($target in $Targets) {
        if ($target -notmatch '^(windows|linux|darwin)/(amd64|arm64)$') { throw "Unsupported target $target" }
        $env:GOOS, $env:GOARCH = $target.Split('/')
        $binary = "${name}_v$version"
        if ($env:GOOS -eq 'windows') { $binary += '.exe' }
        $platform = $target.Replace('/','_')
        $zip = "${name}_${version}_$platform.zip"
        go build -trimpath -buildvcs=false -ldflags="-s -w" -o "dist/$platform/$binary" .
        if ($LASTEXITCODE) { throw "Build failed for $target" }
        & ./dist/pack.exe "dist/$platform/$binary" "$mirror/$zip"
        if ($LASTEXITCODE) { throw "Packaging failed for $target" }
        $hash = (Get-FileHash "$mirror/$zip").Hash.ToLowerInvariant()
        "$hash  $zip"
    }
    $sums | Set-Content -Encoding ascii "$mirror/${name}_${version}_SHA256SUMS"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $previous
    Pop-Location
}
