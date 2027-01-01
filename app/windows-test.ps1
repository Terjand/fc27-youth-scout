# Runs the real app on a Windows desktop: install, shortcuts, window size, updates.
# For GitHub Actions only: it installs the app and closes Edge windows.
$ErrorActionPreference = 'Stop'
if (-not $env:GITHUB_ACTIONS) { throw 'Only for GitHub Actions' }
Add-Type -Namespace Win -Name Api -MemberDefinition @'
[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
[DllImport("user32.dll")] public static extern bool MoveWindow(IntPtr h, int x, int y, int w, int t, bool p);
public struct RECT { public int L, T, R, B; }
'@
$work = Join-Path $env:RUNNER_TEMP 'fc27'; $site = "$work\site"; $downloads = "$work\downloads"
$dir = "$env:LOCALAPPDATA\Programs\FC27YouthScout"; $exe = "$dir\FC27 Youth Scout.exe"
$config = "$env:APPDATA\FC27YouthScout"
$desktop = Join-Path ([Environment]::GetFolderPath('Desktop')) 'FC 27 Youth Scout.lnk'
$menu = Join-Path ([Environment]::GetFolderPath('Programs')) 'FC 27 Youth Scout.lnk'
New-Item -ItemType Directory -Force "$site\latest\download", "$site\download\v9.0.0", $downloads | Out-Null

function Build($src, $version, $out) {
  Push-Location $src
  go build -ldflags "-H=windowsgui -X main.version=$version -X main.updateBase=http://127.0.0.1:8123" -o $out .
  if ($LASTEXITCODE) { throw "build $version failed" }
  Pop-Location
}
function Check($name, $ok, $info = '') { if ($ok) { "PASS $name $info" } else { Shot 'failure'; if (Test-Path "$config\update.log") { Get-Content "$config\update.log" }; throw "FAIL $name $info" } }
function Until($test, $seconds = 40) { foreach ($i in 1..($seconds * 2)) { $r = & $test; if ($r) { return $r }; Start-Sleep -Milliseconds 500 }; return $null }
function Version($path) { if (Test-Path $path) { (& $path -version | Out-String).Trim() } }
function Window { Get-Process msedge -ErrorAction Ignore | Where-Object MainWindowTitle -like '*FC 27 Youth Scout*' | Select-Object -First 1 }
function Size($p) { $r = New-Object Win.Api+RECT; [void][Win.Api]::GetWindowRect($p.MainWindowHandle, [ref]$r); "$($r.R - $r.L)x$($r.B - $r.T)" }
function Near($size, $w, $h) { $a = $size -split 'x'; [Math]::Abs($a[0] - $w) -le 24 -and [Math]::Abs($a[1] - $h) -le 24 }
function App { Get-Process | Where-Object { $_.Path -and ($_.Path -like "$work\*" -or $_.Path -like "$dir\*") } }
function CloseAll { Get-Process msedge -ErrorAction Ignore | Stop-Process -Force; App | Stop-Process -Force; Start-Sleep 2 }
function Shot($name) {
  Add-Type -AssemblyName System.Windows.Forms, System.Drawing
  $b = [Windows.Forms.Screen]::PrimaryScreen.Bounds; $i = New-Object Drawing.Bitmap $b.Width, $b.Height
  try { [Drawing.Graphics]::FromImage($i).CopyFromScreen(0, 0, 0, 0, $i.Size); $i.Save("$work\$name.png") } catch { "no screenshot: $_" }
}

Build $PWD v9.0.0 "$site\download\v9.0.0\FC27-Youth-Scout.exe"
Build $PWD v1.5.0 "$downloads\FC27-Youth-Scout.exe"
$sha = (Get-FileHash "$site\download\v9.0.0\FC27-Youth-Scout.exe").Hash
Set-Content "$site\latest\download\version.json" "{`"version`":`"v1.5.0`",`"sha256`":`"$sha`"}"
$web = Start-Process python -ArgumentList '-m', 'http.server', '8123', '--bind', '127.0.0.1', '-d', $site -PassThru -WindowStyle Hidden
try {
  Check 'update server' (Until { try { Invoke-RestMethod http://127.0.0.1:8123/latest/download/version.json } catch {} })
  '--- first start of a downloaded file'
  Start-Process "$downloads\FC27-Youth-Scout.exe"
  $w = Until { Window }
  Check 'window opens' $w
  Check 'installed' ((Version $exe) -eq 'v1.5.0')
  Check 'shortcuts' ((Test-Path $desktop) -and (Test-Path $menu))
  Check 'runs from its own folder' ((App).Path -eq $exe)
  Start-Sleep 4; Shot 'installed'

  '--- window size'
  Add-Type -AssemblyName System.Windows.Forms
  $area = [Windows.Forms.Screen]::PrimaryScreen.WorkingArea # the test screen is small
  Check 'default size' (Near (Size $w) ([Math]::Min(1150, $area.Width)) ([Math]::Min(760, $area.Height))) (Size $w)
  [void][Win.Api]::MoveWindow($w.MainWindowHandle, 20, 20, 940, 640, $true); Start-Sleep 4
  CloseAll; Start-Process $desktop; $w = Until { Window }; Start-Sleep 3
  Check 'size is remembered' (Near (Size $w) 940 640) (Size $w)
  CloseAll
  Start-Process msedge '--no-first-run', '--window-size=700,500', 'about:blank'; Start-Sleep 5
  Start-Process $desktop
  $w = Until { Window }; Start-Sleep 4
  Check 'size is remembered when Edge is already open' (Near (Size $w) 940 640) (Size $w)

  '--- update of the installed app'
  CloseAll
  Set-Content "$site\latest\download\version.json" "{`"version`":`"v9.0.0`",`"sha256`":`"$sha`"}"
  Start-Process $desktop
  Check 'updated' (Until { (Version $exe) -eq 'v9.0.0' })
  Check 'new version is running' (Until { (App).Path -eq $exe })
  Check 'no leftovers' (Until { (Get-ChildItem $dir).Count -eq 2 }) ((Get-ChildItem $dir).Name -join ', ')
  Start-Sleep 4; $w = Window; Check 'window is still open, same size' ($w -and (Near (Size $w) 940 640)); Shot 'updated'

  '--- an old download opens the installed app'
  CloseAll; Start-Process "$downloads\FC27-Youth-Scout.exe"
  Check 'installed one opens' (Until { Window })
  Check 'not downgraded' (((Version $exe) -eq 'v9.0.0') -and (App).Path -eq $exe)

  '--- upgrade from 1.1.0, which had no installer'
  CloseAll; Remove-Item -Recurse $dir, $desktop, $menu
  git worktree add --force "$work\v110" v1.1.0 2>&1 | Out-Null
  New-Item -ItemType Directory "$work\old" | Out-Null
  Build "$work\v110\app" v1.1.0 "$work\old\FC27-Youth-Scout.exe"
  Start-Process "$work\old\FC27-Youth-Scout.exe"
  Check 'old copy becomes installed' (Until { (Version $exe) -eq 'v9.0.0' } 60)
  Check 'shortcuts' (Until { (Test-Path $desktop) -and (Test-Path $menu) })
  Check 'no leftovers' (Until { (Get-ChildItem "$work\old").Count -eq 1 }) ((Get-ChildItem "$work\old").Name -join ', ')
  Start-Sleep 3; Shot 'from110'
  CloseAll; Start-Process $desktop
  Check 'opens from the shortcut' (Until { Window })
  Get-Content "$config\update.log"
} finally { CloseAll; Stop-Process -Id $web.Id -Force }
