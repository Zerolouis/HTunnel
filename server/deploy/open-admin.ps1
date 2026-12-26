param(
    [Parameter(Mandatory)][ValidatePattern('^[a-zA-Z0-9_][\w.-]*@[a-zA-Z0-9][\w.-]*$')][string]$SshTarget,
    [ValidateRange(1,65535)][int]$LocalPort = 18765,
    [ValidateRange(1,65535)][int]$AdminPort = 18765,
    [switch]$NoBrowser
)
$ErrorActionPreference = 'Stop'
$url = "http://127.0.0.1:$LocalPort/"
$forward = "127.0.0.1:$LocalPort`:127.0.0.1:$AdminPort"
$options = @('-NT', '-oBatchMode=yes', '-oStrictHostKeyChecking=yes', '-oExitOnForwardFailure=yes',
    '-oConnectTimeout=6', '-oServerAliveInterval=30', '-oServerAliveCountMax=3', '-L', $forward, $SshTarget)
function Get-AdminForward {
    $listener = Get-NetTCPConnection -State Listen -LocalPort $LocalPort -LocalAddress '127.0.0.1' -ErrorAction SilentlyContinue
    if (!$listener) { return }
    $process = Get-CimInstance Win32_Process -Filter "ProcessId=$($listener.OwningProcess)"
    if ($process.Name -ne 'ssh.exe' -or !$process.CommandLine.EndsWith(($options -join ' '))) {
        throw "Local port $LocalPort is already in use by another application."
    }
    return $listener.OwningProcess
}
$owner = Get-AdminForward
if (!$owner) {
    $ssh = Start-Process -FilePath (Get-Command ssh.exe).Source -ArgumentList $options -WindowStyle Hidden -PassThru
    for ($i = 0; $i -lt 24; $i++) {
        Start-Sleep -Milliseconds 300
        if ($ssh.HasExited) { throw 'SSH forwarding failed. Check the host key, SSH key and network.' }
        $owner = Get-AdminForward
        if ($owner -eq $ssh.Id) { break }
    }
    if ($owner -ne $ssh.Id) { throw 'SSH forward did not start.' }
}
$reply = Invoke-WebRequest -UseBasicParsing -Uri $url -TimeoutSec 6 -MaximumRedirection 0
if ($reply.StatusCode -ne 200 -or $reply.Content -notmatch '<title>HTunnel') { throw 'Unexpected HTTP response.' }
Write-Output "HTunnel admin available at $url (ssh PID $owner)"
if (!$NoBrowser) { Start-Process $url }
