$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    New-Item -ItemType Directory -Path dist -Force | Out-Null
    $rc = Get-ChildItem -Path "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\rc.exe" |
        Sort-Object FullName -Descending | Select-Object -First 1
    if (!$rc) { throw 'Windows SDK x64 rc.exe is required for the icon and manifest.' }
    & $rc.FullName /nologo /fo dist\app.res assets\app.rc
    if ($LASTEXITCODE) { throw 'rc failed' }
    & "$env:SystemRoot\Microsoft.NET\Framework64\v4.0.30319\cvtres.exe" /nologo /machine:x64 /out:app_windows_amd64.syso dist\app.res
    if ($LASTEXITCODE) { throw 'cvtres failed' }
    # Go's PE linker skips debug symbols but rejects cvtres's absolute
    # compiler-version marker. Classify only this unused marker as debug.
    $obj = Join-Path $PSScriptRoot 'app_windows_amd64.syso'
    $coff = [IO.File]::ReadAllBytes($obj)
    $first = [BitConverter]::ToUInt32($coff, 8)
    if ([Text.Encoding]::ASCII.GetString($coff, $first, 8) -ceq '@comp.id' -and
        [BitConverter]::ToInt16($coff, ($first + 12)) -eq -1) {
        $coff[$first + 12] = 0xfe
        [IO.File]::WriteAllBytes($obj, $coff)
    }
    go vet ./...
    if ($LASTEXITCODE) { throw 'go vet failed' }
    go test -count=1 ./...
    if ($LASTEXITCODE) { throw 'go test failed' }
    go build -trimpath -ldflags="-H=windowsgui -s -w" -o dist\POE2ItemCollector.exe .
    if ($LASTEXITCODE) { throw 'go build failed' }
} finally { Pop-Location }
