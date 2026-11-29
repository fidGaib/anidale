# Пишет раз в N секунд память и процессор процесса сервера в CSV: так виден расход ресурсов
# под нагрузкой (у Go ожидается заметно меньше памяти). Запускать рядом с k6:
#   powershell -File loadtest/sample-process.ps1 -ProcessId 1234 -Out loadtest/results/node-load-process.csv
param(
  [Parameter(Mandatory = $true)][int]$ProcessId,
  [Parameter(Mandatory = $true)][string]$Out,
  [int]$IntervalSeconds = 2,
  [int]$DurationSeconds = 600
)

$cores = [Environment]::ProcessorCount
"time,cpu_percent,working_set_mb,private_mb,threads,handles" | Out-File -FilePath $Out -Encoding utf8
$previous = (Get-Process -Id $ProcessId).TotalProcessorTime.TotalMilliseconds
$stopAt = (Get-Date).AddSeconds($DurationSeconds)
while ((Get-Date) -lt $stopAt) {
  Start-Sleep -Seconds $IntervalSeconds
  $p = Get-Process -Id $ProcessId -ErrorAction SilentlyContinue
  if (-not $p) { break }
  $now = $p.TotalProcessorTime.TotalMilliseconds
  # Процент от всей машины: 100 — заняты все ядра
  $cpu = [math]::Round(($now - $previous) / ($IntervalSeconds * 1000 * $cores) * 100, 1)
  $previous = $now
  # Инвариантная культура: в русской локали дробная часть через запятую ломает столбцы CSV
  [string]::Format([Globalization.CultureInfo]::InvariantCulture, "{0},{1},{2},{3},{4},{5}", (Get-Date -Format 'HH:mm:ss'), $cpu, [math]::Round($p.WorkingSet64 / 1MB), [math]::Round($p.PrivateMemorySize64 / 1MB), $p.Threads.Count, $p.HandleCount) | Out-File -FilePath $Out -Append -Encoding utf8
}
