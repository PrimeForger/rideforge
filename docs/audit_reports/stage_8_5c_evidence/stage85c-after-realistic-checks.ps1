$ErrorActionPreference='Continue'
$run='.tmp/stage85c-realistic-moving-100'
$execution=Join-Path $run 'stage_8_5b_3_readiness_capacity_execution.json'
$until=[DateTime]::UtcNow.AddMinutes(28)
while(!(Test-Path $execution)){
 if([DateTime]::UtcNow -gt $until){throw 'Waiting for the owned measured run exceeded its bounded lifetime'}
 Start-Sleep -Seconds 2
}
$record=Get-Content $execution -Raw|ConvertFrom-Json
Copy-Item -LiteralPath .tmp/stage_8_5b_3_readiness_capacity.log -Destination (Join-Path $run 'benchmark.log')
Copy-Item -LiteralPath .tmp/stage_8_5b_3_readiness_capacity.err -Destination (Join-Path $run 'benchmark.err')
python .tmp/stage85c-capture.py $run
if($LASTEXITCODE -ne 0){throw 'Final diagnostic readback failed'}
@{workload_exit_code=$record.exit_code;guard=$record.guard;guard_error=$record.guard_error;captured_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding UTF8 .tmp/stage85c-realistic-capture-execution.json
'REALISTIC RESULT CAPTURED'
$memory=python -c "import runpy;print(runpy.run_path('scripts/stage85b-resource-sampler.py')['windows_resource']()['memory_available_bytes'])"
if($LASTEXITCODE -ne 0 -or [long]$memory -lt 1073741824){throw 'RAM reserve blocks final component checks'}
python .tmp/stage85c-component-current-setup.py
if($LASTEXITCODE -ne 0){throw 'Isolated component setup failed'}
powershell -NoProfile -File .tmp/stage85c-current-checks.ps1
if($LASTEXITCODE -ne 0){throw 'Current native checks failed; inspect evidence before continuing'}
'CURRENT NATIVE CHECKS PASSED'
docker build --pull=false -f .tmp/Dockerfile.stage85c-race -t rideforge-stage85c-race-current:local . *> .tmp/stage85c-linux-race-current-build.log
if($LASTEXITCODE -ne 0){throw 'Current source-only Linux race image build failed'}
$memory=python -c "import runpy;print(runpy.run_path('scripts/stage85b-resource-sampler.py')['windows_resource']()['memory_available_bytes'])"
if($LASTEXITCODE -ne 0 -or [long]$memory -lt 1073741824){throw 'RAM reserve blocks final Linux race checks'}
powershell -NoProfile -File .tmp/stage85c-linux-race-current.ps1
if($LASTEXITCODE -ne 0){throw 'Current Linux race checks failed; inspect evidence'}
'CURRENT REQUIRED-SERVICE LINUX RACES PASSED'
