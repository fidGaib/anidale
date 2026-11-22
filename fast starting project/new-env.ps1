# Создаёт server-go/.env из .env.example со случайными секретами. Существующий .env не трогает.
$root = Split-Path $PSScriptRoot -Parent
$target = Join-Path $root 'server-go\.env'
if (Test-Path $target) { Write-Host '.env уже есть, оставляю как есть'; exit 0 }
$rng = [Security.Cryptography.RandomNumberGenerator]::Create()
function New-Secret([int]$size) { $bytes = New-Object byte[] $size; $rng.GetBytes($bytes); [Convert]::ToBase64String($bytes) }
$text = Get-Content (Join-Path $root 'server-go\.env.example') -Raw -Encoding UTF8
$text = $text -replace '(?m)^JWT_ACCESS_SECRET=$', "JWT_ACCESS_SECRET='$(New-Secret 64)'"
$text = $text -replace '(?m)^JWT_REFRESH_SECRET=$', "JWT_REFRESH_SECRET='$(New-Secret 64)'"
$text = $text -replace '(?m)^PASS_PEPPER=$', "PASS_PEPPER='$(New-Secret 32)'"
$text = $text -replace '(?m)^MESSAGE_KEY=$', "MESSAGE_KEY='$(New-Secret 32)'"
[IO.File]::WriteAllText($target, $text, (New-Object Text.UTF8Encoding $false))
Write-Host "Создан $target"
