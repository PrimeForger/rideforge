$ErrorActionPreference='Continue'
$PSDefaultParameterValues['Out-File:Encoding']='utf8'
$v=@{};Get-Content .tmp/stage85b.env|ForEach-Object{$a=$_.Split('=',2);if($a.Count -eq 2){$v[$a[0]]=$a[1]}}
$env:POSTGRES_TEST_DSN='postgres://postgres:'+$v.POSTGRES_PASSWORD+'@127.0.0.1:25433/rideforge?sslmode=disable'
$env:DRIVER_WS_JWT_SECRET=$v.DRIVER_WS_JWT_SECRET
$env:REDIS_TEST_ADDR='127.0.0.1:26380'
$env:STAGE84_API1_URL='http://127.0.0.1:28080';$env:STAGE84_API2_URL='http://127.0.0.1:28083'
$env:STAGE85B_DISPOSABLE='1';$env:STAGE85C_FLEET='1'
$labels=docker inspect --format '{{json .Config.Labels}}' rideforge-readiness-api-1-1|ConvertFrom-Json
$label=$labels.'com.docker.compose.project'
if($LASTEXITCODE -ne 0 -or $label -ne 'rideforge-readiness'){throw 'Owned API verification failed'}
$results=@()
foreach($n in 50,100,250,500){foreach($mode in 'jitter','burst'){
 $memory=python -c "import runpy;print(runpy.run_path('scripts/stage85b-resource-sampler.py')['windows_resource']()['memory_available_bytes'])"
 if([long]$memory -lt 1073741824){throw 'Memory guard blocked fleet'}
 $stem=".tmp/stage85c-fleet-$n-$mode";$ready="$stem.ready";$release="$stem.release"
 if(Test-Path "$stem.json"){throw 'Refusing evidence overwrite'}
 $env:STAGE85C_FLEET_SIZE=[string]$n;$env:STAGE85C_FLEET_MODE=$mode
 $env:STAGE85C_FLEET_READY=[IO.Path]::GetFullPath($ready);$env:STAGE85C_FLEET_RELEASE=[IO.Path]::GetFullPath($release);$env:STAGE85C_FLEET_RESULT=[IO.Path]::GetFullPath("$stem.json")
 $p=Start-Process -FilePath ([IO.Path]::GetFullPath('.tmp/stage85c-final.test.exe')) -WindowStyle Hidden -PassThru -ArgumentList @('-test.v','-test.timeout=4m','-test.run=^TestStage85CFleetFailover$') -RedirectStandardOutput "$stem.log" -RedirectStandardError "$stem.err"
 $null=$p.Handle;$until=[DateTime]::UtcNow.AddSeconds(100)
 while(!(Test-Path $ready) -and !$p.HasExited -and [DateTime]::UtcNow -lt $until){Start-Sleep -Milliseconds 200}
 if(!(Test-Path $ready)){throw 'Fleet initial barrier failed'}
 $killed=[DateTime]::UtcNow.ToString('o');docker kill --signal KILL rideforge-readiness-api-1-1 > "$stem.kill.log"
 if($LASTEXITCODE -ne 0){throw 'API kill failed'}
 Set-Content -Encoding utf8 $release released
 if(!$p.WaitForExit(60000)){throw 'Fleet exceeded bounded window'}
 $p.Refresh();$code=$p.ExitCode
 @{killed_utc=$killed;finished_utc=[DateTime]::UtcNow.ToString('o');exit_code=$code;memory_available_before_bytes=[long]$memory;signal='KILL'}|ConvertTo-Json|Set-Content -Encoding utf8 "$stem.execution.json"
 docker start rideforge-readiness-api-1-1 > "$stem.restart.log"
 $until=[DateTime]::UtcNow.AddSeconds(30)
 do{$ok=$false;try{$null=Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 http://127.0.0.1:28082/readyz;$ok=$true}catch{};if($ok){break};Start-Sleep -Milliseconds 200}while([DateTime]::UtcNow -lt $until)
 if(!$ok -or $code -ne 0){throw 'Fleet failed; preserving diagnostics'}
 $results+=Get-Content "$stem.json" -Raw|ConvertFrom-Json
}}
$results|ConvertTo-Json -Depth 5|Set-Content -Encoding utf8 .tmp/stage85c-fleet-summary.json



