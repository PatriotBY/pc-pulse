# Runs the finished program and compares its readings with what Windows says.
param([string]$File = 'dist/PC-Pulse.exe')
$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path $File).Path
"$File  SHA256 $((Get-FileHash $exe).Hash)"
$script:bad = 0
function Check($name, $ok, $info) {
  if ($ok) { "PASS  $name  $info" } else { "FAIL  $name  $info"; $script:bad++ }
}

# One reading while two processors are kept busy and a file is being written.
$jobs = 1..2 | ForEach-Object { Start-Job { $t = [DateTime]::Now.AddSeconds(25); while ([DateTime]::Now -lt $t) { } } }
$jobs += Start-Job { $f = Join-Path $env:TEMP 'pcp.bin'; $b = [byte[]]::new(32MB); $t = [DateTime]::Now.AddSeconds(25)
  while ([DateTime]::Now -lt $t) { $s = [IO.FileStream]::new($f, 'Create', 'Write', 'None', 4096, 'WriteThrough'); $s.Write($b, 0, $b.Length); $s.Close() }; Remove-Item $f }
Start-Sleep 6
Start-Process $exe '-dump' -RedirectStandardOutput dump.json -Wait
$raw = Get-Content dump.json -Raw
$raw
$s = ($raw | ConvertFrom-Json)[1]
$cs = Get-CimInstance Win32_ComputerSystem
$os = Get-CimInstance Win32_OperatingSystem
$cpu = @(Get-CimInstance Win32_Processor)
$disk = @(Get-CimInstance Win32_DiskDrive)
$jobs | Wait-Job | Remove-Job

Check 'logical processors' ($s.cpu.logical -eq $cs.NumberOfLogicalProcessors -and $s.cpu.per.Count -eq $s.cpu.logical) "$($s.cpu.per.Count)"
Check 'cores' ($s.cpu.cores -eq ($cpu | Measure-Object NumberOfCores -Sum).Sum) $s.cpu.cores
Check 'load is seen' ($s.cpu.util -gt 25 -and $s.cpu.util -le 100) $s.cpu.util
Check 'speed' ($s.cpu.mhz -gt 500 -and $s.cpu.mhz -lt 8000) $s.cpu.mhz
Check 'memory total' ([math]::Abs($s.mem.total / 1KB - $os.TotalVisibleMemorySize) -lt 1024) $s.mem.total
Check 'memory available' ([math]::Abs($s.mem.avail / 1KB - $os.FreePhysicalMemory) -lt 0.1 * $os.TotalVisibleMemorySize) $s.mem.avail
Check 'cached memory' ($s.mem.standby -gt 1MB -and $s.mem.standby -le $s.mem.avail) $s.mem.standby
Check 'processes' ([math]::Abs($s.cpu.procs - $os.NumberOfProcesses) -lt 30) "$($s.cpu.procs) / $($os.NumberOfProcesses)"
Check 'uptime' ([math]::Abs($s.uptime - ((Get-Date) - $os.LastBootUpTime).TotalSeconds) -lt 120) $s.uptime
Check 'disks' (@($s.disks).Count -eq $disk.Count) "$(@($s.disks).Count) / $($disk.Count)"
Check 'disk size and model' ($s.disks[0].size -gt 1GB -and $s.disks[0].model) $s.disks[0].model
Check 'disk writes are seen' ((@($s.disks) | Measure-Object write -Sum).Sum -gt 1MB) (@($s.disks) | Measure-Object write -Sum).Sum
Check 'network' (@($s.nets).Count -ge 1 -and $s.nets[0].ipv4) $s.nets[0].desc
Check 'no software adapter' (-not (@($s.gpus).name -match 'Basic Render')) ''

# The program as a user starts it, with its tray icon, read over the network address.
$cfg = Join-Path $env:TEMP 'pcp-config.json'
Remove-Item $cfg -ErrorAction Ignore
$p = Start-Process $exe "-autostart -config `"$cfg`"" -PassThru
Start-Sleep 5
Check 'keeps running' (-not $p.HasExited) ''
$c = Get-Content $cfg | ConvertFrom-Json
$ip = $s.nets[0].ipv4
$page = curl.exe -s -o NUL -w '%{http_code}' "http://${ip}:$($c.port)/k/$($c.key)/"
Check 'page over the network address' ($page -eq '200') $page
$wrong = curl.exe -s -o NUL -w '%{http_code}' "http://${ip}:$($c.port)/k/WRONG/events"
Check 'wrong key refused' ($wrong -eq '404') $wrong
$pair = curl.exe -s "http://127.0.0.1:$($c.port)/pair" | Out-String
Check 'QR page has the address' ($pair.Contains("http://${ip}:")) $ip
$before = $p.TotalProcessorTime.TotalSeconds
$ev = curl.exe -s -m 20 "http://${ip}:$($c.port)/k/$($c.key)/events" | Out-String
$p.Refresh()
$used = $p.TotalProcessorTime.TotalSeconds - $before
$ticks = ([regex]::Matches($ev, 'event: tick')).Count
Check 'one reading a second' ($ticks -ge 17 -and $ticks -le 21) "$ticks in 20 s"
Check 'own load' ($used / 20 -lt 0.05) ('{0:P2} of one processor, {1:N0} MB' -f ($used / 20), ($p.WorkingSet64 / 1MB))
$second = Start-Process $exe "-autostart -config `"$cfg`"" -PassThru
Start-Sleep 3
Check 'second copy exits' $second.HasExited ''
Stop-Process $p
if ($bad) { "$bad failed"; exit 1 }
exit 0 # curl above is cut off by its time limit on purpose; do not pass its code on
