# Destructive only to the fixed rideforge-acceptance disposable Compose project.
param([ValidateSet('smoke','idle','principal','background','launch')][string]$Mode='smoke',[switch]$Disposable,[string]$OutputDirectory='.tmp/stage85b2e-reproduction',[ValidateRange(1073741824,68719476736)][long]$MinimumAvailableMemoryBytes=1073741824)
if(!$Disposable){throw 'Explicit -Disposable is required; this resets only rideforge-acceptance volumes.'}
if([IO.Path]::IsPathRooted($OutputDirectory) -or !([IO.Path]::GetFullPath((Join-Path (Get-Location) $OutputDirectory))).StartsWith((Get-Location).Path+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)){throw 'OutputDirectory must stay inside the workspace'}
New-Item -ItemType Directory -Force -Path $OutputDirectory|Out-Null
$ErrorActionPreference='Continue'
$c=@('--env-file','.tmp/stage85b.env','-p','rideforge-acceptance','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml')
$indexPath=Join-Path $OutputDirectory 'stage_8_5b_2e_run_index.json'
$records=@()
if(Test-Path $indexPath){$loaded=Get-Content $indexPath -Raw|ConvertFrom-Json;foreach($entry in $loaded){$records+=$entry}}
function Reset-StageE {
    docker compose @c down -v *> .tmp/stage852e-last-reset.log
    if($LASTEXITCODE -ne 0){throw 'Disposable project reset failed'}
    docker compose @c up -d --no-build *> .tmp/stage852e-last-start.log
    if($LASTEXITCODE -ne 0){throw 'Disposable stack startup failed'}
    $until=[DateTime]::UtcNow.AddSeconds(90)
    do {
        $ok=$true
        foreach($port in 28082,28084,28085,28086){try{$r=Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 "http://127.0.0.1:$port/readyz";if($r.StatusCode -ne 200){$ok=$false}}catch{$ok=$false}}
        if($ok){break}
        if([DateTime]::UtcNow -gt $until){throw 'Readiness timed out'}
        Start-Sleep -Milliseconds 250
    }while($true)
}
function Trial([string]$Name,[int]$Seed,[int]$Drivers,[int]$Rides,[int]$Rate,[string]$Duration,[string]$Warmup='10s') {
    $stem='stage_8_5b_2e_'+$Name
    $raw=Join-Path $OutputDirectory ($stem+'_raw.json')
    $resources=Join-Path $OutputDirectory ($stem+'_resources.jsonl')
    $nonce=[guid]::NewGuid().ToString('N')
    $phase='.tmp/stage852e-'+$Name+'-'+$nonce+'.phase.json'
    $stop='.tmp/stage852e-'+$Name+'-'+$nonce+'.stop'
    $complete='.tmp/stage852e-'+$Name+'-'+$nonce+'.sampler-complete.json'
    foreach($path in $raw,$resources,$phase,$stop){if(Test-Path $path){throw "Refusing to overwrite prior trial $Name"}}
    Reset-StageE
    @{active=$Name;seed=$Seed;drivers=$Drivers;rides=$Rides;started_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding UTF8 .tmp/stage852e-progress.json
    $sampler=Start-Process python -WindowStyle Hidden -PassThru -ArgumentList @('scripts/stage85b-resource-sampler.py','--project','rideforge-acceptance','--result',$resources,'--phase-file',$phase,'--stop-file',$stop,'--completion-file',$complete,'--seconds','600','--interval','5') -RedirectStandardOutput ('.tmp/stage852e-'+$Name+'-sampler.log') -RedirectStandardError ('.tmp/stage852e-'+$Name+'-sampler.err')
    $null=$sampler.Handle
    $started=[DateTime]::UtcNow
    try {
        $bench=Start-Process powershell -WindowStyle Hidden -PassThru -Wait -ArgumentList @('-NoProfile','-File','scripts/stage85b-run.ps1','-Seed',"$Seed",'-Drivers',"$Drivers",'-Rides',"$Rides",'-RideRatePerMinute',"$Rate",'-Markets','2','-Scenario','dense','-Duration',$Duration,'-Warmup',$Warmup,'-GPSInterval','5s','-ResultFile',$raw,'-TestBinary','.tmp/stage85b2e.test.exe','-PhaseFile',$phase) -RedirectStandardOutput ('.tmp/stage852e-'+$Name+'.log') -RedirectStandardError ('.tmp/stage852e-'+$Name+'.err')
        $code=$bench.ExitCode
    } finally {
        Set-Content -LiteralPath $stop -Value stop
        if(!$sampler.WaitForExit(60000)){$sampler.Kill();throw 'Resource sampler shutdown timed out'}
    }
    $sampling=$null;if(Test-Path $complete){$sampling=Get-Content $complete -Raw|ConvertFrom-Json}
    $record=[ordered]@{name=$Name;seed=$Seed;drivers=$Drivers;rides=$Rides;offered_rides_per_minute=$Rate;duration=$Duration;warmup=$Warmup;gps_interval='5s';fresh_volumes=$true;started_utc=$started.ToString('o');ended_utc=[DateTime]::UtcNow.ToString('o');exit_code=$code;result=$raw;resources=$resources;sampler_exit_code=$sampler.ExitCode;sampler_completion=$sampling}
    $script:records+=([pscustomobject]$record)
    $json='['+(($script:records|ForEach-Object{ConvertTo-Json -InputObject $_ -Depth 6 -Compress}) -join ',')+']'
    Set-Content -Encoding UTF8 $indexPath $json
    if($code -ne 0 -or !$sampling -or $sampling.status -ne 'completed' -or ($null -ne $sampler.ExitCode -and $sampler.ExitCode -ne 0)){throw "Trial or sampler failed: $Name"}
    Write-Output "Completed $Name"
}
switch($Mode){
    'idle' {Reset-StageE; python scripts/stage85b-resource-sampler.py --project rideforge-acceptance --result (Join-Path $OutputDirectory 'stage_8_5b_2e_idle_resources.jsonl') --seconds 60 --interval 5; if($LASTEXITCODE -ne 0){throw 'Idle sampler failed'}}
    'smoke' {Trial 'smoke' 1901 4 1 120 '10s' '3s'}
    'principal' {
        Trial 'small_run1_verified' 3001 50 10 5 '120s'
        Trial 'small_run2' 2101 50 10 5 '120s'
        Trial 'small_run3' 2201 50 10 5 '120s'
        Trial 'moderate_run1' 2301 100 20 10 '120s'
        Trial 'moderate_run2' 2401 100 20 10 '120s'
        Trial 'moderate_run3' 2501 100 20 10 '120s'
    }
    'background' {Trial 'background_cycle' 2701 50 11 2 '330s'}
    'launch' {
        $summary=Get-Content (Join-Path $OutputDirectory 'stage_8_5b_2e_measurement_summary.json') -Raw|ConvertFrom-Json
        if(!$summary -or $summary.missing_principal_runs.Count -ne 0){throw 'Completed principal measurements required before launch probe'}
        foreach($name in 'moderate_run1','moderate_run2','moderate_run3'){
            $resources=$summary.resources.PSObject.Properties[$name].Value
            $run=$summary.per_run.PSObject.Properties[$name].Value
            if($resources.host_available_memory_min_bytes -lt $MinimumAvailableMemoryBytes -or $resources.host_cpu_normalized_percent.observed_max -gt 85 -or ($run.gps_attempts-$run.gps_successes)/$run.gps_attempts -gt 0.01 -or $run.ride_schedule_slip_ms.observed_max -ge 5000 -or $run.assignments -ne $run.offered){throw 'Predeclared host/generator guard not met; no application capacity conclusion follows'}
        }
        Trial 'launch_probe' 2601 500 100 50 '120s'
    }
}
@{active=$null;last_mode=$Mode;finished_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding UTF8 .tmp/stage852e-progress.json
