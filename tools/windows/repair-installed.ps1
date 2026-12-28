# Makes an installed patchbreech agent removable again.
#
# The Windows installers of 26.12.9 to 26.12.13, 26.12.15, 26.12.17, 26.12.18,
# 26.12.20 to 26.12.23, 26.12.28, 26.12.29 and 26.12.31 were built with one of
# their steps in the wrong place. They install and work, and Windows stops with
# error 2731 when one is to be removed or replaced by a newer one. Windows keeps
# a copy of every installer it used; this puts the step where it belongs in that
# copy. It changes nothing else, and nothing at all where the step is right.
#
# Run it once as an administrator, then remove the agent or install the newer
# version as usual:
#
#   powershell -ExecutionPolicy Bypass -File repair-installed.ps1
$ErrorActionPreference = 'Stop'
$me = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { 'Run this as an administrator.'; exit 1 }
$installer = New-Object -ComObject WindowsInstaller.Installer
function call($on, $name, $how, $with) { $on.GetType().InvokeMember($name, $how, $null, $on, $with) }
$found = 0
foreach ($code in @(call $installer 'Products' 'GetProperty' $null)) {
    $name = try { call $installer 'ProductInfo' 'GetProperty' @($code, 'InstalledProductName') } catch { '' }
    if ($name -notin 'patchbreech agent', 'patchbreech Personal') { continue }
    $found++
    $version = call $installer 'ProductInfo' 'GetProperty' @($code, 'VersionString')
    $copy = call $installer 'ProductInfo' 'GetProperty' @($code, 'LocalPackage')
    $data = call $installer 'OpenDatabase' 'InvokeMethod' @($copy, 1)
    $changed = 0
    foreach ($step in 'Removed', 'Remove', 'TakeOff') {
        $view = call $data 'OpenView' 'InvokeMethod' @("SELECT ``Sequence`` FROM ``InstallExecuteSequence`` WHERE ``Action``='$step'")
        [void](call $view 'Execute' 'InvokeMethod' $null)
        $row = call $view 'Fetch' 'InvokeMethod' $null
        $at = if ($row) { call $row 'IntegerData' 'GetProperty' @(1) }
        [void](call $view 'Close' 'InvokeMethod' $null)
        if ($null -eq $at -or $at -ge 1500) { continue }
        $view = call $data 'OpenView' 'InvokeMethod' @("UPDATE ``InstallExecuteSequence`` SET ``Sequence``=2100 WHERE ``Action``='$step'")
        [void](call $view 'Execute' 'InvokeMethod' $null)
        [void](call $view 'Close' 'InvokeMethod' $null)
        $changed++
    }
    if ($changed) { [void](call $data 'Commit' 'InvokeMethod' $null); "$name ${version}: mended, it can be removed or replaced now" }
    else { "$name ${version}: nothing to mend" }
    # Until these are gone the file counts as open, and Windows Installer waits.
    $row = $view = $data = $null
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
}
if (-not $found) { 'patchbreech was not installed by an installer on this computer.' }
