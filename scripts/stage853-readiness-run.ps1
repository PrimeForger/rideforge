param(
 [ValidateSet('smoke','small','moderate','capacity')][string]$Mode='smoke',
 [switch]$Disposable,
 [string]$OutputDirectory='.tmp/readiness-results',
 [string]$TestBinary='.tmp/stage853-readiness.test.exe',
 [ValidateRange(1073741824,68719476736)][long]$MinimumAvailableMemoryBytes=1073741824,
 [ValidateRange(1,1000)][int]$DriverCount=250,
 [ValidateRange(0,5000)][int]$RideCount=125,
 [ValidateRange(1,500)][int]$RideRatePerMinute=25,
 [ValidateRange(60,3600)][int]$MeasurementSeconds=300,
 [switch]$Profile,
 [ValidateRange(1,64)][int]$GPSWorkers=16,
 [ValidateRange(1,32)][int]$CommandWorkers=8,
 [ValidateRange(1,4)][int]$APICount=2,
 [ValidateRange(1,4)][int]$WorkerCount=2,
 [ValidateSet('accelerated','mixed','realistic','exhaustion','gps_only')][string]$Kind='accelerated',
 [ValidateSet('dense','sparse','mixed','mixed_far','rank51','no_supply','insufficient')][string]$Scenario='dense',
 [string]$PickupTime='1s',[string]$TripTime='6s',
 [switch]$Balanced,[switch]$Distributed,[switch]$Moving,
 [ValidateSet("0s","1s")][string]$GPSSlotWait="0s"
)
if(!$Disposable){throw 'Explicit -Disposable is required: only rideforge-readiness is reset.'}
if($Kind -eq 'realistic' -and (!$PSBoundParameters.ContainsKey('PickupTime') -or !$PSBoundParameters.ContainsKey('TripTime'))){throw 'Realistic timing must be declared explicitly'}
if($Kind -eq 'gps_only' -and $RideCount -ne 0){throw 'GPS-only requires zero rides'}
$root=(Get-Location).Path
if([IO.Path]::IsPathRooted($OutputDirectory) -or !([IO.Path]::GetFullPath((Join-Path $root $OutputDirectory))).StartsWith($root+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)){throw 'OutputDirectory must remain inside the workspace'}
New-Item -ItemType Directory -Force -Path $OutputDirectory|Out-Null
$stem='stage_8_5b_3_readiness_'+$Mode
$raw=Join-Path $OutputDirectory ($stem+'_raw.json')
$resources=Join-Path $OutputDirectory ($stem+'_resources.jsonl')
foreach($file in $raw,$resources){if(Test-Path $file){throw 'Refusing to overwrite previous evidence'}}
$memory=python -c "import runpy; print(runpy.run_path('scripts/stage85b-resource-sampler.py')['windows_resource']()['memory_available_bytes'])"
$memoryProbeExit=$LASTEXITCODE
@{memory_available_bytes=[long]$memory;minimum_available_memory_bytes=$MinimumAvailableMemoryBytes;probe_exit_code=$memoryProbeExit;observed_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding UTF8 (Join-Path $OutputDirectory ($stem+'_preflight.json'))
if($memoryProbeExit -ne 0 -or [long]$memory -lt $MinimumAvailableMemoryBytes){throw 'Host available memory is below the configured reserve or its probe failed; workload not attempted'}
$c=@('--env-file','.tmp/stage85b.env','-p','rideforge-readiness','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml')
if($Profile){$c+=@('-f','docker-compose.profiling.yml')}
if($APICount -gt 2 -or $WorkerCount -gt 2){$c+=@('-f','docker-compose.capacity.yml')}
docker compose @c down --volumes --remove-orphans *> .tmp/stage853-last-reset.log
if($LASTEXITCODE -ne 0){throw 'Disposable reset failed'}
$scale=@('--scale',"api-2=$([int]($APICount -ge 2))",'--scale',"worker-2=$([int]($WorkerCount -ge 2))")
if($APICount -gt 2 -or $WorkerCount -gt 2){foreach($n in 3,4){$scale+=@('--scale',"api-${n}=$([int]($APICount -ge $n))",'--scale',"worker-${n}=$([int]($WorkerCount -ge $n))")}}
docker compose @c up -d --no-build @scale *> .tmp/stage853-last-start.log
if($LASTEXITCODE -ne 0){throw 'Disposable startup failed'}
if($Profile){docker compose @c exec -T postgres psql -U postgres -d rideforge -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements;' *> .tmp/capacity-profile-extension.log;if($LASTEXITCODE -ne 0){throw 'Query profiling extension failed'}}
$until=[DateTime]::UtcNow.AddSeconds(90)
do{
 $ready=$true
 $ports=@(28082,28085);if($APICount -ge 2){$ports+=28084};if($WorkerCount -ge 2){$ports+=28086};if($APICount -ge 3){$ports+=28091};if($APICount -eq 4){$ports+=28093};if($WorkerCount -ge 3){$ports+=28087};if($WorkerCount -eq 4){$ports+=28088}
 foreach($port in $ports){try{Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 "http://127.0.0.1:$port/readyz"|Out-Null}catch{$ready=$false}}
 if($ready){break};if([DateTime]::UtcNow -gt $until){throw 'Readiness timed out'};Start-Sleep -Milliseconds 250
}while($true)
$drivers=1;$rides=3;$rate=3;$markets=1;$duration='60s';$warmup='3s';$seed=4201
if($Mode -eq 'small'){$drivers=50;$rides=50;$rate=5;$markets=2;$duration='600s';$warmup='10s';$seed=4301}
if($Mode -eq 'moderate'){$drivers=100;$rides=100;$rate=10;$markets=2;$duration='600s';$warmup='10s';$seed=4401}
if($Mode -eq 'capacity'){$drivers=$DriverCount;$rides=$RideCount;$rate=$RideRatePerMinute;$markets=2;$duration=([string]$MeasurementSeconds)+'s';$warmup='10s';$seed=4501}
$env:STAGE853_LIFECYCLE='1';$env:STAGE853_SETUP_WORKERS='8';$env:STAGE853_COMMAND_WORKERS=[string]$CommandWorkers;$env:STAGE853_GPS_WORKERS=[string]$GPSWorkers
$env:STAGE853_GPS_SLOT_WAIT=$GPSSlotWait
$env:STAGE853_KIND=$Kind;$env:STAGE853_ACCEPT_DELAY='100ms';$env:STAGE853_PICKUP_TIME=$PickupTime;$env:STAGE853_TRIP_TIME=$TripTime;$env:STAGE853_POST_TIME='1ms'
$env:STAGE853_API_COUNT=[string]$APICount;$env:STAGE853_WORKER_COUNT=[string]$WorkerCount
$env:STAGE853_BALANCED=[string][int][bool]$Balanced;$env:STAGE853_DISTRIBUTED=[string][int][bool]$Distributed;$env:STAGE853_MOVING=[string][int][bool]$Moving
Remove-Item Env:STAGE853_GPS_BURST,Env:STAGE85B_READY_FILE,Env:STAGE85B_RELEASE_FILE -ErrorAction SilentlyContinue
$nonce=[guid]::NewGuid().ToString('N');$phase='.tmp/stage853-'+$nonce+'.phase.json';$stop='.tmp/stage853-'+$nonce+'.stop';$complete='.tmp/stage853-'+$nonce+'.sampler-complete.json'
if($Mode -eq 'capacity'){$env:STAGE853_CAPACITY_DIAGNOSTICS='1'}else{Remove-Item Env:STAGE853_CAPACITY_DIAGNOSTICS -ErrorAction SilentlyContinue}
$sampler=Start-Process python -WindowStyle Hidden -PassThru -ArgumentList @('scripts/stage85b-resource-sampler.py','--project','rideforge-readiness','--result',$resources,'--phase-file',$phase,'--stop-file',$stop,'--completion-file',$complete,'--seconds','5100','--interval','5') -RedirectStandardOutput ('.tmp/'+$stem+'-sampler.log') -RedirectStandardError ('.tmp/'+$stem+'-sampler.err')
$null=$sampler.Handle
$env:STAGE853_STOP_FILE=Join-Path $root ('.tmp/stage853-'+$nonce+'.work-stop')
$bench=Start-Process powershell -WindowStyle Hidden -PassThru -ArgumentList @('-NoProfile','-File','scripts/stage85b-run.ps1','-Seed',"$seed",'-Drivers',"$drivers",'-Rides',"$rides",'-RideRatePerMinute',"$rate",'-Scenario',$Scenario,'-Markets',"$markets",'-Duration',$duration,'-Warmup',$warmup,'-GPSInterval','5s','-TestBinary',$TestBinary,'-ResultFile',$raw,'-PhaseFile',$phase) -RedirectStandardOutput ('.tmp/'+$stem+'.log') -RedirectStandardError ('.tmp/'+$stem+'.err')
$null=$bench.Handle
$guard=$null;$guardError=$null;$previousSwap=$null;$pagingSamples=0
function Read-LastResourceSample([string]$path){
 $tail=@(Get-Content -LiteralPath $path -Tail 2)
 for($i=$tail.Count-1;$i -ge 0;$i--){
  try{
   $candidate=$tail[$i]|ConvertFrom-Json -ErrorAction Stop
   if($candidate -isnot [array] -and $candidate.host_generator -and $candidate.ended_utc){
    $finished=[DateTime]::Parse($candidate.ended_utc).ToUniversalTime()
    if($finished -ge [DateTime]::UtcNow.AddSeconds(-30)){return $candidate}
   }
  }catch{}
 }
 return $null
}
try{
 while(!$bench.WaitForExit(5000)){
  $stopReason=$null
  if(Test-Path $resources){
   $last=Read-LastResourceSample $resources
   if(!$last -and (Get-Item -LiteralPath $resources).CreationTimeUtc.AddSeconds(30) -lt [DateTime]::UtcNow){$stopReason='resource_sample_unreadable'}
   if($last.host_generator.memory_available_bytes -and $last.host_generator.memory_available_bytes -lt $MinimumAvailableMemoryBytes){$stopReason='host_available_memory_below_configured_reserve'}
   if($last.container_oom_killed){$stopReason='container_oom'}
   if($last.host_disk_free_bytes -and $last.host_disk_free_bytes -lt 5GB){$stopReason='host_disk_below_5GiB'}
   if($last.docker_vm){
    $swap=([long]$last.docker_vm.pswpin) + ([long]$last.docker_vm.pswpout)
    if($null -ne $previousSwap -and $swap-$previousSwap -gt 10240){$pagingSamples++}else{$pagingSamples=0}
    $previousSwap=$swap
    if($pagingSamples -ge 3){$stopReason='sustained_docker_swap_pressure'}
   }
  }
  if($sampler.HasExited){$stopReason="resource_sampler_failed"}
  if($stopReason){
    $guard=$stopReason
    Set-Content -LiteralPath $env:STAGE853_STOP_FILE -Value stop
    if($bench.WaitForExit(45000)){break}
    if(Test-Path $phase){$identity=Get-Content $phase -Raw|ConvertFrom-Json;$owned=Get-Process -Id $identity.pid -ErrorAction SilentlyContinue;if($owned -and $owned.Path -eq [IO.Path]::GetFullPath((Join-Path $root $TestBinary))){Stop-Process -Id $owned.Id -Force}}
    $bench.WaitForExit(15000)|Out-Null;break
   }
 }
}catch{
 $guard='resource_guard_error'
 $guardError=$_.Exception.Message+' at '+$_.InvocationInfo.ScriptLineNumber
 Set-Content -LiteralPath $env:STAGE853_STOP_FILE -Value stop
}finally{
 if(!$bench.HasExited){
  Set-Content -LiteralPath $env:STAGE853_STOP_FILE -Value stop
  if(!$bench.WaitForExit(45000)){
   if(Test-Path $phase){$identity=Get-Content $phase -Raw|ConvertFrom-Json;$owned=Get-Process -Id $identity.pid -ErrorAction SilentlyContinue;if($owned -and $owned.Path -eq [IO.Path]::GetFullPath((Join-Path $root $TestBinary))){Stop-Process -Id $owned.Id -Force}}
   $bench.WaitForExit(15000)|Out-Null
  }
 }
 Set-Content -LiteralPath $stop -Value stop
 if(!$sampler.WaitForExit(60000)){$sampler.Kill()}
}
$bench.Refresh()
$samplerResult=$null
if(Test-Path $complete){$samplerResult=Get-Content $complete -Raw|ConvertFrom-Json}
if(!$samplerResult -or $samplerResult.samples -lt 1){$guard='resource_sampler_incomplete'}
$record=@{api_count=$APICount;worker_count=$WorkerCount;command_workers=$CommandWorkers;gps_workers=$GPSWorkers;gps_slot_wait=$GPSSlotWait;balanced=[bool]$Balanced;distributed=[bool]$Distributed;moving=[bool]$Moving;kind=$Kind;scenario=$Scenario;pickup_time=$PickupTime;trip_time=$TripTime;mode=$Mode;seed=$seed;drivers=$drivers;rides=$rides;duration=$duration;warmup=$warmup;profiling=[bool]$Profile;minimum_available_memory_bytes=$MinimumAvailableMemoryBytes;guard_error=$guardError;fresh_volumes=$true;guard=$guard;exit_code=$bench.ExitCode;result=$raw;resources=$resources;sampler_completion=$samplerResult}
$record.test_binary=$TestBinary
$record.test_binary_sha256=(Get-FileHash -LiteralPath $TestBinary -Algorithm SHA256).Hash.ToLowerInvariant()
$record.resource_sample_max_age_seconds=30
$record|ConvertTo-Json -Depth 8|Set-Content -Encoding UTF8 (Join-Path $OutputDirectory ($stem+'_execution.json'))
if($guard -or $bench.ExitCode -ne 0){throw 'Readiness workload did not pass; preserve diagnostics and do not claim capacity'}
