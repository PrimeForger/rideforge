# Actual interruption tests: fixed disposable project, synthetic data only.
param([ValidateSet('diversity','cross','worker','broker','redis')][string]$Mode='diversity',[switch]$Disposable,[string]$OutputDirectory='.tmp/stage85b2e-reproduction')
if(!$Disposable){throw 'Explicit -Disposable is required for interruption of rideforge-acceptance.'}
if([IO.Path]::IsPathRooted($OutputDirectory) -or !([IO.Path]::GetFullPath((Join-Path (Get-Location) $OutputDirectory))).StartsWith((Get-Location).Path+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)){throw 'OutputDirectory must stay inside the workspace'}
New-Item -ItemType Directory -Force -Path $OutputDirectory|Out-Null
$ErrorActionPreference='Continue'
$c=@('--env-file','.tmp/stage85b.env','-p','rideforge-acceptance','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml')
function SQL([string]$q){$answer=docker compose @c exec -T postgres psql -U postgres -d rideforge -At -c $q;if($LASTEXITCODE -ne 0){throw 'Verification SQL failed'};return $answer}
function Start-Work([string]$Name,[int]$Seed,[int]$Drivers,[int]$Rides,[string]$Scenario,[string]$Duration,[bool]$Barrier=$false,[int]$Markets=2,[int]$Rate=120){
    $raw=Join-Path $OutputDirectory ('stage_8_5b_2e_'+$Name+'_raw.json')
    if(Test-Path $raw){throw "Refusing to overwrite $raw"}
    $nonce=[guid]::NewGuid().ToString('N')
    $ready=Join-Path (Get-Location) ('.tmp/stage852e-'+$Name+'-'+$nonce+'.ready')
    $release=Join-Path (Get-Location) ('.tmp/stage852e-'+$Name+'-'+$nonce+'.release')
    if($Barrier){$env:STAGE85B_READY_FILE=$ready;$env:STAGE85B_RELEASE_FILE=$release}
    else{Remove-Item Env:STAGE85B_READY_FILE,Env:STAGE85B_RELEASE_FILE -ErrorAction SilentlyContinue}
    $started=[DateTime]::UtcNow
    $p=Start-Process powershell -WindowStyle Hidden -PassThru -ArgumentList @('-NoProfile','-File','scripts/stage85b-run.ps1','-Seed',"$Seed",'-Drivers',"$Drivers",'-Rides',"$Rides",'-RideRatePerMinute',"$Rate",'-Markets',"$Markets",'-Scenario',$Scenario,'-Duration',$Duration,'-Warmup','3s','-ResultFile',$raw,'-TestBinary','.tmp/stage85b2e.test.exe') -RedirectStandardOutput ('.tmp/stage852e-'+$Name+'.log') -RedirectStandardError ('.tmp/stage852e-'+$Name+'.err')
    $null=$p.Handle
    return @{name=$Name;process=$p;ready=$ready;release=$release;result=$raw;started=$started}
}
function Wait-Ready($work){$until=[DateTime]::UtcNow.AddSeconds(90);while(!(Test-Path $work.ready)){if($work.process.HasExited){throw 'Workload exited before ready'};if([DateTime]::UtcNow -gt $until){throw 'Ready barrier timed out'};Start-Sleep -Milliseconds 100}}
function Wait-Work($work){if(!$work.process.WaitForExit(480000)){$work.process.Kill();throw 'Workload deadline exceeded'};if($work.process.ExitCode -ne 0){throw ('Workload failed: '+$work.name)};Write-Output ('Verified '+$work.name)}
function Read-Latest($work){$since=$work.started.ToString('o');$raw=SQL "SELECT row_to_json(x) FROM (SELECT r.id,r.status,r.dispatch_attempt,r.matching_deadline_at,r.matching_max_attempts,r.matching_retry_interval_ms,r.version,(SELECT count(*) FROM ride_driver_offers WHERE ride_id=r.id) AS offers,(SELECT count(*) FROM outbox_events WHERE aggregate_id=r.id AND event_type='matching.retry') AS retries,(SELECT min(next_attempt_at) FROM outbox_events WHERE aggregate_id=r.id AND event_type='matching.retry' AND NOT published) AS due,(SELECT count(*) FROM outbox_events WHERE aggregate_id=r.id AND event_type='ride.matching_failed') AS terminal_events FROM rides r WHERE created_at>='$since'::timestamptz ORDER BY created_at DESC LIMIT 1) x;";if($raw){return ($raw|ConvertFrom-Json)};return $null}
function Restarts {return @(docker inspect --format '{{.Name}}|{{.RestartCount}}|{{.State.Status}}|{{.State.StartedAt}}' rideforge-acceptance-worker-1-1 rideforge-acceptance-worker-2-1)}
function Save-Fault([string]$Name,$evidence){$evidence|ConvertTo-Json -Depth 10|Set-Content -Encoding UTF8 (Join-Path $OutputDirectory ('stage_8_5b_2e_'+$Name+'_evidence.json'))}
switch($Mode){
    'cross' {
        $work=Start-Work 'cross_worker_verified' 3340 36 6 'dense' '20s' $true 1 600;Wait-Ready $work
        $until=[DateTime]::UtcNow.AddSeconds(40)
        do{
            $group=@(docker compose @c exec -T redpanda rpk group describe matching-group -X brokers=redpanda:9092)
            $text=$group -join "`n"
            if($text -match 'STATE\s+Stable' -and $text -match 'MEMBERS\s+2' -and $text -match 'TOTAL-LAG\s+0'){break}
            if([DateTime]::UtcNow -gt $until){throw 'Stable two-member group with zero lag not observed'}
            Start-Sleep -Milliseconds 200
        }while($true)
        try{
            docker compose @c pause worker-1 worker-2 *> .tmp/stage852e-cross-verified-pause.log
            if($LASTEXITCODE -ne 0){throw 'Pause failed'}
            Set-Content -LiteralPath $work.release -Value release
            $until=[DateTime]::UtcNow.AddSeconds(5)
            do{$queued=SQL "SELECT count(*) FROM rides WHERE status='REQUESTED';";if([int]$queued -ge 6){break};if([DateTime]::UtcNow -gt $until){throw 'Queue barrier missed'};Start-Sleep -Milliseconds 100}while($true)
        }finally{docker compose @c unpause worker-1 worker-2 *> .tmp/stage852e-cross-verified-resume.log}
        Wait-Work $work
        Save-Fault 'cross_worker_verified' @{method='Stable two-member zero-lag group before real pause/resume; queued six HTTP rides';group_before=$group;queued_requests=[int]$queued;result=$work.result}
    }
    'diversity' {
        @'
services:
  worker-1:
    environment:
      H3_ENABLED: "false"
  worker-2:
    environment:
      H3_ENABLED: "false"
'@|Set-Content -Encoding UTF8 .tmp/stage85b-acceptance-geo.yml
        $work=Start-Work 'sparse' 3304 12 2 'sparse' '15s';Wait-Work $work
        $work=Start-Work 'mixed' 3305 12 2 'mixed_far' '15s';Wait-Work $work
        try{docker compose @c -f .tmp/stage85b-acceptance-geo.yml up -d --no-build worker-1 worker-2 *> .tmp/stage852e-geo-start.log;if($LASTEXITCODE -ne 0){throw 'GEO worker config failed'};$work=Start-Work 'geo_rank51' 3306 51 1 'rank51' '15s' $false 1;Wait-Work $work}
        finally{docker compose @c up -d --no-build worker-1 worker-2 *> .tmp/stage852e-geo-restored.log}
        $work=Start-Work 'cross_worker' 3303 36 6 'dense' '20s' $true 1 600;Wait-Ready $work
        try{
            docker compose @c pause worker-1 worker-2 *> .tmp/stage852e-cross-paused.log
            if($LASTEXITCODE -ne 0){throw 'Worker pause failed'}
            Set-Content -LiteralPath $work.release -Value release
            $until=[DateTime]::UtcNow.AddSeconds(5)
            do{$queued=SQL "SELECT count(*) FROM rides WHERE status='REQUESTED';";if([int]$queued -ge 6){break};if([DateTime]::UtcNow -gt $until){throw 'Queue barrier missed'};Start-Sleep -Milliseconds 100}while($true)
        }finally{docker compose @c unpause worker-1 worker-2 *> .tmp/stage852e-cross-resumed.log}
        Wait-Work $work
        Save-Fault 'cross_worker' @{method='Brief real worker pause/resume with established consumer group; queued HTTP requests';queued_requests=[int]$queued;result=$work.result}
        $work=Start-Work 'no_supply' 3307 8 1 'no_supply' '45s' $false 1;Wait-Work $work
    }
    'worker' {
        $work=Start-Work 'worker_recovery' 3308 8 1 'no_supply' '60s' $true 1;Wait-Ready $work
        Set-Content -LiteralPath $work.release -Value release
        $until=[DateTime]::UtcNow.AddSeconds(30)
        do{$before=Read-Latest $work;if($before -and $before.dispatch_attempt -eq 1 -and $before.due){break};if([DateTime]::UtcNow -gt $until){throw 'No persisted retry before kill'};Start-Sleep -Milliseconds 100}while($true)
        $restartsBefore=Restarts
        try{docker compose @c kill -s SIGKILL worker-1 worker-2 *> .tmp/stage852e-worker-kill.log}
        finally{docker compose @c up -d --no-build worker-1 worker-2 *> .tmp/stage852e-worker-restart.log}
        Wait-Work $work
        $after=Read-Latest $work
        if($after.matching_deadline_at -ne $before.matching_deadline_at -or $after.dispatch_attempt -ne 5 -or $after.status -ne 'MATCHING_FAILED'){throw 'Worker recovery changed persisted policy/outcome'}
        Save-Fault 'worker_recovery' @{method='Actual SIGKILL of both worker processes after durable retry commit';before=$before;after=$after;worker_before=$restartsBefore;worker_after=(Restarts);result=$work.result;counter_delta_valid=$false}
    }
    {$_ -eq 'broker' -or $_ -eq 'redis'} {
        $service=if($Mode -eq 'broker'){'redpanda'}else{'redis'}
        $name=if($Mode -eq 'broker'){'broker_recovery'}else{'redis_recovery'}
        $scenario=if($Mode -eq 'broker'){'dense'}else{'no_supply'}
        $duration=if($Mode -eq 'broker'){'20s'}else{'100s'}
        $seed=if($Mode -eq 'broker'){3309}else{3310}
        $work=Start-Work $name $seed 8 1 $scenario $duration $true 1;Wait-Ready $work
        $workerBefore=Restarts
        $beforeStop=[DateTime]::UtcNow
        try{
            docker compose @c stop -t 5 $service *> ('.tmp/stage852e-'+$name+'-stop.log')
            if($LASTEXITCODE -ne 0){throw 'Dependency stop failed'}
            $stopped=[DateTime]::UtcNow
            Set-Content -LiteralPath $work.release -Value release
            $until=[DateTime]::UtcNow.AddSeconds(15)
            do{$during=Read-Latest $work;if($during){break};if([DateTime]::UtcNow -gt $until){throw 'Ride not created during interruption'};Start-Sleep -Milliseconds 100}while($true)
            $pending=SQL "SELECT count(*) FROM outbox_events WHERE NOT published;"
            Start-Sleep -Seconds 5
        }finally{
            $restoring=[DateTime]::UtcNow
            docker compose @c up -d --no-build $service *> ('.tmp/stage852e-'+$name+'-restart.log')
        }
        Wait-Work $work
        $after=Read-Latest $work
        if($Mode -eq 'broker' -and $after.status -ne 'ACCEPTED'){throw 'Broker work did not recover authoritative assignment'}
        if($Mode -eq 'redis' -and ($after.status -ne 'MATCHING_FAILED' -or $after.dispatch_attempt -gt 5)){throw 'Redis work did not recover bounded outcome'}
        Save-Fault $name @{method='Actual stopped and restarted dependency container';service=$service;stop_requested_utc=$beforeStop.ToString('o');stopped_utc=$stopped.ToString('o');restoring_utc=$restoring.ToString('o');actual_stopped_seconds=($restoring-$stopped).TotalSeconds;during=$during;pending_outbox_during=[int]$pending;after=$after;worker_before=$workerBefore;worker_after=(Restarts);result=$work.result;counter_delta_valid='Assess worker start/restart identities; never infer normal-business DLQ from this injected infrastructure outage'}
    }
}
