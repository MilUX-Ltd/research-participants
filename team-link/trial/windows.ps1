# The two-computer trial on Windows. The lead is this computer, with its real
# firewall on. The colleague is a Windows container, which has its own name,
# network address and disk. Give it the folder that holds kit.exe,
# team-link.exe and trial.exe.
param([string]$Bin)
$ErrorActionPreference = 'Stop'
$image = 'mcr.microsoft.com/windows/servercore:ltsc2022'
$script:failed = $false

Set-NetFirewallProfile -All -Enabled True -DefaultInboundAction Block -NotifyOnListen False
Get-NetFirewallProfile | Format-Table Name, Enabled, DefaultInboundAction | Out-String | Write-Host
# The virtual network can take a little while to appear.
docker run --rm $image cmd /c ver
$ip = ''
foreach ($n in 1..60) {
  $ip = (Get-NetIPAddress -InterfaceAlias 'vEthernet (nat)' -AddressFamily IPv4 -ErrorAction SilentlyContinue).IPAddress
  if ($ip) { break }; Start-Sleep 1
}
if (-not $ip) { ipconfig /all; throw 'there is no virtual network' }
try { Set-NetConnectionProfile -InterfaceAlias 'vEthernet (nat)' -NetworkCategory Private } catch { Write-Host "network category: $_" }
Get-NetConnectionProfile | Format-Table InterfaceAlias, NetworkCategory | Out-String | Write-Host

function Trial([string]$Name, [string]$Route, [hashtable]$More = @{}, [string]$Rule = '') {
  Write-Host "`n=== $Name"
  $h = "C:\handoff-$(Get-Random)"; New-Item -ItemType Directory $h | Out-Null
  $all = @{ ROUTE = $Route; OFFICE_PORT = '8322' } + $More
  $share = ''; $before = ''
  if ($Route -eq 'drive') { $share = 'S:\'; $before = "net use S: \\$ip\research /user:research Trial-pass-1 >nul && " }
  $c = @('run', '--rm', '--name', 'colleague', '--hostname', 'colleague-pc', '-v', "${Bin}:C:\bin", '-v', "${h}:C:\handoff",
    '-e', 'TRIAL=colleague', '-e', 'HANDOFF=C:\handoff', '-e', 'TEAMLINK=C:\bin\team-link.exe', '-e', "SHARE=$share")
  foreach ($k in $all.Keys) { $c += @('-e', "$k=$($all[$k])") }
  $c += @($image, 'cmd', '/c', "$before C:\bin\trial.exe -test.v -test.run TestTrial")
  $job = Start-Job { docker @using:c 2>&1; "exit $LASTEXITCODE" }
  foreach ($k in $all.Keys) { Set-Item "env:$k" $all[$k] }
  $env:TRIAL = 'lead'; $env:HANDOFF = $h; $env:KIT = "$Bin\kit.exe"; $env:TEAMLINK = "$Bin\team-link.exe"; $env:SHARE = if ($share) { '\\localhost\research' } else { '' }
  if ($More.ASK_IT) {
    $it = Start-Job {
      while (-not (Test-Path "$using:h\rule")) { Start-Sleep -Milliseconds 200 }
      $r = Get-Content "$using:h\rule" -Raw
      "IT was asked for: $r"
      Invoke-Expression $r | Select-Object DisplayName, Enabled, Profile, Direction, Action | Format-List | Out-String
      # Windows gives this virtual network no category, so the rule's
      # "Domain, Private" cannot match it. The rest of the rule is as asked for.
      Set-NetFirewallRule -DisplayName 'Team Link' -Profile Any
      Set-Content "$using:h\rule added" ''
    }
  }
  if ($More.OUTAGE) {
    $cut = Start-Job {
      while (-not (Test-Path "$using:h\cut the drive")) { Start-Sleep -Milliseconds 200 }
      Stop-Service LanmanServer -Force; Start-Sleep 5; Start-Service LanmanServer
      Set-Content "$using:h\drive is back" ''
      'the file server was stopped for 5 seconds'
    }
  }
  & "$Bin\trial.exe" '-test.v' '-test.run' TestTrial | Out-Host
  if ($LASTEXITCODE) { $script:failed = $true }
  if ($More.ASK_IT) { Receive-Job $it -Wait | Out-Host }
  if ($More.OUTAGE) { Receive-Job $cut -Wait | Out-Host }
  $out = Receive-Job $job -Wait; $out | Out-Host
  if ($out[-1] -ne 'exit 0') { $script:failed = $true }
  foreach ($k in $all.Keys) { Remove-Item "env:$k" }
}

Trial 'Office network, no firewall rule' 'office' @{ BLOCKED = '1' }
Trial 'Office network, after IT adds the rule from the page' 'office' @{ ASK_IT = '1' }
Remove-NetFirewallRule -DisplayName 'Team Link'

# The drive route, with nobody allowed to reach the lead's Team Link.
$pw = ConvertTo-SecureString 'Trial-pass-1' -AsPlainText -Force
New-LocalUser research -Password $pw | Out-Null
New-Item -ItemType Directory C:\research | Out-Null
icacls C:\research /grant 'Everyone:(OI)(CI)M' | Out-Null
New-SmbShare -Name research -Path C:\research -ChangeAccess Everyone | Out-Null
New-NetFirewallRule -DisplayName 'Trial file server' -Direction Inbound -Protocol TCP -LocalPort 445 -Action Allow | Out-Null
Trial 'Network drive, with no firewall rule for Team Link, and the drive going away' 'drive' @{ OUTAGE = '1' }

if ($script:failed) { exit 1 }
