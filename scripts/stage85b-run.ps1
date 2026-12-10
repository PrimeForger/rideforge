param(
    [Parameter(Mandatory = $true)][int]$Seed,
    [Parameter(Mandatory = $true)][int]$Drivers,
    [Parameter(Mandatory = $true)][int]$Rides,
    [int]$RideRatePerMinute = 30,
    [int]$Markets = 2,
    [ValidateSet('dense','sparse','mixed','mixed_far','rank51','no_supply','insufficient')][string]$Scenario = 'dense',
    [string]$Duration = '20s',
    [string]$Warmup = '3s',
    [string]$GPSInterval = '5s',
    [Parameter(Mandatory = $true)][string]$ResultFile,
    [string]$TestBinary = '',
    [string]$PhaseFile = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$envFile = Join-Path $root '.tmp/stage85b.env'
if (-not (Test-Path -LiteralPath $envFile)) { throw 'Create the isolated Stage 8.5B environment first.' }
$values = @{}
Get-Content -LiteralPath $envFile | ForEach-Object {
    $parts = $_.Split('=', 2)
    if ($parts.Count -eq 2) { $values[$parts[0]] = $parts[1] }
}
$env:POSTGRES_TEST_DSN = 'postgres://postgres:' + $values.POSTGRES_PASSWORD + '@127.0.0.1:25433/rideforge?sslmode=disable'
$env:DRIVER_WS_JWT_SECRET = $values.DRIVER_WS_JWT_SECRET
$env:REDIS_TEST_ADDR = '127.0.0.1:26380'
$env:STAGE84_API1_URL = 'http://127.0.0.1:28080'
$env:STAGE84_API2_URL = 'http://127.0.0.1:28083'
if($env:STAGE853_API_COUNT -eq '1'){$env:STAGE84_API2_URL=$env:STAGE84_API1_URL}
$env:STAGE85B_WORKER1_URL = 'http://127.0.0.1:28085'
$env:STAGE85B_WORKER2_URL = 'http://127.0.0.1:28086'
if($env:STAGE853_WORKER_COUNT -eq '1'){$env:STAGE85B_WORKER2_URL=''}
foreach($role in 'API3','API4','WORKER3','WORKER4'){Remove-Item ("Env:STAGE853_"+$role+"_URL") -ErrorAction SilentlyContinue}
if([int]$env:STAGE853_API_COUNT -ge 3){$env:STAGE853_API3_URL='http://127.0.0.1:28090'}
if([int]$env:STAGE853_API_COUNT -ge 4){$env:STAGE853_API4_URL='http://127.0.0.1:28092'}
if([int]$env:STAGE853_WORKER_COUNT -ge 3){$env:STAGE853_WORKER3_URL='http://127.0.0.1:28087'}
if([int]$env:STAGE853_WORKER_COUNT -ge 4){$env:STAGE853_WORKER4_URL='http://127.0.0.1:28088'}
$env:STAGE85B_RUN = '1'
$env:STAGE85B_DISPOSABLE = '1'
$env:STAGE85B_SEED = "$Seed"
$env:STAGE85B_DRIVERS = "$Drivers"
$env:STAGE85B_RIDES = "$Rides"
$env:STAGE85B_RIDE_RATE_MIN = "$RideRatePerMinute"
$env:STAGE85B_MARKETS = "$Markets"
$env:STAGE85B_SCENARIO = $Scenario
$env:STAGE85B_DURATION = $Duration
$env:STAGE85B_WARMUP = $Warmup
$env:STAGE85B_GPS_INTERVAL = $GPSInterval
$env:STAGE85B_RESULT_FILE = [System.IO.Path]::GetFullPath((Join-Path $root $ResultFile))
$env:STAGE85B_SOURCE_REVISION = (git -c "safe.directory=$($root.Replace('\','/'))" -C $root rev-parse HEAD)
if ($PhaseFile) { $env:STAGE85B_PHASE_FILE = [System.IO.Path]::GetFullPath((Join-Path $root $PhaseFile)) }
else { Remove-Item Env:STAGE85B_PHASE_FILE -ErrorAction SilentlyContinue }
$env:GOCACHE = Join-Path $root '.tmp/go-cache'
$testTimeout="8m"
if($env:STAGE853_LIFECYCLE -eq "1"){$testTimeout="85m"}
Push-Location $root
try {
    if ($TestBinary) {
        & ([System.IO.Path]::GetFullPath((Join-Path $root $TestBinary))) '-test.v' "-test.timeout=$testTimeout" '-test.run=^TestStage85BBaseline$'
    } else {
        go test -ldflags='-linkmode=internal' -tags=integration -count=1 -timeout=$testTimeout -run '^TestStage85BBaseline$' -v ./cmd/api
    }
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}
