# Загрузка процессора по группам процессов: кто съедает машину во время теста.
# Когда сервер, база и k6 крутятся на одном компьютере, предел часто ставит не сервер, а соседи.
# Счётчики производительности видят и службы под другими учётными записями (PostgreSQL, Memurai).
#   powershell -File loadtest/sample-machine.ps1 -DurationSeconds 60
param(
  [int]$DurationSeconds = 60,
  [int]$IntervalSeconds = 5
)

$cores = [Environment]::ProcessorCount
$groups = @('node', 'anidale', 'postgres', 'k6', 'memurai', 'redis-server')
$stopAt = (Get-Date).AddSeconds($DurationSeconds)
while ((Get-Date) -lt $stopAt) {
  $samples = (Get-Counter '\Process(*)\% Processor Time', '\Processor Information(_Total)\% Processor Utility' -SampleInterval $IntervalSeconds -MaxSamples 1 -ErrorAction SilentlyContinue).CounterSamples
  $machine = ($samples | Where-Object { $_.Path -like '*processor information(_total)*' }).CookedValue
  $parts = foreach ($name in $groups) {
    # Экземпляры называются postgres, postgres#1, … — складываем все; % процесса — от одного ядра
    $sum = ($samples | Where-Object { $_.InstanceName -eq $name -or $_.InstanceName -like "$name#*" } | Measure-Object CookedValue -Sum).Sum
    $share = $sum / $cores
    if ($share -ge 0.5) { [string]::Format([Globalization.CultureInfo]::InvariantCulture, '{0} {1:0}%', $name, $share) }
  }
  [string]::Format([Globalization.CultureInfo]::InvariantCulture, '{0}  машина {1:0}%  |  {2}', (Get-Date -Format 'HH:mm:ss'), $machine, ($parts -join ', '))
}
