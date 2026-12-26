# AT-53. Opens the built download as someone would, checks that the kit answers, that
# opening it twice is harmless and that closing the window stops it. Then checks that
# another person on the same computer cannot read the data, and can run a kit of their
# own without being an administrator.
# It makes a Windows account and a folder in C:\, so run it only on a test machine.
param([Parameter(Mandatory)] [string] $Zip, [string] $Picture)
$ErrorActionPreference = 'Stop'
$place = 'C:\kit-smoke'
if (Test-Path $place) { throw "$place is already there" }
Expand-Archive $Zip "$place\app"
$window = "$place\app\Research Participants.exe"
$command = "$place\app\participants.exe"
$env:PARTICIPANTS_ADDR = '127.0.0.1:18321'
$env:PARTICIPANTS_DATA = $null

function Answers($port) { try { (Invoke-WebRequest "http://127.0.0.1:$port/healthz" -TimeoutSec 2).StatusCode -eq 200 } catch { $false } }
function Wait-Until($what, [scriptblock] $check) {
    foreach ($i in 1..60) { if (& $check) { Write-Host "ok: $what"; return }; Start-Sleep -Milliseconds 500 }
    throw "not true after 30 seconds: $what"
}

# The window
$kit = Start-Process $window -PassThru
Wait-Until 'the kit answers' { Answers 18321 }
Wait-Until 'its window is open' { $kit.Refresh(); $kit.MainWindowTitle -eq 'Research Participants' }
if (-not (Test-Path "$env:LOCALAPPDATA\Research Participants\participants.key")) { throw 'the data is not in the part of the profile that stays on this computer' }
if ($Picture) {
    Start-Sleep 5
    Add-Type -AssemblyName System.Windows.Forms, System.Drawing
    $size = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $image = [System.Drawing.Bitmap]::new($size.Width, $size.Height)
    [System.Drawing.Graphics]::FromImage($image).CopyFromScreen(0, 0, 0, 0, $image.Size)
    $image.Save([IO.Path]::GetFullPath($Picture, $PWD.Path))
}
$again = Start-Process $window -PassThru
if (-not $again.WaitForExit(20000)) { throw 'opening it twice left two copies running' }
if (-not (Answers 18321)) { throw 'opening it twice stopped the first copy' }
Write-Host 'ok: opening it twice leaves one copy'
[void] $kit.CloseMainWindow()
if (-not $kit.WaitForExit(20000)) { throw 'closing the window did not end the program' }
if ($kit.ExitCode -ne 0) { throw "it ended with code $($kit.ExitCode)" }
if (Answers 18321) { throw 'the kit kept running after its window closed' }
Write-Host 'ok: closing the window stops the kit'

# Someone else on the same computer
$secret = ConvertTo-SecureString ([guid]::NewGuid().ToString() + 'Aa1!') -AsPlainText -Force
New-LocalUser kit-other -Password $secret | Out-Null
Add-LocalGroupMember -SID S-1-5-32-545 -Member kit-other -ErrorAction SilentlyContinue
$other = [pscredential]::new("$env:COMPUTERNAME\kit-other", $secret)
New-Item -ItemType Directory "$place\out" | Out-Null
icacls "$place\out" /grant 'kit-other:(OI)(CI)F' | Out-Null
function Start-AsOther($lines) {
    $file = "$place\other-$([guid]::NewGuid()).cmd"
    Set-Content $file (@('@echo off') + $lines)
    Start-Process cmd.exe "/c $file" -Credential $other -LoadUserProfile -UseNewEnvironment -WorkingDirectory $place -PassThru -WindowStyle Hidden
}

$env:PARTICIPANTS_DATA = "$place\data"
$mine = Start-Process $command serve -PassThru -WindowStyle Hidden
Wait-Until 'a kit with its data in C:\ answers' { Answers 18321 }
Set-Content "$place\plain.txt" 'anyone can read this'
$tries = @("type $place\plain.txt > $place\out\plain.txt 2>&1")
foreach ($name in 'participants.key', 'participants.db', 'participants.db-wal') {
    if (-not (Test-Path "$place\data\$name")) { throw "there is no $name to try" }
    $tries += "copy $place\data\$name $place\out\$name"
}
$tries += "echo done > $place\out\done.txt"
[void] (Start-AsOther $tries)
Wait-Until 'someone else has tried to read the files' { Test-Path "$place\out\done.txt" }
if ((Get-Content "$place\out\plain.txt" -Raw) -notmatch 'anyone can read this') { throw 'the other account could not read an ordinary file, so this proves nothing' }
$taken = Get-ChildItem "$place\out" 'participants.*'
if ($taken) { throw "someone else could read $($taken.Name)" }
Write-Host 'ok: someone else cannot read the data or the key'
Stop-Process $mine

[void] (Start-AsOther @('set PARTICIPANTS_ADDR=127.0.0.1:18322', "whoami /groups > $place\out\groups.txt", "$command serve > $place\out\serve.txt 2>&1"))
try { Wait-Until 'someone who is not an administrator can run it' { Answers 18322 } } finally { Get-Content "$place\out\serve.txt" -ErrorAction SilentlyContinue }
if ((Get-Content "$place\out\groups.txt" -Raw) -match 'S-1-5-32-544') { throw 'that account is an administrator, so this proves nothing' }
if ((Get-Content "$place\out\serve.txt" -Raw) -notmatch 'kit-other.*AppData.Local') { throw 'their data is not in their own profile' }

# Stop-Process cannot end another account's program.
Get-Process participants -ErrorAction SilentlyContinue | Where-Object Path -eq $command | ForEach-Object { taskkill /f /pid $_.Id | Out-Null }
Remove-LocalUser kit-other
Write-Host 'all checks passed'
