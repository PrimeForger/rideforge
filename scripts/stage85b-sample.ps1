param([Parameter(Mandatory=$true)][string]$ResultFile,[switch]$WaitForRide,[int]$Seconds=10,[string]$Project='rideforge-latency')
$ErrorActionPreference='Stop'
$compose=@('--env-file','.tmp/stage85b.env','-p',$Project,'-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml')
if($WaitForRide){
    $deadline=[DateTime]::UtcNow.AddMinutes(5)
    do {
        $count=docker compose @compose exec -T postgres psql -U postgres -d rideforge -At -c 'SELECT count(*) FROM rides;'
        if([int]$count -gt 0){break}
        if([DateTime]::UtcNow -ge $deadline){throw 'No benchmark ride observed'}
        Start-Sleep -Milliseconds 500
    } while($true)
}
function Read-Counters {
    $roles=@{}
    foreach($port in 28082,28084,28085,28086){
        $raw=(Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$port/metrics").Content
        $values=@{}
        foreach($line in ($raw -split "`n")){
            if($line -match '^(outbox_(polls_total|empty_claims_total|claimed_total|claim_duration_seconds_count|finalize_duration_seconds_count)|postgres_pool_wait_count) ([0-9.eE+-]+)'){$values[$matches[1]]=[double]$matches[3]}
        }
        $roles["$port"]=$values
    }
    return $roles
}
$start=[DateTime]::UtcNow
$before=Read-Counters
Start-Sleep -Seconds $Seconds
$after=Read-Counters
$end=[DateTime]::UtcNow
$polls=0.0;$claims=0.0;$finalizations=0.0;$waits=0.0
foreach($role in $after.Keys){
    $polls+=$after[$role].outbox_polls_total-$before[$role].outbox_polls_total
    $claims+=$after[$role].outbox_claim_duration_seconds_count-$before[$role].outbox_claim_duration_seconds_count
    $finalizations+=$after[$role].outbox_finalize_duration_seconds_count-$before[$role].outbox_finalize_duration_seconds_count
    $waits+=$after[$role].postgres_pool_wait_count-$before[$role].postgres_pool_wait_count
}
$ids=docker compose @compose ps -q api-1 api-2 worker-1 worker-2 postgres redis redpanda
$resources=@(docker stats --no-stream --format '{{json .}}' @ids | ForEach-Object {$_|ConvertFrom-Json})
$result=[ordered]@{start_utc=$start.ToString('o');end_utc=$end.ToString('o');seconds=($end-$start).TotalSeconds;before=$before;after=$after;relay_sql_call_attempts_per_second=($polls+$claims+$finalizations)/($end-$start).TotalSeconds;pool_wait_delta=$waits;resources=$resources}
$result|ConvertTo-Json -Depth 8|Set-Content -Encoding UTF8 -LiteralPath $ResultFile
Write-Output "saved resource/query sample to $ResultFile"
