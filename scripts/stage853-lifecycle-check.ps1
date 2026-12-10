param([ValidateSet('redis','broker','restart')][string]$Fault='redis',[switch]$Disposable,[string]$TestBinary='.tmp/stage853-readiness.test.exe',[string]$OutputDirectory='docs/audit_reports')
if(!$Disposable){throw 'Explicit -Disposable required; only rideforge-readiness may be interrupted'}
$root=(Get-Location).Path
if([IO.Path]::IsPathRooted($OutputDirectory) -or !([IO.Path]::GetFullPath((Join-Path $root $OutputDirectory))).StartsWith($root+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)){throw 'OutputDirectory must stay within the workspace'}
New-Item -ItemType Directory -Force -Path $OutputDirectory|Out-Null
$stem='stage_8_5b_3_readiness_'+$Fault+'_recovery'
$result=Join-Path $OutputDirectory ($stem+'_raw.json');if(Test-Path $result){throw 'Refusing to overwrite prior evidence'}
$v=@{};Get-Content .tmp/stage85b.env|ForEach-Object{$a=$_.Split('=',2);if($a.Count -eq 2){$v[$a[0]]=$a[1]}}
$env:POSTGRES_TEST_DSN='postgres://postgres:'+$v.POSTGRES_PASSWORD+'@127.0.0.1:25433/rideforge?sslmode=disable'
$env:DRIVER_WS_JWT_SECRET=$v.DRIVER_WS_JWT_SECRET;$env:REDIS_TEST_ADDR='127.0.0.1:26380'
$env:STAGE84_API1_URL='http://127.0.0.1:28080';$env:STAGE84_API2_URL='http://127.0.0.1:28083';$env:STAGE853_PROBE='1'
$env:STAGE85B_DISPOSABLE='1'
$nonce=[guid]::NewGuid().ToString('N');$base=Join-Path $root ('.tmp/probe-'+$nonce)
$env:STAGE853_PROBE_READY=$base+'.ready';$env:STAGE853_PROBE_RELEASE=$base+'.release';$env:STAGE853_PROBE_COMMITTED=$base+'.committed';$env:STAGE853_PROBE_RECOVERED=$base+'.recovered';$env:STAGE853_PROBE_RESULT=Join-Path $root $result
$c=@('--env-file','.tmp/stage85b.env','-p','rideforge-readiness','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml')
function Wait-File([string]$path){$until=[DateTime]::UtcNow.AddSeconds(75);while(!(Test-Path $path)){if($work.HasExited){throw 'Probe exited early'};if([DateTime]::UtcNow -gt $until){throw 'Probe barrier timed out'};Start-Sleep -Milliseconds 100}}
$work=Start-Process ([IO.Path]::GetFullPath((Join-Path $root $TestBinary))) -WindowStyle Hidden -PassThru -ArgumentList @('-test.v','-test.timeout=3m','-test.run=^TestStage853LifecycleProbe$') -RedirectStandardOutput ('.tmp/'+$stem+'.log') -RedirectStandardError ('.tmp/'+$stem+'.err')
$null=$work.Handle
$service=$null;$evidence=@{fault=$Fault;method='actual container interruption';started_utc=[DateTime]::UtcNow.ToString('o')}
try{
 Wait-File $env:STAGE853_PROBE_READY
 if($Fault -eq 'redis'){$service='redis'};if($Fault -eq 'broker'){$service='redpanda'}
 if($service){docker compose @c stop $service *> ('.tmp/'+$stem+'-stop.log');if($LASTEXITCODE -ne 0){throw 'Dependency stop failed'};$evidence.stopped_utc=[DateTime]::UtcNow.ToString('o')}
 Set-Content -LiteralPath $env:STAGE853_PROBE_RELEASE -Value release
 Wait-File $env:STAGE853_PROBE_COMMITTED
 $id=Get-Content $env:STAGE853_PROBE_COMMITTED -Raw
 $evidence.during=@(docker compose @c exec -T postgres psql -U postgres -d rideforge -At -c "SELECT status FROM rides WHERE id='$id'::uuid;SELECT count(*) FROM outbox_events WHERE aggregate_id='$id'::uuid AND NOT published;")
 if($Fault -eq 'restart'){docker compose @c kill -s SIGKILL api-1 worker-1 worker-2 *> ('.tmp/'+$stem+'-kill.log');if($LASTEXITCODE -ne 0){throw 'Owned process kill failed'};docker compose @c start api-1 worker-1 worker-2 *> ('.tmp/'+$stem+'-restart.log')}
}finally{
 if($service){docker compose @c start $service *> ('.tmp/'+$stem+'-restore.log');$evidence.restored_utc=[DateTime]::UtcNow.ToString('o')}
}
if($Fault -eq 'redis'){
 # Startup reconciliation provides an explicit recovery path even if an
 # infrastructure event exhausted Kafka retries while Redis was unavailable.
 docker compose @c restart worker-1 worker-2 *> ('.tmp/'+$stem+'-reconcile.log')
 $evidence.startup_reconciliation=$true
}
$until=[DateTime]::UtcNow.AddSeconds(60)
do{$ready=$true;foreach($port in 28082,28084,28085,28086){try{Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 "http://127.0.0.1:$port/readyz"|Out-Null}catch{$ready=$false}};if($ready){break};if([DateTime]::UtcNow -gt $until){throw 'Recovery readiness timed out'};Start-Sleep -Milliseconds 200}while($true)
Set-Content -LiteralPath $env:STAGE853_PROBE_RECOVERED -Value recovered
if(!$work.WaitForExit(60000)){$work.Kill();throw 'Probe drain exceeded bound'}
$evidence.exit_code=$work.ExitCode;$evidence.result=$result;$evidence.ended_utc=[DateTime]::UtcNow.ToString('o')
$evidence|ConvertTo-Json -Depth 8|Set-Content -Encoding UTF8 (Join-Path $OutputDirectory ($stem+'_evidence.json'))
if($work.ExitCode -ne 0){throw 'Lifecycle recovery probe failed'}
