$ErrorActionPreference='Continue'
$PSDefaultParameterValues['Out-File:Encoding']='utf8'
$v=@{};Get-Content .tmp/stage85b.env|ForEach-Object{$a=$_.Split('=',2);if($a.Count -eq 2){$v[$a[0]]=$a[1]}}
$env:POSTGRES_TEST_DSN='postgres://postgres:'+$v.POSTGRES_PASSWORD+'@127.0.0.1:25433/rideforge?sslmode=disable'
$env:DRIVER_WS_JWT_SECRET=$v.DRIVER_WS_JWT_SECRET;$env:REDIS_TEST_ADDR='127.0.0.1:26380'
$env:STAGE84_API1_URL='http://127.0.0.1:28080';$env:STAGE84_API2_URL='http://127.0.0.1:28083';$env:RIDEFORGE_REQUIRE_STAGE84_TESTS='1'
$stem='.tmp/stage85c-route-loss2'
$env:STAGE85C_ROUTE_READY=[IO.Path]::GetFullPath("$stem.ready");$env:STAGE85C_ROUTE_RELEASE=[IO.Path]::GetFullPath("$stem.release");$env:STAGE85C_ROUTE_RECEIVED=[IO.Path]::GetFullPath("$stem.received.json")
$p=Start-Process ([IO.Path]::GetFullPath('.tmp/stage85c-final.test.exe')) -WindowStyle Hidden -PassThru -ArgumentList @('-test.v','-test.timeout=2m','-test.run=^TestStage84RealAPIWorkerOfferFlow$') -RedirectStandardOutput "$stem.log" -RedirectStandardError "$stem.err"
$null=$p.Handle;$until=[DateTime]::UtcNow.AddSeconds(45)
while(!(Test-Path $env:STAGE85C_ROUTE_READY) -and !$p.HasExited -and [DateTime]::UtcNow -lt $until){Start-Sleep -Milliseconds 100}
if(!(Test-Path $env:STAGE85C_ROUTE_READY)){throw 'Connected route-loss barrier failed'}
$labels=docker inspect --format '{{json .Config.Labels}}' rideforge-readiness-redis-1|ConvertFrom-Json
if($labels.'com.docker.compose.project' -ne 'rideforge-readiness'){throw 'Owned Redis verification failed'}
$began=[DateTime]::UtcNow.ToString('o')
try{
 docker exec rideforge-readiness-redis-1 redis-cli ACL SETUSER default -subscribe -psubscribe > "$stem.disable.log"
 if($LASTEXITCODE -ne 0){throw 'Subscribe suppression failed'}
 docker exec rideforge-readiness-redis-1 redis-cli CLIENT KILL TYPE PUBSUB > "$stem.disconnect.log"
 Set-Content -Encoding utf8 $env:STAGE85C_ROUTE_RELEASE released
 $until=[DateTime]::UtcNow.AddSeconds(8)
 while(!(Test-Path $env:STAGE85C_ROUTE_RECEIVED) -and !$p.HasExited -and [DateTime]::UtcNow -lt $until){Start-Sleep -Milliseconds 50}
 $beforeRestore=Test-Path $env:STAGE85C_ROUTE_RECEIVED
 docker exec rideforge-readiness-redis-1 redis-cli PUBSUB NUMSUB unused > "$stem.subscription-control.log"
}finally{
 $restored=[DateTime]::UtcNow.ToString('o')
 docker exec rideforge-readiness-redis-1 redis-cli ACL SETUSER default +subscribe +psubscribe > "$stem.restore.log"
}
Start-Sleep -Seconds 2
Set-Content -Encoding utf8 ($env:STAGE85C_ROUTE_RELEASE+'.restored') restored
if(!$p.WaitForExit(45000)){throw 'Route-loss test did not drain'};$p.Refresh()
@{suppressed_utc=$began;restored_utc=$restored;received_before_subscription_restore=$beforeRestore;exit_code=$p.ExitCode;fault='owned disposable Redis subscriptions denied and current PubSub clients disconnected; application sockets retained'}|ConvertTo-Json|Set-Content -Encoding utf8 "$stem.execution.json"
if(!$beforeRestore -or $p.ExitCode -ne 0){throw 'Connected full-pipeline recovery failed'}
Remove-Item Env:STAGE85C_ROUTE_READY,Env:STAGE85C_ROUTE_RELEASE,Env:STAGE85C_ROUTE_RECEIVED


