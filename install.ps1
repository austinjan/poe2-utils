param([switch]$Background)
$ErrorActionPreference = 'Stop'
$name = 'POE2 Item Collector'
$folder = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) "Programs\$name"
$link = Join-Path ([Environment]::GetFolderPath('Programs')) "$name.lnk"
$exe = Join-Path $folder 'POE2ItemCollector.exe'
$source = Join-Path $PSScriptRoot 'dist\POE2ItemCollector.exe'
if (!(Test-Path -LiteralPath $source)) { throw 'Run build.ps1 first.' }
if (Get-Process -Name POE2ItemCollector -ErrorAction SilentlyContinue) {
    throw 'Exit POE2 Item Collector from the tray before installing.'
}
$shell = New-Object -ComObject WScript.Shell
$shortcut = $shell.CreateShortcut($link)
if ((Test-Path -LiteralPath $link) -and $shortcut.TargetPath -ne $exe) {
    throw "Existing shortcut targets another program at $link"
}
New-Item -ItemType Directory -Force -Path $folder | Out-Null
Copy-Item -LiteralPath $source -Destination $exe
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'README.md') -Destination $folder
if ((Get-FileHash -LiteralPath $exe).Hash -ne (Get-FileHash -LiteralPath $source).Hash) {
    throw 'Installed executable did not match the build.'
}
$shortcut.TargetPath = $exe
$shortcut.Arguments = '--open'
$shortcut.WorkingDirectory = $folder
$shortcut.IconLocation = "$exe,0"
$shortcut.Description = 'POE2 Item Collector | Ctrl+C in POE2 | Codex'
$shortcut.Save()
$startOptions = @{ FilePath=$exe; WorkingDirectory=$folder; WindowStyle='Hidden'; PassThru=$true }
if (!$Background) { $startOptions.ArgumentList = '--open' }
$collector = Start-Process @startOptions
Start-Sleep -Milliseconds 1200
if ($collector.HasExited) { throw "Collector exited with code $($collector.ExitCode)" }
[PSCustomObject]@{Executable=$exe; Shortcut=$link; ProcessId=$collector.Id; Title=$collector.MainWindowTitle}
