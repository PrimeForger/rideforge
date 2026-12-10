
$ErrorActionPreference='Continue'
$PSDefaultParameterValues['Out-File:Encoding']='utf8'
$guardResources='.tmp/stage85c-fleet-guarded-resources.jsonl'
$guardStop='.tmp/stage85c-fleet-guarded-sampler.stop'
$guardComplete='.tmp/stage85c-fleet-guarded-sampler-complete.json'
if(Test-Path $guardResources){throw 'Refusing resource evidence overwrite'}
$env:STAGE853_CAPACITY_DIAGNOSTICS='1'
$fleetSampler=Start-Process python -WindowStyle Hidden -PassThru -ArgumentList @('scripts/stage85b-resource-sampler.py','--project','rideforge-readiness','--result',$guardResources,'--stop-file',$guardStop,'--completion-file',$guardComplete,'--seconds','600','--interval','5') -RedirectStandardOutput .tmp/stage85c-fleet-guarded-sampler.log -RedirectStandardError .tmp/stage85c-fleet-guarded-sampler.err
$null=$fleetSampler.Handle
$guardStarted=[DateTime]::UtcNow;$guardPreviousSwap=$null;$guardPreviousAt=$null;$guardPressure=0
function Assert-FleetGuard {
 if($fleetSampler.HasExited){throw 'Fleet resource sampler exited'}
 $sample=$null
 if(Test-Path $guardResources){$tail=@(Get-Content $guardResources -Tail 2);for($i=$tail.Count-1;$i -ge 0;$i--){try{$row=$tail[$i]|ConvertFrom-Json -ErrorAction Stop;if($row -isnot [array] -and $row.ended_utc){$sample=$row;break}}catch{}}}
 if(!$sample){if([DateTime]::UtcNow -gt $guardStarted.AddSeconds(30)){throw 'Fleet resource sample unavailable'};return}
 if([DateTime]::Parse($sample.ended_utc).ToUniversalTime() -lt [DateTime]::UtcNow.AddSeconds(-30)){throw 'Fleet resource sample stale'}
 if(!$sample.host_generator.memory_available_bytes -or $sample.host_generator.memory_available_bytes -lt 1073741824){throw 'Fleet memory guard stopped campaign'}
 if(!$sample.host_disk_free_bytes -or $sample.host_disk_free_bytes -lt 5GB -or $sample.container_oom_killed){throw 'Fleet disk/OOM guard stopped campaign'}
 if($sample.ended_utc -ne $script:guardPreviousAt -and $sample.docker_vm){
  $swap=[long]$sample.docker_vm.pswpin+[long]$sample.docker_vm.pswpout
  if($null -ne $script:guardPreviousSwap -and $swap-$script:guardPreviousSwap -gt 10240){$script:guardPressure++}else{$script:guardPressure=0}
  $script:guardPreviousSwap=$swap;$script:guardPreviousAt=$sample.ended_utc
  if($script:guardPressure -ge 3){throw 'Fleet sustained swap guard stopped campaign'}
 }
}
try {
 while(!(Test-Path $guardResources)){Assert-FleetGuard;Start-Sleep -Milliseconds 200}
 Assert-FleetGuard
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
 $stem=".tmp/stage85c-fleet-guarded-$n-$mode";$ready="$stem.ready";$release="$stem.release"
 if(Test-Path "$stem.json"){throw 'Refusing evidence overwrite'}
 $env:STAGE85C_FLEET_SIZE=[string]$n;$env:STAGE85C_FLEET_MODE=$mode
 $env:STAGE85C_FLEET_READY=[IO.Path]::GetFullPath($ready);$env:STAGE85C_FLEET_RELEASE=[IO.Path]::GetFullPath($release);$env:STAGE85C_FLEET_RESULT=[IO.Path]::GetFullPath("$stem.json")
 $p=Start-Process -FilePath ([IO.Path]::GetFullPath('.tmp/stage85c-final.test.exe')) -WindowStyle Hidden -PassThru -ArgumentList @('-test.v','-test.timeout=4m','-test.run=^TestStage85CFleetFailover$') -RedirectStandardOutput "$stem.log" -RedirectStandardError "$stem.err"
 $null=$p.Handle;$until=[DateTime]::UtcNow.AddSeconds(100)
 while(!(Test-Path $ready) -and !$p.HasExited -and [DateTime]::UtcNow -lt $until){Assert-FleetGuard;Start-Sleep -Milliseconds 200}
 if(!(Test-Path $ready)){throw 'Fleet initial barrier failed'}
 $killed=[DateTime]::UtcNow.ToString('o');docker kill --signal KILL rideforge-readiness-api-1-1 > "$stem.kill.log"
 if($LASTEXITCODE -ne 0){throw 'API kill failed'}
 Set-Content -Encoding utf8 $release released
 $waitUntil=[DateTime]::UtcNow.AddSeconds(60);while(!$p.WaitForExit(500)){Assert-FleetGuard;if([DateTime]::UtcNow -gt $waitUntil){throw 'Fleet exceeded bounded window'}}
 $p.Refresh();$code=$p.ExitCode
 @{killed_utc=$killed;finished_utc=[DateTime]::UtcNow.ToString('o');exit_code=$code;memory_available_before_bytes=[long]$memory;signal='KILL'}|ConvertTo-Json|Set-Content -Encoding utf8 "$stem.execution.json"
 docker start rideforge-readiness-api-1-1 > "$stem.restart.log"
 $until=[DateTime]::UtcNow.AddSeconds(30)
 do{$ok=$false;try{$null=Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 http://127.0.0.1:28082/readyz;$ok=$true}catch{};if($ok){break};Assert-FleetGuard;Start-Sleep -Milliseconds 200}while([DateTime]::UtcNow -lt $until)
 if(!$ok -or $code -ne 0){throw 'Fleet failed; preserving diagnostics'}
 $results+=Get-Content "$stem.json" -Raw|ConvertFrom-Json
}}
$results|ConvertTo-Json -Depth 5|Set-Content -Encoding utf8 .tmp/stage85c-fleet-guarded-summary.json




} finally {
 if($p -and !$p.HasExited){$owned=Get-Process -Id $p.Id -ErrorAction SilentlyContinue;if($owned -and $owned.Path -eq [IO.Path]::GetFullPath('.tmp/stage85c-final.test.exe')){Stop-Process -Id $owned.Id -Force}}
 $labels=docker inspect --format '{{json .Config.Labels}}' rideforge-readiness-api-1-1|ConvertFrom-Json
 if($labels.'com.docker.compose.project' -eq 'rideforge-readiness'){docker start rideforge-readiness-api-1-1 > .tmp/stage85c-fleet-guarded-final-restore.log}
 Set-Content -Encoding utf8 $guardStop stop
 if(!$fleetSampler.WaitForExit(20000)){$fleetSampler.Kill()}
}
if(!(Test-Path $guardComplete)){throw 'Fleet sampler completion missing'}
$completion=Get-Content $guardComplete -Raw|ConvertFrom-Json
if($completion.samples -lt 1){throw 'Fleet sampler observed no samples'}
