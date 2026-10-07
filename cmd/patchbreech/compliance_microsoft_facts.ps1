# The facts the compliance checks for Windows are decided from. It only
# reads. Each fact is one section: a line "@@pbc@@ <name> <status>", then
# what was found, most of it as name=value lines. Status 0 means the
# question was answered and 1 that asking failed, in which case the section
# holds the kind of error and what it said. What a section means is decided
# in compliance_microsoft_checks.go, never here. It runs under Windows
# PowerShell 5.1, which every supported Windows carries.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$mark = '@@pbc@@'

function s([string]$name, [scriptblock]$body) {
    try {
        $out = (& $body | ForEach-Object { "$_" }) -join "`n"
        "$mark $name 0"
        $out
    } catch {
        "$mark $name 1"
        ("{0}: {1}" -f $_.Exception.GetType().Name, $_.Exception.Message) -replace '\s+', ' '
    }
}

# The named properties of one object, a line each.
function kv($object, [string[]]$names) {
    if ($null -eq $object) { throw 'nothing was returned' }
    foreach ($n in $names) { '{0}={1}' -f $n, (@($object.$n) -join ',') }
}

# The named values of one registry key. A key or a value that is not there
# is said to be absent, which is an answer and not a failure.
function reg([string]$key, [string[]]$names) {
    $k = Get-Item -LiteralPath $key -ErrorAction SilentlyContinue
    if ($null -eq $k) {
        if (Test-Path -LiteralPath $key) { throw "the registry key $key could not be opened" }
        'key=absent'; return
    }
    'key=present'
    foreach ($n in $names) {
        $v = $k.GetValue($n, $null)
        if ($null -eq $v) { "$n=absent" } else { '{0}={1}' -f $n, (@($v) -join ',') }
    }
}

function service([string]$name) {
    $svc = Get-CimInstance -ClassName Win32_Service -Filter "Name='$name'"
    if ($null -eq $svc) { 'present=False'; return }
    'present=True'; kv $svc 'StartMode', 'State'
}

s uname { 'Windows' }
s token {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    'system={0}' -f $id.IsSystem
    'elevated={0}' -f ([Security.Principal.WindowsPrincipal]$id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}
s os {
    kv (Get-CimInstance -ClassName Win32_OperatingSystem) 'Caption', 'Version', 'ProductType'
    kv (Get-CimInstance -ClassName Win32_ComputerSystem) 'PartOfDomain', 'DomainRole'
}

# The firewall as it is in effect, with group policy applied.
s fw.profiles {
    Get-NetFirewallProfile -PolicyStore ActiveStore | ForEach-Object { '{0} Enabled={1} Inbound={2}' -f $_.Name, $_.Enabled, $_.DefaultInboundAction }
}

# Microsoft Defender, and which antivirus products Windows knows of.
s av.status {
    kv (Get-MpComputerStatus) 'AMServiceEnabled', 'AntivirusEnabled', 'RealTimeProtectionEnabled', 'IsTamperProtected', 'AntivirusSignatureAge', 'AMRunningMode'
}
s av.products {
    Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct | ForEach-Object { $_.displayName }
}

s bitlocker {
    kv (Get-BitLockerVolume -MountPoint $env:SystemDrive) 'MountPoint', 'VolumeStatus', 'ProtectionStatus', 'EncryptionPercentage'
}
s secureboot { 'enabled={0}' -f (Confirm-SecureBootUEFI) }

s wu.policy { reg 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU' 'NoAutoUpdate', 'AUOptions' }
s wu.service { service 'wuauserv' }
# Whether updates are paused, by policy or by someone in Settings, as
# Windows itself records it: 0 is not paused, 1 paused, 2 resumed by itself.
s wu.paused { reg 'HKLM:\SOFTWARE\Microsoft\WindowsUpdate\UpdatePolicy\Settings' 'PausedQualityStatus', 'PausedFeatureStatus' }

# Local accounts: the last part of each one's identifier, its name, and
# three yes-or-no settings. No password or hash is read.
s accounts {
    Get-CimInstance -ClassName Win32_UserAccount -Filter 'LocalAccount=True' | ForEach-Object {
        '{0}|{1}|disabled={2}|required={3}|expires={4}' -f ($_.SID -replace '^.*-', ''), $_.Name, $_.Disabled, $_.PasswordRequired, $_.PasswordExpires
    }
}

# Password and lockout policy, exported by the system's own tool to a file
# of ours that is removed again. Only the lines the checks use are kept.
s secedit {
    $file = [IO.Path]::GetTempFileName()
    try {
        $said = & secedit.exe /export /cfg $file /areas SECURITYPOLICY /quiet 2>&1
        if ($LASTEXITCODE -ne 0) { throw "secedit ended with status $LASTEXITCODE. $said" }
        Get-Content -LiteralPath $file | Where-Object {
            $_ -match '^\s*(MinimumPasswordAge|MaximumPasswordAge|MinimumPasswordLength|PasswordComplexity|PasswordHistorySize|LockoutBadCount|ResetLockoutCount|LockoutDuration|ClearTextPassword)\s*='
        } | ForEach-Object { $_ -replace '\s', '' }
    } finally {
        Remove-Item -LiteralPath $file -Force -ErrorAction SilentlyContinue
    }
}

s rdp {
    $ns = 'root/cimv2/TerminalServices'
    kv (Get-CimInstance -Namespace $ns -ClassName Win32_TerminalServiceSetting) 'AllowTSConnections'
    kv (Get-CimInstance -Namespace $ns -ClassName Win32_TSGeneralSetting -Filter "TerminalName='RDP-Tcp'") 'UserAuthenticationRequired', 'SecurityLayer', 'MinEncryptionLevel'
}

s smb.server { kv (Get-SmbServerConfiguration) 'EnableSMB1Protocol', 'EnableSMB2Protocol', 'RequireSecuritySignature' }
s smb.client { kv (Get-SmbClientConfiguration) 'RequireSecuritySignature', 'EnableInsecureGuestLogons' }
s smb1.client { reg 'HKLM:\SYSTEM\CurrentControlSet\Services\mrxsmb10' 'Start' }

s policies.system {
    reg 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System' 'EnableLUA', 'ConsentPromptBehaviorAdmin', 'PromptOnSecureDesktop', 'InactivityTimeoutSecs', 'LocalAccountTokenFilterPolicy'
}
s ps.scriptblock { reg 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\PowerShell\ScriptBlockLogging' 'EnableScriptBlockLogging' }

# PowerShell 7 is a program of its own with a policy of its own. It is
# looked for where its installer records it, on the path, and among the
# packaged applications; each folder found is a line.
$script:pwsh = @()
s ps7.installed {
    $found = @()
    Get-ChildItem -Path 'HKLM:\SOFTWARE\Microsoft\PowerShellCore\InstalledVersions' -ErrorAction SilentlyContinue |
        ForEach-Object { $found += $_.GetValue('InstallLocation') }
    Get-Command -Name pwsh.exe -All -CommandType Application -ErrorAction SilentlyContinue |
        ForEach-Object { $found += (Split-Path -Parent $_.Source) }
    $found = @($found | Where-Object { $_ -and (Test-Path -LiteralPath (Join-Path $_ 'pwsh.exe')) })
    # A packaged one sits in a folder that not every account may look into.
    Get-AppxPackage -AllUsers -Name 'Microsoft.PowerShell*' | ForEach-Object { $found += $_.InstallLocation }
    $script:pwsh = @($found | Where-Object { $_ } | ForEach-Object { "$_".TrimEnd('\').ToLower() } | Sort-Object -Unique)
    $script:pwsh
}
s ps7.policy {
    reg 'HKLM:\SOFTWARE\Policies\Microsoft\PowerShellCore\ScriptBlockLogging' 'EnableScriptBlockLogging', 'UseWindowsPowerShellPolicySetting'
}
# What each installation's own configuration file says, where policy is silent.
s ps7.config {
    foreach ($dir in $script:pwsh) {
        $file = Join-Path $dir 'powershell.config.json'
        if (-not (Test-Path -LiteralPath $file)) { "$dir|absent"; continue }
        $value = (Get-Content -LiteralPath $file -Raw | ConvertFrom-Json).PowerShellPolicies.ScriptBlockLogging.EnableScriptBlockLogging
        '{0}|{1}' -f $dir, $(if ($null -eq $value) { 'unset' } else { "$value" })
    }
}

# The audit policy in effect, as comma-separated lines that carry each
# subcategory's identifier.
s audit {
    $said = & auditpol.exe /get /category:* /r 2>&1
    if ($LASTEXITCODE -ne 0) { throw "auditpol ended with status $LASTEXITCODE. $said" }
    $said | Where-Object { "$_".Trim() -ne '' }
}

s lsa {
    reg 'HKLM:\SYSTEM\CurrentControlSet\Control\Lsa' 'RunAsPPL', 'RunAsPPLBoot', 'NoLMHash', 'LmCompatibilityLevel', 'RestrictAnonymousSAM', 'RestrictAnonymous', 'LimitBlankPasswordUse'
}
s deviceguard {
    kv (Get-CimInstance -Namespace root/Microsoft/Windows/DeviceGuard -ClassName Win32_DeviceGuard) 'VirtualizationBasedSecurityStatus', 'AvailableSecurityProperties', 'SecurityServicesConfigured', 'SecurityServicesRunning'
}

s winrm.service { service 'WinRM' }
if ((Get-Service -Name WinRM -ErrorAction SilentlyContinue).Status -eq 'Running') {
    s winrm.config {
        'AllowUnencrypted={0}' -f (Get-Item -LiteralPath WSMan:\localhost\Service\AllowUnencrypted).Value
        'Basic={0}' -f (Get-Item -LiteralPath WSMan:\localhost\Service\Auth\Basic).Value
    }
}
s remoteregistry { service 'RemoteRegistry' }

# Automatic sign-in. Whether a password is stored for it is read; the
# password is not.
s winlogon {
    $key = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon'
    reg $key 'AutoAdminLogon'
    'DefaultPassword={0}' -f $(if ($null -eq (Get-Item -LiteralPath $key).GetValue('DefaultPassword', $null)) { 'absent' } else { 'present' })
}
"$mark end 0"
