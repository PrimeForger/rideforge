$ErrorActionPreference='Stop'
$available=python -c "import runpy;print(runpy.run_path('scripts/stage85b-resource-sampler.py')['windows_resource']()['memory_available_bytes'])"
if($LASTEXITCODE -ne 0 -or [long]$available -lt 1073741824){throw 'RAM reserve unavailable before operational drill'}
python .tmp/stage85c-startup-guarded-attempt2.py
if($LASTEXITCODE -ne 0){throw 'Startup/partial-restoration drill did not pass'}
powershell -NoProfile -File .tmp/stage85c-fleet-graceful-run.ps1
if($LASTEXITCODE -ne 0){throw 'Graceful connected cohort did not pass'}
$values=@{};Get-Content .tmp/stage85b.env|ForEach-Object{$a=$_.Split('=',2);if($a.Count -eq 2){$values[$a[0]]=$a[1]}}
$env:POSTGRES_TEST_DSN='postgres://postgres:'+$values.POSTGRES_PASSWORD+'@127.0.0.1:25433/rideforge?sslmode=disable'
$env:REDIS_TEST_ADDR='127.0.0.1:26380';$env:DRIVER_WS_JWT_SECRET=$values.DRIVER_WS_JWT_SECRET
$env:STAGE84_API1_URL='http://127.0.0.1:28080';$env:STAGE84_API2_URL='http://127.0.0.1:28083';$env:RIDEFORGE_REQUIRE_STAGE84_TESTS='1'
& .tmp/stage85c-final.test.exe '-test.v' '-test.timeout=2m' '-test.run=^TestStage84RealAPIWorkerOfferFlow$' *> .tmp/stage85c-post-startup-real-flow.log
$flow=$LASTEXITCODE
@{exit_code=$flow;finished_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding utf8 .tmp/stage85c-post-startup-real-flow-execution.json
if($flow -ne 0){throw 'Actual dispatch after dependency-order restoration did not pass'}
$ErrorActionPreference='Continue'
docker run --rm --name rideforge-stage85c-invalid-role --network none --label rideforge.stage85c=invalid-config -e RIDEFORGE_ROLE=invalid rideforge-readiness-api-1 *> .tmp/stage85c-invalid-runtime-role.log
$invalid=$LASTEXITCODE
@{exit_code=$invalid;expected_exit_code=1;network='none';finished_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding utf8 .tmp/stage85c-invalid-runtime-role-execution.json
if($invalid -ne 1){throw 'Invalid runtime configuration did not fail closed'}
docker exec rideforge-readiness-redpanda-1 rpk topic describe ride.events.dlq -c -X brokers=redpanda:9092 > .tmp/stage85c-dlq-topic-config.txt
'Operational role drills captured'
